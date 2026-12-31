package capture

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestHeaderFingerprint checks exact equality, the storage bound and independent ownership on every call.
func TestHeaderFingerprint(t *testing.T) {
	t.Parallel()
	const limit = sha256.BlockSize
	for _, tc := range []struct {
		name   string
		size   int
		stored int
	}{
		{"empty", 0, 0}, {"small", blockHeader, blockHeader}, {"just under", limit - 1, limit - 1},
		{"full", limit, limit}, {"first large", limit + 1, 0}, {"large", headerChunkSize, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var h headerFingerprint
			const marker = 0x5a
			original := bytes.Repeat([]byte{marker}, tc.size)
			scratch := bytes.Clone(original)
			first := h.index(0, scratch, nil)
			if first.digest != sha256.Sum256(original) || first.size != int64(tc.size) || first.section != nil {
				t.Fatal("wrong initial header")
			}
			clear(scratch)
			if h.size != tc.stored || !bytes.Equal(h.data[:h.size], original[:tc.stored]) {
				t.Fatalf("kept %d bytes, want %d owned bytes", h.size, tc.stored)
			}
			if tc.stored > 0 && h.digest != first.digest {
				t.Fatal("cached wrong digest")
			}
			const step = 10
			for i, input := range [][]byte{original, scratch, scratch, original, original[:len(original)/2], original} {
				parent := &captureHeader{offset: int64(i)}
				offset := int64((i + 1) * step)
				got := h.index(offset, input, parent)
				if got.offset != offset || got.size != int64(len(input)) || got.section != parent || got.digest != sha256.Sum256(input) {
					t.Fatalf("stale fingerprint or header identity at %d", i)
				}
				if first.offset != 0 || first.digest != sha256.Sum256(original) || first.section != nil || first.size != int64(tc.size) {
					t.Fatalf("earlier header changed at %d", i)
				}
			}
		})
	}
}

// TestOfflineFingerprintSections verifies each original interface and section after repeated decoder adaptations.
func TestOfflineFingerprintSections(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			const sectionBytes, ifaceBytes, descriptors = 28, 20, 9
			const snapOffset, packetID = 12, 8
			const frameSize = 36
			var capture []byte
			var starts []int
			for _, minor := range []uint16{2, 2, 0, 0, 2} {
				original := versionSection(order, 1, minor)
				starts = append(starts, len(capture))
				capture = append(capture, original[:sectionBytes]...)
				descriptor := bytes.Clone(original[sectionBytes : sectionBytes+ifaceBytes])
				for n := range uint32(descriptors) {
					order.PutUint32(descriptor[snapOffset:], n+frameSize)
					capture = append(capture, descriptor...)
				}
				packet := bytes.Clone(original[len(original)-frameSize:])
				for n := range uint32(descriptors) {
					order.PutUint32(packet[packetID:], n)
					capture = append(capture, packet...)
				}
			}
			path := filepath.Join(t.TempDir(), "sections.pcapng")
			if err := os.WriteFile(path, capture, 0600); err != nil {
				t.Fatal(err)
			}
			file, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			if file.Len() != descriptors*len(starts) {
				t.Fatalf("got %d records", file.Len())
			}
			for i, start := range starts {
				for iface := range descriptors {
					row := i*descriptors + iface
					offset := start + sectionBytes + iface*ifaceBytes
					p, err := file.Packet(row)
					if err != nil || p.InterfaceOffset != int64(offset) || p.SectionOffset != int64(start) || int64(p.SnapLength) != int64(iface+frameSize) || len(p.Raw) != 4 {
						t.Fatalf("wrong original record %d: %+v, %v", row, p, err)
					}
				}
			}
			checkOfflineExport(t, file, []int{file.Len() - 1, 0, descriptors, 2 * descriptors})
		})
	}
}

// TestBlockDelivery preserves boundaries across partial reads and a failure on the next header.
func TestBlockDelivery(t *testing.T) {
	t.Parallel()
	const sectionSize = 28
	for _, width := range []int{1, sectionSize - 1, sectionSize, sectionSize + 1, headerChunkSize} {
		t.Run(fmt.Sprintf("chunk_%d", width), func(t *testing.T) {
			t.Parallel()
			first := versionSection(binary.LittleEndian, 1, 0)
			second := versionSection(binary.BigEndian, 1, 0)
			whole := append(bytes.Clone(first), second...)
			var source []byte
			verify := func(t *testing.T) {
				t.Helper()
				blocks := ngBlocks{input: bufio.NewReader(bytes.NewReader(source))}
				buf := make([]byte, width)
				at := 0
				for _, part := range [][]byte{first, second} {
					for len(part) > 0 {
						if n, err := blocks.Read(nil); n != 0 || err != nil {
							t.Fatalf("zero read %d: %v", n, err)
						}
						size := int(blocks.order.Uint32(part[4:]))
						if blocks.offset != int64(at) {
							t.Fatalf("block at %d, want %d", blocks.offset, at)
						}
						for read := 0; read < size; {
							n, err := blocks.Read(buf)
							want := min(width, size-read)
							if n != want || err != nil || !bytes.Equal(buf[:n], whole[at:at+want]) {
								t.Fatalf("unexpected block bytes at %d: %d want %d, %v", at, n, want, err)
							}
							at += n
							read += n
							clear(buf)
						}
						part = part[size:]
					}
				}
				if n, err := blocks.Read(buf); n != 0 || err != io.EOF {
					t.Fatalf("trailing read %d: %v", n, err)
				}
			}
			trial := chaos.Builder{Name: "partial following header", Faults: []chaos.Fault{{
				Inject:    func() { source = whole[:len(first)+blockHeader-1] },
				Remediate: func() { source = whole },
			}}, During: []func(*testing.T){func(t *testing.T) {
				blocks := ngBlocks{input: bufio.NewReader(bytes.NewReader(source))}
				out, err := io.ReadAll(&blocks)
				if !errors.Is(err, io.ErrUnexpectedEOF) || !bytes.Equal(out, first) {
					t.Fatalf("incomplete input returned %d: %v", len(out), err)
				}
			}}, After: []func(*testing.T){verify}}
			trial.Build()(t)
		})
	}
}

// TestBlockTail keeps exhausted reads distinct from non-consuming reads of a live block.
func TestBlockTail(t *testing.T) {
	t.Parallel()
	const marker = 0xac
	remaining := blockTail{marker}
	if n, err := remaining.Read(nil); n != 0 || err != nil {
		t.Fatalf("empty request %d: %v", n, err)
	}
	var dst [1]byte
	if n, err := remaining.Read(dst[:]); n != len(dst) || err != nil || dst[0] != marker || len(remaining) != 0 {
		t.Fatalf("last byte %x, count %d: %v", dst, n, err)
	}
	for _, buf := range [][]byte{dst[:], nil} {
		if n, err := remaining.Read(buf); n != 0 || err != io.EOF {
			t.Errorf("exhausted block returned %d and %v", n, err)
		}
	}
}
