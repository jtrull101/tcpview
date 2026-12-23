package store

import (
	"io"
	"slices"
	"strings"
	"sync"
)

const (
	jsonReaders         = 8
	parallelJSONRecords = jsonReaders * recordsPerGroup
)

// parallelJSON requires at least one full group per reader in an indexed window.
func (w *packetWindow) parallelJSON(path string) bool {
	return w != nil && w.reserved >= parallelJSONRecords && strings.HasSuffix(path, archiveSuffix)
}

// jsonPart owns one contiguous subrange of a frozen, indexed JSONL segment.
type jsonPart struct {
	start, end int64
	window     packetWindow
	packets    []Packet
	skipped    int
	err        error
}

// jsonParts keeps intervening clock jumps in the scan and splits only at indexed line boundaries.
func (w *packetWindow) jsonParts(start, end int64) [jsonReaders]jsonPart {
	var selected []recordGroup
	for _, g := range w.groups {
		if g.start >= start && g.end <= end {
			selected = append(selected, g)
		}
	}
	var parts [jsonReaders]jsonPart
	for i := range parts {
		chunk := selected[i*len(selected)/jsonReaders : (i+1)*len(selected)/jsonReaders]
		parts[i].start = chunk[0].start
		parts[i].end = chunk[len(chunk)-1].end
		parts[i].window = packetWindow{from: w.from, to: w.to}
		parts[i].window.reserve(chunk)
	}
	return parts
}

// readIndexedJSON shares one checked descriptor and restores capture order before time sorting.
func readIndexedJSON(f io.ReaderAt, path string, start, end int64, w *packetWindow) ([]Packet, int, error) {
	parts := w.jsonParts(start, end)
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
	var wg sync.WaitGroup
	for i := range parts {
		part := &parts[i]
		wg.Go(func() {
			window := &part.window
			part.packets, part.skipped, part.err = decodeRange(f, path, part.start, part.end-part.start, nil, window)
		})
	}
	wg.Wait()
	var out [jsonReaders][]Packet
	skipped := 0
	for i, part := range parts {
		if part.err != nil {
			return nil, 0, part.err
		}
		skipped += part.skipped
		out[i] = part.packets
	}
	return slices.Concat(out[:]...), skipped, nil
}
