package export

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// stageWrites records the bytes actually sent to a stage and can fail a selected write.
type stageWrites struct {
	body          bytes.Buffer
	calls, failAt int
}

// Write injects a destination failure before accepting the selected block.
func (w *stageWrites) Write(data []byte) (int, error) {
	w.calls++
	if w.calls == w.failAt {
		return 0, io.ErrClosedPipe
	}
	return w.body.Write(data)
}

// emitBlocks writes timed, untimed or mixed sections, using the original stream as a byte reference.
func emitBlocks(s *sectionWriter, count, size, untimedEvery, sectionSize int) error {
	p := exportPacket(time.Unix(1, 0), strings.Repeat("x", size))
	plan := sectionPlan{untimed: keyOf(p), reserve: untimedEvery != 0}
	for i := range count {
		p.SectionOffset = int64(i / sectionSize)
		p.Time = time.Unix(int64(i+1), 0)
		if untimedEvery != 0 && i%untimedEvery == 0 {
			p.Time = time.Time{}
		}
		p.Raw[0]++
		if err := s.write(p, plan); err != nil {
			return err
		}
	}
	return s.finish()
}

// TestExportStageBatches compares every byte and bounds file writes across block and section transitions.
func TestExportStageBatches(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                                   string
		count, size, untimedEvery, sectionSize int
	}{
		{"single", 1, 19, 0, 1},
		{"first batched simple view", 256, 15, 1, 256},
		{"load view", 1000, 15, 0, 1000},
		{"simple view", 1000, 15, 1, 1000},
		{"mixed with untimed tail", 2049, 111, 8, 61},
		{"large live view", 26240, 1066, 0, 26240},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var original bytes.Buffer
			ref := sectionWriter{output: &original}
			if err := emitBlocks(&ref, tc.count, tc.size, tc.untimedEvery, tc.sectionSize); err != nil {
				t.Fatal(err)
			}
			var dst stageWrites
			stream := newSectionWriter(&dst, tc.count)
			if err := emitBlocks(&stream, tc.count, tc.size, tc.untimedEvery, tc.sectionSize); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(dst.body.Bytes(), original.Bytes()) {
				t.Fatal("output changed")
			}
			const batchBytes = 64 << 10
			if want := (original.Len() + batchBytes - 1) / batchBytes; dst.calls != want {
				t.Fatalf("%d stage writes for %d bytes, want %d", dst.calls, original.Len(), want)
			}
		})
	}
}

// TestExportStageRecovery checks that a failed full block or final tail cannot be reported as flushed.
func TestExportStageRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                        string
		count, failAt, untimedEvery int
	}{
		{"timed tail", 1, 1, 0},
		{"small section", 1, 1, 1},
		{"below threshold", 255, 1, 1},
		{"full block", 1000, 1, 1},
		{"partial tail", 1000, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const frameSize = 66
			var dst stageWrites
			send := func() error {
				stream := newSectionWriter(&dst, tc.count)
				return emitBlocks(&stream, tc.count, frameSize, tc.untimedEvery, tc.count)
			}
			run := chaos.Builder{Name: tc.name,
				Faults: []chaos.Fault{{Inject: func() { dst.failAt = tc.failAt }, Remediate: func() { dst = stageWrites{} }}},
				During: []func(*testing.T){func(t *testing.T) {
					if err := send(); !errors.Is(err, io.ErrClosedPipe) || dst.calls != tc.failAt {
						t.Fatalf("lost write %d failure after %d calls: %v", tc.failAt, dst.calls, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if err := send(); err != nil || dst.body.Len() <= tc.count*frameSize {
						t.Fatalf("recovery wrote %d bytes: %v", dst.body.Len(), err)
					}
					if tc.count < 256 && tc.untimedEvery == 1 && dst.calls != tc.count+1 {
						t.Fatalf("small selection lost direct output: %d writes", dst.calls)
					}
				}},
			}.Build()
			run(t)
		})
	}
}
