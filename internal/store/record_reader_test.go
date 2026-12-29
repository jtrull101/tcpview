package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"reflect"
	"testing"
	"testing/iotest"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const readBlockLimit = 64 << 10

// TestBinaryBlockReads exercises headers and bodies split across the existing record blocks.
func TestBinaryBlockReads(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		tail int
	}{
		{"exact last body", 0},
		{"last header byte on next page", binaryHeaderSize - 1},
		{"body starts on next page", binaryHeaderSize},
		{"one body byte on first page", binaryHeaderSize + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			packets := blockFrames(true)
			first := &packets[0]
			first.Raw = nil
			first.Raw = bytes.Repeat([]byte{0x5a}, readBlockLimit-tc.tail-len(binarySample(t, *first, false)))
			var data []byte
			for _, frame := range packets {
				data = append(data, binarySample(t, frame, false)...)
			}
			reader := boundedWindowReader{bytes.NewReader(data), readBlockLimit}
			got, skipped, err := decodeRange(reader, "fixture.tv1", 0, int64(len(data)), nil, nil)
			if err != nil || skipped != 0 || len(got) != len(packets) {
				t.Fatalf("read %d of %d frames in record blocks, skipped %d: %v", len(got), len(packets), skipped, err)
			}
			for i, frame := range got {
				if !reflect.DeepEqual(frame, packets[i]) || cap(frame.Raw) != len(frame.Raw) {
					t.Fatalf("frame %d changed or exposes the following record", i)
				}
			}
		})
	}
}

// TestRecordReaderFit verifies zero-copy delivery at the exact end of a block.
func TestRecordReaderFit(t *testing.T) {
	t.Parallel()
	const body = "body"
	for _, tc := range []struct {
		name, tail string
	}{
		{"exact", ""},
		{"read ahead", "next"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			block := []byte("header" + body + tc.tail)
			payload := block[len("header"):]
			r := recordReader{input: iotest.ErrReader(os.ErrClosed), free: block[:0], unread: payload}
			got, err := r.take(len(body))
			if err != nil || string(got) != body || &got[0] != &payload[0] || cap(got) != len(body) || string(r.unread) != tc.tail || r.err != nil {
				t.Fatalf("body %q tail %q, deferred error %v: %v", got, r.unread, r.err, err)
			}
		})
	}
}

// TestRecordReaderExactRead ensures the decoder never waits for a second read after an exact delivery.
func TestRecordReaderExactRead(t *testing.T) {
	t.Parallel()
	for _, data := range []string{"header", "frame body"} {
		t.Run(data, func(t *testing.T) {
			t.Parallel()
			stream := io.MultiReader(bytes.NewBufferString(data), iotest.ErrReader(os.ErrClosed))
			r := recordReader{input: stream}
			got, err := r.take(len(data))
			if err != nil || string(got) != data || r.err != nil {
				t.Fatalf("read beyond complete record %q: %v, deferred %v", got, err, r.err)
			}
			if _, err := r.take(1); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("missing subsequent read failure: %v", err)
			}
		})
	}
}

// TestRecordBlockRetention keeps a rejected jumbo body out of the next small match.
func TestRecordBlockRetention(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		size  int
		reuse bool
	}{
		{"ordinary block", readBlockLimit, true},
		{"jumbo body", readBlockLimit + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			block := make([]byte, tc.size)
			r := recordReader{free: block[:0]}
			got := r.recordBuffer(binaryHeaderSize)
			if (&got[0] == &block[0]) != tc.reuse || cap(got) != readBlockLimit {
				t.Fatalf("unclaimed block size %d became a %d byte header buffer", tc.size, cap(got))
			}
		})
	}
}

// Match bufio.Reader's limit on consecutive reads with no data and no error.
const emptyReadLimit = 100

// interruptedRead gives the decoder a finite run of empty reads or a late failure with data.
type interruptedRead struct {
	data          *bytes.Reader
	empty, stalls int
	failure       error
}

// Read makes one byte of progress between consecutive stalls.
func (r *interruptedRead) Read(p []byte) (int, error) {
	if r.stalls > 0 {
		if r.empty > 0 {
			r.empty--
			return 0, nil
		}
		r.stalls--
		n, err := r.data.Read(p[:1])
		r.empty = emptyReadLimit - 1
		return n, err
	}
	n, err := r.data.Read(p)
	if n > 0 && r.failure != nil {
		return n, r.failure
	}
	return n, err
}

// TestBinaryReadRecovery keeps the underlying cause through a partial read and a clean restart.
func TestBinaryReadRecovery(t *testing.T) {
	t.Parallel()
	original := archivePacket(time.Unix(123, 0).UTC(), "test")
	encoded := binarySample(t, original, false)
	for _, tc := range []struct {
		name   string
		reader func(*bytes.Reader) io.Reader
		want   error
	}{
		{"empty reads followed by progress", func(r *bytes.Reader) io.Reader {
			return &interruptedRead{data: r, empty: emptyReadLimit - 1, stalls: 2}
		}, nil},
		{"bounded empty reads", func(r *bytes.Reader) io.Reader { return &interruptedRead{data: r, empty: emptyReadLimit, stalls: 1} }, io.ErrNoProgress},
		{"data and error", func(r *bytes.Reader) io.Reader { return &interruptedRead{data: r, failure: os.ErrClosed} }, os.ErrClosed},
		{"single bytes", func(r *bytes.Reader) io.Reader { return iotest.OneByteReader(r) }, nil},
		{"data and EOF", func(r *bytes.Reader) io.Reader { return iotest.DataErrReader(r) }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var reader io.Reader
			check := func(want error) func(*testing.T) {
				return func(t *testing.T) {
					got, skipped, err := readBinary(reader)
					if !errors.Is(err, want) || skipped != 0 || want != nil && got != nil || want == nil && !reflect.DeepEqual(got, []Packet{original}) {
						t.Fatalf("read %d frames, skipped %d: %v, want %v", len(got), skipped, err, want)
					}
				}
			}
			run := chaos.Builder{
				Name:   tc.name,
				Faults: []chaos.Fault{{Inject: func() { reader = tc.reader(bytes.NewReader(encoded)) }, Remediate: func() { reader = bytes.NewReader(encoded) }}},
				During: []func(*testing.T){check(tc.want)},
				After:  []func(*testing.T){check(nil)},
			}
			run.Build()(t)
		})
	}
}
