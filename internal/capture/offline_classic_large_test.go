package capture

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// classicFixture builds a file with one valid record and independent captured and wire lengths.
func classicFixture(format classicFormat, snap, size, wire, second, fraction uint32) []byte {
	header := format.secondHeader(snap, size, wire)
	record := header[len(header)-classicRecordHeader:]
	format.order.PutUint32(record, second)
	const fractionField = 4
	format.order.PutUint32(record[fractionField:], fraction)
	data := append(header[:classicHeaderBytes], record...)
	data = append(data, bytes.Repeat([]byte{0x6c}, int(size))...)
	data[len(data)-1] = 0x5d
	return data
}

// openClassicFrames shares the same file header and buffered input as the scanner.
func openClassicFrames(t *testing.T, format classicFormat, data []byte) classicFrames {
	t.Helper()
	input := bufio.NewReader(bytes.NewReader(data))
	decoder, err := pcapgo.NewReader(input)
	if err != nil {
		t.Fatal(err)
	}
	return classicFrames{decoder: decoder, input: input, order: format.order}
}

// TestLargeClassicStorage requires reuse across full and smaller records and checks the following ordinary frame.
func TestLargeClassicStorage(t *testing.T) {
	t.Parallel()
	const firstSize = decoderEagerBytes + 3
	for _, format := range classicFormats() {
		t.Run(format.name, func(t *testing.T) {
			t.Parallel()
			const ordinary = 64
			sizes := [...]uint32{decoderEagerBytes, firstSize, firstSize, firstSize - 1, ordinary}
			var data []byte
			for i, size := range sizes {
				packet := classicFixture(format, firstSize, size, size, ^uint32(0), format.limit-1)
				if i == 0 {
					data = packet
				} else {
					data = append(data, packet[classicHeaderBytes:]...)
				}
			}
			frames := openClassicFrames(t, format, data)
			reference, err := pcapgo.NewReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			cursor := int64(classicHeaderBytes)
			var first *byte
			for i, size := range sizes {
				header, err := frames.input.Peek(classicRecordHeader)
				if err != nil {
					t.Fatal(err)
				}
				cursor += classicRecordHeader
				want, metadata, err := reference.ZeroCopyReadPacketData()
				if err != nil {
					t.Fatal(err)
				}
				body, info, err := frames.read(header, cursor, int64(len(data)))
				if err != nil || !bytes.Equal(want, body) || !reflect.DeepEqual(info, metadata) {
					t.Fatalf("record %d differs from pcapgo: got %+v, want %+v: %v", i, info, metadata, err)
				}
				cursor += int64(size)
				if size <= decoderEagerBytes {
					if first == nil && frames.raw != nil {
						t.Fatal("allocated a large buffer at the cutoff")
					}
					continue
				}
				if cap(body) != len(body) {
					t.Fatalf("record %d exposes %d bytes of storage for %d captured bytes", i, cap(body), len(body))
				}
				if first == nil {
					first = &body[0]
				}
				if &body[0] != first || cap(frames.raw) != firstSize {
					t.Fatalf("record %d did not reuse its bounded buffer", i)
				}
			}
			if _, err := frames.input.ReadByte(); !errors.Is(err, io.EOF) {
				t.Fatalf("trailing packet bytes: %v", err)
			}
		})
	}
}

// TestLargeClassicBounds checks size diagnostics before a large allocation or a read beyond the snapshot.
func TestLargeClassicBounds(t *testing.T) {
	t.Parallel()
	const size = decoderEagerBytes + 1
	for _, tc := range []struct {
		name       string
		snap, wire uint32
		available  int64
		match      string
		cause      error
	}{
		{"short snap", size - 1, size, size, "capture length exceeds snap length", nil},
		{"short wire", size, size - 1, size, "capture length exceeds original packet length", nil},
		{"both too small", size - 1, size - 1, 0, "capture length exceeds snap length", nil},
		{"body missing", size, size, 0, "", io.EOF},
		{"body truncated", size, size, size - 1, "", io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			format := classicFormats()[0]
			data := classicFixture(format, tc.snap, size, tc.wire, 1, 0)
			frames := openClassicFrames(t, format, data)
			const offset = classicHeaderBytes + classicRecordHeader
			// The descriptor has extra bytes if somebody has appended since the original stat.
			raw, _, err := frames.read(data[classicHeaderBytes:offset], offset, offset+tc.available)
			if err == nil || len(raw) != 0 || frames.raw != nil || tc.cause != nil && !errors.Is(err, tc.cause) || !strings.Contains(err.Error(), tc.match) {
				t.Fatalf("got %d bytes and %v, expected %q %v without allocating", len(raw), err, tc.match, tc.cause)
			}
		})
	}
}

