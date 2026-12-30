package capture

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// packetOrder reads and appends fields in the fixture's section byte order.
type packetOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

const (
	decoderEagerBytes = 262144    // pcapgo v1.8.1 eagerReadMax
	sectionHeaders    = 28 + 2*20 // One section and two interfaces from limitSection.
	wireExtra         = 23
)

// largeSection expands the single packet in a two-interface section, preserving each interface ID.
func largeSection(order packetOrder, kind, size uint32, options bool) []byte {
	const sizeOffset, packetWireOffset, word = 4, 24, 4
	wire := size + wireExtra
	data := limitSection(order, kind, size, false)
	packet := data[sectionHeaders:]
	prefix := uint32(packetPrefix)
	if kind == simpleBlock {
		data = simpleSection(order, size, wire)
		packet = data[sectionHeaders:]
		prefix = blockHeader
	} else {
		order.PutUint32(packet[capturedOffset:], size)
		order.PutUint32(packet[packetWireOffset:], wire)
	}
	padded := (size + word - 1) &^ (word - 1)
	length := prefix + padded + trailerSize
	if options {
		length += word // End of options.
	}
	order.PutUint32(packet[sizeOffset:], length)
	data = data[:sectionHeaders+prefix]
	data = append(data, bytes.Repeat([]byte{0x5a}, int(size))...)
	data[len(data)-1] = 0xc7
	data = append(data, bytes.Repeat([]byte{0xee}, int(padded-size))...)
	if options {
		data = order.AppendUint32(data, 0)
	}
	return order.AppendUint32(data, length)
}

// TestLargePacketStorage checks the decoder boundary and the first packet after borrowed data.
func TestLargePacketStorage(t *testing.T) {
	t.Parallel()
	for _, order := range []packetOrder{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name            string
			kind, size      uint32
			options, borrow bool
		}{
			{"at decoder limit", enhancedBlock, decoderEagerBytes, false, false},
			{"enhanced three padding bytes", enhancedBlock, decoderEagerBytes + 1, false, true},
			{"legacy two padding bytes", legacyBlock, decoderEagerBytes + 2, false, true},
			{"simple one padding byte", simpleBlock, decoderEagerBytes + 3, false, true},
			{"simple aligned", simpleBlock, decoderEagerBytes + 4, false, true},
			{"enhanced options", enhancedBlock, decoderEagerBytes + 1, true, false},
			{"legacy options", legacyBlock, decoderEagerBytes + 1, true, false},
		} {
			t.Run(fmt.Sprintf("%v/%s", order, tc.name), func(t *testing.T) {
				t.Parallel()
				first := largeSection(order, tc.kind, tc.size, tc.options)
				const small = 4
				data := append(first, limitSection(binary.LittleEndian, enhancedBlock, small, false)...)
				blocks := ngBlocks{input: bufio.NewReader(bytes.NewReader(data))}
				if _, err := blocks.newReader(); err != nil {
					t.Fatal(err)
				}
				raw, ci, err := blocks.nextPacket()
				if err != nil || len(raw) != int(tc.size) || ci.CaptureLength != len(raw) || ci.Length != len(raw)+wireExtra {
					t.Fatalf("large packet lengths %d, %+v: %v", len(raw), ci, err)
				}
				prefix, index := packetPrefix, 1
				at := time.Unix(0, int64(time.Microsecond))
				if tc.kind == simpleBlock {
					prefix, index, at = blockHeader, 0, time.Time{}
				}
				if ci.InterfaceIndex != index || !ci.Timestamp.Equal(at) || blocks.offset != sectionHeaders {
					t.Fatalf("large packet metadata %+v, offset %d", ci, blocks.offset)
				}
				expected := first[sectionHeaders:]
				if !bytes.Equal(blocks.block, expected) || !bytes.Equal(raw, expected[prefix:prefix+len(raw)]) {
					t.Fatal("changed original packet or framing")
				}
				if borrowed := &raw[0] == &blocks.block[prefix]; borrowed != tc.borrow || borrowed && cap(raw) != len(raw) {
					t.Fatalf("decoder storage borrowed %t, want %t, capacity %d", borrowed, tc.borrow, cap(raw))
				}
				next, info, err := blocks.nextPacket()
				if err != nil || info.CaptureLength != small || !bytes.Equal(next, bytes.Repeat([]byte{0xab}, small)) || blocks.offset != int64(len(first)+sectionHeaders) {
					t.Fatalf("following packet changed: size %d, offset %d: %v", len(next), blocks.offset, err)
				}
				if _, _, err := blocks.nextPacket(); err != io.EOF {
					t.Fatalf("unexpected trailing frame: %v", err)
				}
			})
		}
	}
}

