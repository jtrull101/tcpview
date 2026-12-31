package capture

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// openIndexedFixture keeps a read-only PCAPNG file open for one test.
func openIndexedFixture(t *testing.T, data []byte) *Offline {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	const name = "sparse.pcapng"
	if err := root.WriteFile(name, data, 0400); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(filepath.Join(root.Name(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, file.Close) })
	return file
}

// TestSparsePCAPNGIndex checks metadata-only sections and sections whose first packet dominates the file.
func TestSparsePCAPNGIndex(t *testing.T) {
	t.Parallel()
	const (
		bytesInPacket = decoderEagerBytes + 1
		headerCount   = 128
		leadingBytes  = headerCount * sectionHeaders
		smallCapture  = 4
	)
	for _, order := range []packetOrder{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name    string
			kind    uint32
			packets int
		}{
			{"only headers", 0, 0},
			{"single enhanced", enhancedBlock, 1},
			{"simple then small", simpleBlock, 2},
			{"legacy then small", legacyBlock, 2},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				small := limitSection(order, enhancedBlock, smallCapture, false)
				data := bytes.Repeat(small[:sectionHeaders], headerCount)
				if tc.packets > 0 {
					data = append(data, largeSection(order, tc.kind, bytesInPacket, false)...)
				}
				second := len(data)
				if tc.packets > 1 {
					data = append(data, small...)
				}
				file := openIndexedFixture(t, data)
				if file.Len() != tc.packets || cap(file.records) != tc.packets {
					t.Fatalf("reserved %d slots for %d packets, indexed %d", cap(file.records), tc.packets, file.Len())
				}
				if tc.packets > 0 {
					first, err := file.Packet(0)
					prefix := packetPrefix
					if tc.kind == simpleBlock {
						prefix = blockHeader
					}
					start := leadingBytes + sectionHeaders + prefix
					if err != nil || first.SectionOffset != leadingBytes || !bytes.Equal(first.Raw, data[start:start+bytesInPacket]) {
						t.Fatalf("lost first packet after headers: section %d, bytes %d, error %v", first.SectionOffset, len(first.Raw), err)
					}
				}
				if tc.packets > 1 {
					last, err := file.Packet(1)
					if err != nil || last.SectionOffset != int64(second) || !bytes.Equal(last.Raw, small[sectionHeaders+packetPrefix:sectionHeaders+packetPrefix+smallCapture]) {
						t.Fatalf("lost last packet after large body: %v", err)
					}
				}
			})
		}
	}
}

// TestRemainingPCAPNGCapacity accounts for the current packet, a growing file and the first block limit.
func TestRemainingPCAPNGCapacity(t *testing.T) {
	t.Parallel()
	const (
		metadata  = 4096
		packet    = 1024
		row       = 128
		full      = 32768
		threshold = row * full * 3 / 4
		end       = metadata + packet
	)
	for _, tc := range []struct {
		name       string
		size, want int64
	}{
		{"file grew during scan", 0, 1},
		{"only the packet", end, 1},
		{"below next estimate", end + row - 1, 1},
		{"one further estimate", end + row, 2},
		{"below expansion", end + threshold - 1, threshold / row},
		{"expansion capped", end + threshold, full},
		{"maximum length", 1<<63 - 1, full},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			blocks := ngBlocks{offset: metadata, block: make([]byte, packet)}
			if got := blocks.initialCapacity(tc.size); got != tc.want {
				t.Fatalf("reserved %d slots, want %d", got, tc.want)
			}
		})
	}
}

// TestSparsePCAPNGGrowth replaces a small frame after inspection and requires size verification before publication.
func TestSparsePCAPNGGrowth(t *testing.T) {
	t.Parallel()
	const (
		name   = "growth.pcapng"
		small  = 1024
		larger = 8 * small
	)
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	original := largeSection(binary.LittleEndian, enhancedBlock, small, false)
	write := func(data []byte) {
		t.Helper()
		if err := root.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(original)
	initial, err := root.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	run := chaos.Builder{
		Name:   "larger packet after inspection",
		Faults: []chaos.Fault{{Inject: func() { write(largeSection(binary.LittleEndian, enhancedBlock, larger, false)) }, Remediate: func() { write(original) }}},
		During: []func(*testing.T){func(t *testing.T) {
			file, err := root.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			// Start at the decoder boundary to reproduce a change after the initial verify call.
			index := Offline{file: file, initial: initial, chronological: true}
			err = index.scanNG(bufio.NewReader(file))
			if !errors.Is(err, errCaptureChanged) || index.Len() != 1 || cap(index.records) != 1 {
				t.Fatalf("growing capture reserved %d slots, indexed %d, returned %v", cap(index.records), index.Len(), err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			file, err := OpenOffline(filepath.Join(root.Name(), name))
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			packet, err := file.Packet(0)
			if err != nil || file.Len() != 1 || !bytes.Equal(packet.Raw, original[sectionHeaders+packetPrefix:sectionHeaders+packetPrefix+small]) {
				t.Fatalf("restored capture changed: %v", err)
			}
		}},
	}.Build()
	run(t)
}

// TestPCAPNGIndexRollover reads the final timed and untimed frames across the first block boundary.
func TestPCAPNGIndexRollover(t *testing.T) {
	t.Parallel()
	const (
		captured        = 4
		simpleBytes     = 3
		trailingPackets = 2
	)
	for _, order := range []packetOrder{binary.BigEndian, binary.LittleEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			first := limitSection(order, enhancedBlock, captured, false)
			repeated := bytes.Repeat(first[sectionHeaders:], recordsPerBlock)
			legacy := limitSection(order, legacyBlock, captured, false)
			simple := simpleSection(order, simpleBytes, simpleBytes)
			legacyStart := sectionHeaders + len(repeated)
			simpleStart := legacyStart + len(legacy)
			data := bytes.Join([][]byte{first[:sectionHeaders], repeated, legacy, simple}, nil)
			file := openIndexedFixture(t, data)
			if file.Len() != recordsPerBlock+trailingPackets || len(file.blocks) != 1 || len(file.records) != trailingPackets {
				t.Fatalf("lost rollover records: count %d, complete blocks %d, trailing %d", file.Len(), len(file.blocks), len(file.records))
			}
			const timedStart = sectionHeaders + packetPrefix
			const untimedStart = sectionHeaders + blockHeader
			for _, tc := range []struct {
				index, section int
				raw            []byte
				timed          bool
			}{
				{0, 0, first[timedStart : timedStart+captured], true},
				{recordsPerBlock - 1, 0, first[timedStart : timedStart+captured], true},
				{recordsPerBlock, legacyStart, legacy[timedStart : timedStart+captured], true},
				{recordsPerBlock + 1, simpleStart, simple[untimedStart : untimedStart+simpleBytes], false},
			} {
				packet, err := file.Packet(tc.index)
				if err != nil || packet.SectionOffset != int64(tc.section) || packet.HasTime() != tc.timed || !bytes.Equal(packet.Raw, tc.raw) {
					t.Fatalf("frame %d at section %d has time %t and bytes %x: %v", tc.index, packet.SectionOffset, packet.HasTime(), packet.Raw, err)
				}
			}
		})
	}
}