// TestLargeClassicRecovery interrupts both header and payload and reopens the intact record at the same offset.
func TestLargeClassicRecovery(t *testing.T) {
	t.Parallel()
	const size = decoderEagerBytes + 1
	for _, tc := range []struct {
		name  string
		cut   int
		cause error
	}{
		// Direct discard reports EOF. The public scanner checks the whole header before dispatch.
		{"short header", classicHeaderBytes + classicRecordHeader - 1, io.EOF},
		{"short body", classicHeaderBytes + classicRecordHeader + size - 1, io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			format := classicFormats()[0]
			complete := classicFixture(format, size, size, size+wireExtra, 42, format.limit-1)
			const offset = classicHeaderBytes + classicRecordHeader
			source := complete
			read := func(t *testing.T) ([]byte, error) {
				t.Helper()
				frames := openClassicFrames(t, format, source)
				body, _, err := frames.read(complete[classicHeaderBytes:offset], offset, int64(len(complete)))
				return body, err
			}
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { source = complete[:tc.cut] },
					Remediate: func() { source = complete },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					if _, err := read(t); !errors.Is(err, tc.cause) {
						t.Errorf("interrupted decoder got %v, want %v", err, tc.cause)
					}
					path := filepath.Join(t.TempDir(), "short.pcap")
					if err := os.WriteFile(path, source, 0400); err != nil {
						t.Fatal(err)
					}
					file, err := OpenOffline(path)
					if file != nil {
						testsupport.Cleanup(t, file.Close)
						t.Fatal("accepted short file")
					}
					if !errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(err.Error(), "index record 1:") {
						t.Fatalf("unexpected scan diagnostic: %v", err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if got, err := read(t); err != nil || !bytes.Equal(got, complete[offset:]) {
						t.Fatalf("restored body %d: %v", len(got), err)
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// FuzzLargeClassic compares a complete bounded read with the full pinned PCAP decoder.
func FuzzLargeClassic(f *testing.F) {
	for kind := range byte(4) {
		f.Add(kind, uint16(0), uint16(0), uint32(0), uint32(0))
		f.Add(kind, ^uint16(0), ^uint16(0), ^uint32(0), ^uint32(0))
	}
	f.Fuzz(func(t *testing.T, kind byte, extra, omitted uint16, second, fraction uint32) {
		formats := classicFormats()
		format := formats[int(kind)%len(formats)]
		size := decoderEagerBytes + 1 + uint32(extra)
		data := classicFixture(format, size, size, size+uint32(omitted), second, fraction%format.limit)
		reference, err := pcapgo.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		expected, metadata, err := reference.ZeroCopyReadPacketData()
		if err != nil {
			t.Fatal(err)
		}
		frames := openClassicFrames(t, format, data)
		const offset = classicHeaderBytes + classicRecordHeader
		got, ci, err := frames.read(data[classicHeaderBytes:offset], offset, int64(len(data)))
		if err != nil || !bytes.Equal(got, expected) || !reflect.DeepEqual(ci, metadata) {
			t.Fatalf("PCAP differs from decoder: got %+v, want %+v: %v", ci, metadata, err)
		}
	})
}

// BenchmarkOfflineClassicPackets measures the initial scan, including the fixed header and second frame.
func BenchmarkOfflineClassicPackets(b *testing.B) {
	for _, tc := range []struct {
		name string
		size uint32
	}{
		{"ordinary", 1024},
		{"at cutoff", decoderEagerBytes},
		{"past cutoff", decoderEagerBytes + 1},
		{"maximum", maxRecordSize},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := classicFormats()[0].secondHeader(tc.size, tc.size, tc.size)
			data = append(data, make([]byte, tc.size)...)
			path := filepath.Join(b.TempDir(), "pair.pcap")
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
				if err := file.Close(); err != nil || file.Len() != 2 {
					b.Fatalf("indexed %d: %v", file.Len(), err)
				}
			}
		})
	}
}
