package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"testing"
	"testing/iotest"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestSnapshotReadSpace covers a partial block already in memory and a short unread section on disk.
func TestSnapshotReadSpace(t *testing.T) {
	t.Parallel()
	const prefix = 3
	for _, tc := range []struct {
		name                            string
		buffered, remaining, size, want int
		err                             error
	}{
		{"empty", 0, 0, binaryHeaderSize, 0, io.EOF},
		{"only a header", 0, binaryHeaderSize, binaryHeaderSize, binaryHeaderSize, nil},
		{"partial header", 0, binaryHeaderSize - 1, binaryHeaderSize, binaryHeaderSize - 1, io.ErrUnexpectedEOF},
		{"short split body", prefix, 16, 8, prefix + 16, nil},
		{"normal split block", prefix, readBlockLimit, 8, readBlockLimit, nil},
		{"missing body tail", prefix, 0, 8, prefix, io.ErrUnexpectedEOF},
		{"truncated maximum body", 0, 1, maxBinarySize, 1, io.ErrUnexpectedEOF},
		{"complete jumbo body", prefix, readBlockLimit, readBlockLimit + prefix, readBlockLimit + prefix, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := bytes.Repeat([]byte{1}, tc.remaining+1)
			partial := make([]byte, tc.buffered)
			input := io.LimitReader(bytes.NewReader(data), int64(tc.remaining))
			r := recordReader{input: input, unread: partial, free: partial[:0]}
			got, err := r.take(tc.size)
			if !errors.Is(err, tc.err) || cap(r.free) != tc.want {
				t.Fatalf("reserved %d bytes, want %d, error %v, want %v", cap(r.free), tc.want, err, tc.err)
			}
			if tc.err != nil {
				if got != nil {
					t.Fatal("published an incomplete record")
				}
				return
			}
			if cap(got) != tc.size || !bytes.Equal(got, append(partial, data...)[:tc.size]) {
				t.Fatalf("invalid %d-byte record or exposed trailing bytes", tc.size)
			}
		})
	}
}

// BenchmarkSnapshotRange compares whole indexed sections without including file setup.
func BenchmarkSnapshotRange(b *testing.B) {
	const payloadBytes = 1 << 10
	for _, suffix := range []string{binarySuffix, archiveSuffix} {
		for _, count := range []int{1, 8, 256, 1024} {
			b.Run(fmt.Sprintf("%s/%d", suffix, count), func(b *testing.B) {
				frame := archivePacket(time.Unix(1, 0), "frame")
				frame.Raw = make([]byte, payloadBytes)
				frame.Length = len(frame.Raw)
				writer := Archive{opts: ArchiveOptions{Binary: suffix == binarySuffix}}
				record, err := writer.encode(&frame)
				if err != nil {
					b.Fatal(err)
				}
				data := bytes.Repeat(record, count)
				source := bytes.NewReader(data)
				size := int64(len(data))
				b.ReportAllocs()
				b.SetBytes(size)
				for b.Loop() {
					packets, skipped, err := decodeRange(source, "capture"+suffix, 0, size, nil, nil)
					if err != nil || skipped != 0 || len(packets) != count || !bytes.Equal(packets[count-1].Raw, frame.Raw) {
						b.Fatalf("read %d packets, skipped %d: %v", len(packets), skipped, err)
					}
				}
			})
		}
	}
}

// snapshotReadProbe records allocated space before the limited input fills it.
type snapshotReadProbe struct {
	input    io.Reader
	capacity int
}

// Read observes the caller's buffer without modifying its size or read behavior.
func (p *snapshotReadProbe) Read(data []byte) (int, error) {
	p.capacity = max(p.capacity, cap(data))
	return p.input.Read(data)
}

// TestShortSnapshotSpace checks private buffer sizes and decoded bytes for short sections of each format.
func TestShortSnapshotSpace(t *testing.T) {
	t.Parallel()
	packet := archivePacket(time.Unix(246, 0).UTC(), "short")
	line := appendLiveLine(nil, &packet)
	for _, tc := range []struct {
		name, path string
		data       []byte
		extra      int
	}{
		{"binary", "short.tv1", binarySample(t, packet, false), 0},
		{"JSONL", "short.jsonl", line, 1},
		{"unterminated JSONL", "short.jsonl", bytes.TrimSuffix(line, []byte{'\n'}), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var source io.Reader
			check := func(want error) func(*testing.T) {
				return func(t *testing.T) {
					probe := &snapshotReadProbe{input: source}
					input := io.LimitReader(probe, int64(len(tc.data)))
					frames, skipped, err := decodeSection(tc.path, input, nil, nil)
					if !errors.Is(err, want) || skipped != 0 || want != nil && frames != nil || want == nil && !reflect.DeepEqual(frames, []Packet{packet}) {
						t.Fatalf("decoded %+v, skipped %d: %v, want %v", frames, skipped, err, want)
					}
					if probe.capacity != len(tc.data)+tc.extra {
						t.Fatalf("allocated %d bytes for a %d-byte snapshot with %d spare", probe.capacity, len(tc.data), tc.extra)
					}
				}
			}
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { source = io.MultiReader(bytes.NewReader(tc.data[:1]), iotest.ErrReader(os.ErrClosed)) },
					Remediate: func() { source = io.MultiReader(bytes.NewReader(tc.data), bytes.NewBufferString("later append")) },
				}},
				During: []func(*testing.T){check(os.ErrClosed)},
				After:  []func(*testing.T){check(nil)},
			}.Build()
			run(t)
		})
	}
}

// TestSnapshotBlockLimit caps scanner storage for a section larger than one block.
func TestSnapshotBlockLimit(t *testing.T) {
	t.Parallel()
	data := bytes.Repeat([]byte{'\n'}, readBlockLimit+1)
	probe := &snapshotReadProbe{input: bytes.NewReader(data)}
	frames, skipped, err := decodeSection("large.jsonl", io.LimitReader(probe, int64(len(data))), nil, nil)
	if err != nil || skipped != 0 || len(frames) != 0 || probe.capacity != readBlockLimit {
		t.Fatalf("large scan reserved %d bytes, read %d packets, skipped %d: %v", probe.capacity, len(frames), skipped, err)
	}
}

// TestReadAhead checks that only a known section reduces storage, including on 32-bit platforms.
func TestReadAhead(t *testing.T) {
	t.Parallel()
	const capacity = 256
	for _, tc := range []struct {
		name  string
		input io.Reader
		want  int
	}{
		{"stream", bytes.NewReader(nil), capacity},
		{"exhausted", io.LimitReader(bytes.NewReader(nil), -1), 0},
		{"empty", io.LimitReader(bytes.NewReader(nil), 0), 0},
		{"one byte", io.LimitReader(bytes.NewReader(nil), 1), 1},
		{"exact block", io.LimitReader(bytes.NewReader(nil), capacity), capacity},
		{"large file", io.LimitReader(bytes.NewReader(nil), 1<<50), capacity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := readAhead(tc.input, capacity); got != tc.want {
				t.Fatalf("reserved %d bytes, want %d", got, tc.want)
			}
		})
	}
}
