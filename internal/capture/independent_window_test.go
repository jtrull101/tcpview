package capture

import (
	"errors"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestIndependentWindow verifies unrelated session reads complete before a pending write resumes.
func TestIndependentWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := store.NewArchiveSession()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			older, blocked, live := pipelineFrame(1), pipelineFrame(2), pipelineFrame(3)
			if err := writer.Write(older); err != nil {
				t.Fatal(err)
			}
			entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
				close(entered)
				<-release
				return writer.WriteBatch(batch)
			})
			reader := session.Reader(dir)
			input := make(chan store.Packet, 2)
			input <- blocked
			input <- live
			close(input)
			run := chaos.Builder{Name: "unrelated stalled batch", Faults: []chaos.Fault{{
				Inject:    func() { go func() { defer close(done); p.Run(input) }(); <-entered },
				Remediate: func() { close(release); <-done },
			}}, During: []func(*testing.T){func(t *testing.T) {
				type result struct {
					frames []store.Packet
					err    error
				}
				missing := pipelineFrame(0)
				p.gaps.Record(missing.Time)
				for _, target := range []store.Packet{older, live, missing} {
					ready := make(chan result, 1)
					go func() { frames, err := p.Window(reader, target.Time, target.Time); ready <- result{frames, err} }()
					select {
					case got := <-ready:
						if target.Time.Equal(missing.Time) {
							if !errors.Is(got.err, ErrArchiveGap) || len(got.frames) != 0 {
								t.Fatalf("missing archive loss: %v", got)
							}
							continue
						}
						if got.err != nil || len(got.frames) != 1 || got.frames[0].Length != target.Length {
							t.Fatalf("window %v", got)
						}
					case <-time.After(2 * time.Second):
						t.Errorf("unrelated window %d waited for writer", target.Length)
						return
					}
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if p.batches != 1 {
					t.Fatalf("completed batches %d", p.batches)
				}
				frames, err := p.Window(reader, older.Time, live.Time)
				if err != nil || len(frames) != 3 || frames[1].Length != blocked.Length {
					t.Fatalf("drained %v: %v", frames, err)
				}
			}}}.Build()
			run(t)
		})
	}
}

// TestIndependentWindowOverlap requires the commit lock for ties and uncertain queue order.
func TestIndependentWindowOverlap(t *testing.T) {
	t.Parallel()
	reader := store.NewArchiveSession().Reader(t.TempDir())
	for _, tc := range []struct {
		name    string
		indices []int
		target  int
	}{
		{"first", []int{1, 2, 3}, 1}, {"tie", []int{2, 2, 3}, 2}, {"unordered", []int{2, 1, 3}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
			for _, i := range tc.indices {
				p.accept(pipelineFrame(i))
			}
			at := pipelineFrame(tc.target).Time
			if read, _ := p.independentWindow(reader, at, at); read != nil {
				t.Fatal("accepted uncertain pending range")
			}
			if read, _ := p.independentWindow(store.NewArchiveReader(t.TempDir()), at, at); read != nil {
				t.Fatal("accepted unindexed history")
			}
		})
	}
}
