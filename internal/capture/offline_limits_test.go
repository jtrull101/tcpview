package capture

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// limitSection writes two IDBs and one packet using the section's own byte order.
func limitSection(order binary.AppendByteOrder, kind, snap uint32, extra bool) []byte {
	const (
		firstSnap = 1
		ethernet  = 1
		wire      = 100
		captured  = 4
	)
	var data []byte
	block := func(blockType uint32, words ...uint32) {
		size := uint32(len(words))*4 + 12
		data = order.AppendUint32(data, blockType)
		data = order.AppendUint32(data, size)
		for _, word := range words {
			data = order.AppendUint32(data, word)
		}
		data = order.AppendUint32(data, size)
	}
	// The first half of these fields is a uint16 followed by a zero uint16.
	firstHalf := func(value uint16) uint32 {
		if order == binary.BigEndian {
			return uint32(value) << 16
		}
		return uint32(value)
	}
	block(sectionType, byteOrderMagic, firstHalf(1), ^uint32(0), ^uint32(0))
	block(interfaceBlock, firstHalf(ethernet), firstSnap)
	block(interfaceBlock, firstHalf(ethernet), snap)
	const payload = 0xabababab
	switch kind {
	case simpleBlock:
		if extra {
			block(simpleBlock, wire, payload, payload)
		} else {
			block(simpleBlock, wire, payload)
		}
	case legacyBlock:
		block(legacyBlock, firstHalf(1), 0, 1, captured, wire, payload)
	case enhancedBlock:
		block(enhancedBlock, 1, 0, 1, captured, wire, payload)
	}
	return data
}

// TestOfflineInterfaceLimits rejects bad second sections without publishing a partial index.
func TestOfflineInterfaceLimits(t *testing.T) {
	t.Parallel()
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name       string
			kind, snap uint32
			extra      bool
			want       string
		}{
			{"enhanced exact", enhancedBlock, 4, false, ""},
			{"legacy unlimited", legacyBlock, 0, false, ""},
			{"enhanced excess", enhancedBlock, 3, false, "exceeds declared snapshot length"},
			{"legacy excess", legacyBlock, 3, false, "exceeds declared snapshot length"},
			{"simple three padding bytes", simpleBlock, 4, false, ""},
			{"simple excess word", simpleBlock, 4, true, "excess simple packet data"},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				data := limitSection(binary.LittleEndian, enhancedBlock, 64, false)
				data = append(data, limitSection(order, tc.kind, tc.snap, tc.extra)...)
				path := filepath.Join(t.TempDir(), "input.pcapng")
				if err := os.WriteFile(path, data, 0400); err != nil {
					t.Fatal(err)
				}
				file, err := OpenOffline(path)
				if file != nil {
					defer file.Close()
				}
				if tc.want != "" {
					if file != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("expected rejection %q, got %v", tc.want, err)
					}
					return
				}
				if err != nil || file.Len() != 2 {
					t.Fatalf("expected both sections: %v", err)
				}
				if tc.kind == simpleBlock && file.CapturedLength(1) != 1 {
					t.Fatal("simple packet includes padding")
				}
				checkOfflineExport(t, file, []int{0, 1})
			})
		}
	}
}

// TestOfflineInterfaceRecovery rejects a damaged tail and reopens every section after restoration.
func TestOfflineInterfaceRecovery(t *testing.T) {
	t.Parallel()
	const sections = 10000
	path := filepath.Join(t.TempDir(), "sections.pcapng")
	prefix := bytes.Repeat(limitSection(binary.LittleEndian, enhancedBlock, 4, false), sections-1)
	write := func(extra bool) func() {
		return func() {
			tail := limitSection(binary.BigEndian, simpleBlock, 4, extra)
			if err := os.WriteFile(path, append(prefix, tail...), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	restore := write(false)
	restore()
	openAll := func(t *testing.T) {
		t.Helper()
		start := time.Now()
		file, err := OpenOffline(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if file.Len() != sections || file.CapturedLength(sections-1) != 1 {
			t.Fatalf("unexpected index of %d records", file.Len())
		}
		for i := range file.Len() {
			frame, err := file.Packet(i)
			if err != nil || len(frame.Raw) != file.CapturedLength(i) || len(frame.Raw) != int(frame.SnapLength) {
				t.Fatalf("section %d: %v", i, err)
			}
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatal(elapsed)
		}
	}
	openAll(t)
	run := chaos.Builder{Name: "oversized final simple packet", Faults: []chaos.Fault{{
		Inject: write(true), Remediate: restore,
	}}, During: []func(*testing.T){func(t *testing.T) {
		file, err := OpenOffline(path)
		if file != nil {
			file.Close()
			t.Fatal("partial index exposed")
		}
		if err == nil || !strings.Contains(err.Error(), "excess simple packet data") {
			t.Fatalf("unexpected validation error: %v", err)
		}
	}}, After: []func(*testing.T){openAll}}.Build()
	run(t)
}
