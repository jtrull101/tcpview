package testsupport

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"testing"
	"testing/iotest"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestSamples checks independent streams against their public seed and validates each bound.
func TestSamples(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		seed  byte
		limit int
	}{
		{"only value", 0, 1},
		{"uneven range", 7, 257},
		{"full bound", 255, math.MaxInt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			left, right := NewSamples(tc.seed), NewSamples(tc.seed)
			left.Fill(nil)
			const length = 1024
			first, expected := make([]byte, length), make([]byte, length)
			left.Fill(first)
			if _, err := io.ReadFull(rand.NewChaCha8([32]byte{tc.seed}), expected); err != nil || !bytes.Equal(first, expected) {
				t.Fatalf("wrong stream for seed %d: %v", tc.seed, err)
			}
			right.Fill(expected)
			const draws = 4096
			for i := range draws {
				a, b := left.Index(tc.limit), right.Index(tc.limit)
				if a != b || a < 0 || a >= tc.limit || left.Port() != right.Port() {
					t.Fatalf("draw %d returned %d and %d with bound %d", i, a, b, tc.limit)
				}
			}
		})
	}
}

// TestSamplePorts checks both bytes even when the reader returns them separately.
func TestSamplePorts(t *testing.T) {
	t.Parallel()
	samples := Samples{input: iotest.OneByteReader(bytes.NewReader([]byte{0, 0, 0x12, 0x34, 0xff, 0xff}))}
	for _, want := range []uint16{0, 0x1234, math.MaxUint16} {
		if got := samples.Port(); got != want {
			t.Fatalf("port %d, want %d", got, want)
		}
	}
}

// TestSampleIndex checks rejection of an out-of-range draw before returning the next value.
func TestSampleIndex(t *testing.T) {
	t.Parallel()
	const limit, want = 257, 256
	samples := Samples{input: iotest.OneByteReader(bytes.NewReader([]byte{1, 1, 1, 0}))}
	if got := samples.Index(limit); got != want {
		t.Fatalf("index %d, want %d", got, want)
	}
}

// TestSampleBounds rejects invalid fixture limits before indexing any input.
func TestSampleBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		limit int
	}{{"negative", -1}, {"empty", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if recover() == nil {
					t.Fatal("accepted invalid bound")
				}
			}()
			NewSamples(1).Index(tc.limit)
		})
	}
}

// TestSampleRecovery fails the broken draw and resumes at the original position after repair.
func TestSampleRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		fault func() io.Reader
		draw  func(Samples) int
		want  error
	}{
		{"failed index", func() io.Reader { return iotest.ErrReader(io.ErrClosedPipe) }, func(s Samples) int { return s.Index(256) }, io.ErrClosedPipe},
		{"short payload", func() io.Reader { return bytes.NewReader([]byte{1}) }, func(s Samples) int { var data [2]byte; s.Fill(data[:]); return int(data[1]) }, io.ErrUnexpectedEOF},
		{"short port", func() io.Reader { return bytes.NewReader([]byte{1}) }, func(s Samples) int { return int(s.Port()) }, io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const seed = 42
			stream := NewSamples(seed)
			healthy := stream
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { stream = Samples{input: tc.fault()} },
					Remediate: func() { stream = healthy },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					defer func() {
						if err, ok := recover().(error); !ok || !errors.Is(err, tc.want) {
							t.Fatalf("draw failure %v, want %v", err, tc.want)
						}
					}()
					tc.draw(stream)
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if tc.draw(stream) != tc.draw(NewSamples(seed)) {
						t.Fatal("resumed at the wrong position")
					}
				}},
			}.Build()
			run(t)
		})
	}
}