// TestLargePacketRecovery rejects broken large frames and rereads restored data after the next section.
func TestLargePacketRecovery(t *testing.T) {
	t.Parallel()
	const size = decoderEagerBytes + 1
	const interfaceID, secondSnap, wireOffset, word = 8, sectionHeaders - 8, 24, 4
	for _, tc := range []struct {
		name    string
		kind    uint32
		options bool
		damage  func([]byte)
		want    string
	}{
		{"unknown interface", enhancedBlock, false, func(data []byte) {
			binary.BigEndian.PutUint32(data[sectionHeaders+interfaceID:], 2)
		}, "Interface id 2 not present"},
		{"short wire length", enhancedBlock, false, func(data []byte) {
			binary.BigEndian.PutUint32(data[sectionHeaders+wireOffset:], size-1)
		}, "invalid captured frame length"},
		{"snapshot limit", legacyBlock, false, func(data []byte) {
			binary.BigEndian.PutUint32(data[secondSnap:], size-1)
		}, "exceeds declared snapshot length"},
		{"bad trailer", simpleBlock, false, func(data []byte) {
			data[len(data)-1] ^= 1
		}, "pcapng block lengths disagree"},
		{"short simple data", simpleBlock, false, func(data []byte) {
			const firstSnap = 28 + 12
			binary.BigEndian.PutUint32(data[firstSnap:], size+word)
		}, "short simple packet data"},
		{"invalid terminator", enhancedBlock, true, func(data []byte) {
			data[len(data)-trailerSize-1] = 1
		}, "invalid pcapng option terminator"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first := largeSection(binary.BigEndian, tc.kind, size, tc.options)
			const small = 4
			original := append(first, limitSection(binary.LittleEndian, enhancedBlock, small, false)...)
			broken := bytes.Clone(original)
			tc.damage(broken[:len(first)])
			const name = "large.pcapng"
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, root.Close)
			path := filepath.Join(root.Name(), name)
			write := func(data []byte) func() {
				return func() {
					if err := root.WriteFile(name, data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			run := chaos.Builder{
				Name:   tc.name,
				Faults: []chaos.Fault{{Inject: write(broken), Remediate: write(original)}},
				During: []func(*testing.T){func(t *testing.T) {
					file, err := OpenOffline(path)
					if file != nil {
						defer testsupport.Cleanup(t, file.Close)
					}
					if file != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("expected %q, got %v", tc.want, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					file, err := OpenOffline(path)
					if err != nil {
						t.Fatal(err)
					}
					defer testsupport.Cleanup(t, file.Close)
					last, err := file.Packet(1)
					if err != nil || file.Len() != 2 || last.SectionOffset != int64(len(first)) || !bytes.Equal(last.Raw, bytes.Repeat([]byte{0xab}, small)) {
						t.Fatalf("second section changed: %v", err)
					}
					start := sectionHeaders + packetPrefix
					if tc.kind == simpleBlock {
						start = sectionHeaders + blockHeader
					}
					got, err := file.Packet(0)
					if err != nil || got.Length != size+wireExtra || !bytes.Equal(got.Raw, first[start:start+size]) {
						t.Fatalf("recovered frame changed: size %d: %v", len(got.Raw), err)
					}
					if onDisk, err := root.ReadFile(name); err != nil || !bytes.Equal(original, onDisk) {
						t.Fatalf("changed input file: %v", err)
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// BenchmarkOfflineLargePackets includes a real index and close on both sides of the decoder cutoff.
func BenchmarkOfflineLargePackets(b *testing.B) {
	for _, tc := range []struct {
		name       string
		kind, size uint32
	}{
		{"ordinary", enhancedBlock, 1024},
		{"at cutoff", enhancedBlock, decoderEagerBytes},
		{"past cutoff", legacyBlock, decoderEagerBytes + 1},
		{"maximum simple", simpleBlock, maxRecordSize},
		{"maximum enhanced", enhancedBlock, maxRecordSize},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := largeSection(binary.LittleEndian, tc.kind, tc.size, false)
			path := filepath.Join(b.TempDir(), "single.pcapng")
			if err := os.WriteFile(path, data, 0400); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(tc.size))
			b.ReportAllocs()
			for b.Loop() {
				file, err := OpenOffline(path)
				if err != nil {
					b.Fatal(err)
				}
				if err := file.Close(); err != nil || file.Len() != 1 {
					b.Fatalf("indexed %d: %v", file.Len(), err)
				}
			}
		})
	}
}

// TestLargePacketHeaders verifies the exact decoder-facing packet and original file bytes.
func TestLargePacketHeaders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind, prefix uint32
	}{{simpleBlock, blockHeader}, {enhancedBlock, packetPrefix}, {legacyBlock, packetPrefix}} {
		t.Run(fmt.Sprintf("kind %d", tc.kind), func(t *testing.T) {
			t.Parallel()
			order := binary.BigEndian
			first := largeSection(order, tc.kind, decoderEagerBytes+1, false)
			blocks := ngBlocks{input: bufio.NewReader(bytes.NewReader(first))}
			decoder, err := io.ReadAll(&blocks)
			if err != nil {
				t.Fatal(err)
			}
			want := bytes.Clone(first[:sectionHeaders+tc.prefix])
			const lengthOffset = 4
			size := tc.prefix + trailerSize
			order.PutUint32(want[sectionHeaders+lengthOffset:], size)
			if tc.kind != simpleBlock {
				order.PutUint32(want[sectionHeaders+capturedOffset:], 0)
			}
			want = order.AppendUint32(want, size)
			if !bytes.Equal(decoder, want) || !bytes.Equal(blocks.block, first[sectionHeaders:]) {
				t.Fatalf("decoder received %d bytes, expected %d and intact original", len(decoder), len(want))
			}
		})
	}
}

// FuzzLargePacket compares borrowed data and metadata with pcapgo reading the entire original block.
func FuzzLargePacket(f *testing.F) {
	kinds := [...]uint32{simpleBlock, enhancedBlock, legacyBlock}
	for _, big := range []bool{false, true} {
		for _, selector := range []byte{0, 1, 2} {
			f.Add(big, selector, uint16(0), uint16(0), uint32(0), uint32(1))
		}
	}
	f.Fuzz(func(t *testing.T, big bool, selector byte, extra, omitted uint16, high, low uint32) {
		var order packetOrder = binary.LittleEndian
		if big {
			order = binary.BigEndian
		}
		kind := kinds[int(selector)%len(kinds)]
		size := decoderEagerBytes + 1 + uint32(extra)
		data := largeSection(order, kind, size, false)
		block := data[sectionHeaders:]
		wire := size + uint32(omitted)
		const original, ticksHigh, ticksLow, wireOffset = 8, 12, 16, 24
		if kind == simpleBlock {
			order.PutUint32(block[original:], wire)
		} else {
			order.PutUint32(block[ticksHigh:], high)
			order.PutUint32(block[ticksLow:], low)
			order.PutUint32(block[wireOffset:], wire)
		}
		reference, err := pcapgo.NewNgReader(bytes.NewReader(data), pcapgo.NgReaderOptions{WantMixedLinkType: true})
		if err != nil {
			t.Fatal(err)
		}
		expected, metadata, err := reference.ZeroCopyReadPacketData()
		if err != nil {
			t.Fatal(err)
		}
		blocks := ngBlocks{input: bufio.NewReader(bytes.NewReader(data))}
		if _, err := blocks.newReader(); err != nil {
			t.Fatal(err)
		}
		got, ci, err := blocks.nextPacket()
		if err != nil || !bytes.Equal(got, expected) || !reflect.DeepEqual(ci, metadata) {
			t.Fatalf("large packet differs from decoder: got %+v, expected %+v: %v", ci, metadata, err)
		}
	})
}
