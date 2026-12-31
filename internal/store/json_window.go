package store

import (
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
)

const (
	windowReaders         = 8
	parallelJSONRecords   = windowReaders * recordsPerGroup
	parallelBinaryRecords = 8192
)

// parallelWindow reserves parallel binary decoding for larger windows to amortize worker buffers.
func (w *packetWindow) parallelWindow(path string) bool {
	if w == nil {
		return false
	}
	if strings.HasSuffix(path, binarySuffix) {
		return w.reserved >= parallelBinaryRecords
	}
	return w.reserved >= parallelJSONRecords && strings.HasSuffix(path, archiveSuffix)
}

// windowPart owns one contiguous subrange of a frozen, indexed archive segment.
type windowPart struct {
	start, end int64
	window     packetWindow
	packets    []Packet
	skipped    int
	err        error
}

// windowParts keeps intervening clock jumps in the scan and splits only at indexed record boundaries.
func (w *packetWindow) windowParts(start, end int64) ([windowReaders]windowPart, []Packet) {
	var selected []recordGroup
	for _, g := range w.groups {
		if g.start >= start && g.end <= end {
			selected = append(selected, g)
		}
	}
	var parts [windowReaders]windowPart
	total := 0
	for i := range parts {
		chunk := selected[i*len(selected)/windowReaders : (i+1)*len(selected)/windowReaders]
		parts[i].start = chunk[0].start
		parts[i].end = chunk[len(chunk)-1].end
		parts[i].window = packetWindow{from: w.from, to: w.to}
		parts[i].window.reserve(chunk)
		total += parts[i].window.reserved
	}
	// A partial group can yield extra matches. Cap each slice so append
	// spills into private storage instead of overwriting a neighboring worker.
	var merged []Packet
	if cap(w.buffer) >= total {
		merged = w.buffer[:total:total]
	} else {
		merged = make([]Packet, total)
	}
	remaining := merged
	for i := range parts {
		n := parts[i].window.reserved
		parts[i].window.buffer = remaining[:0:n]
		remaining = remaining[n:]
	}
	return parts, merged
}

// readIndexedWindow shares one checked descriptor and restores capture order before time sorting.
func readIndexedWindow(f io.ReaderAt, path string, start, end int64, w *packetWindow) ([]Packet, int, error) {
	parts, merged := w.windowParts(start, end)
	if strings.HasSuffix(path, archiveSuffix) {
		for _, part := range parts[1:] {
			var sep [1]byte
			if _, err := f.ReadAt(sep[:], part.start-1); err == io.EOF {
				return nil, 0, io.ErrUnexpectedEOF
			} else if err != nil {
				return nil, 0, err
			}
			// An edited delimiter could turn two valid lines into one malformed line.
			if sep[0] != '\n' {
				return decodeRange(f, path, start, end-start, nil, w)
			}
		}
	}
	var wg sync.WaitGroup
	for i := range parts {
		part := &parts[i]
		wg.Go(func() {
			window := &part.window
			part.packets, part.skipped, part.err = decodeRange(f, path, part.start, part.end-part.start, nil, window)
		})
	}
	wg.Wait()
	var out [windowReaders][]Packet
	exact := true
	skipped := 0
	for i, part := range parts {
		if part.err != nil {
			// A short read or serial recovery can abandon later workers' slots.
			clear(merged)
			var damaged *CorruptLinesError
			if errors.As(part.err, &damaged) {
				// A corrupt length may invalidate every subsequent split. Replay the original stream.
				frames, bad, err := decodeRange(f, path, start, end-start, nil, w)
				if frames == nil {
					// The replay itself can fail after decoding a prefix.
					clear(merged)
				}
				return frames, bad, err
			}
			return nil, 0, part.err
		}
		skipped += part.skipped
		out[i] = part.packets
		if len(part.packets) != part.window.reserved {
			exact = false
		}
	}
	if exact {
		return merged, skipped, nil
	}
	// A stale count moved the result into private storage. Drop its old references.
	joined := slices.Concat(out[:]...)
	clear(merged)
	return joined, skipped, nil
}
