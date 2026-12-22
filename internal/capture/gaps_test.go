package capture

import (
	"errors"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestArchiveGaps checks inclusive edges, separate seconds and reversed delivery.
func TestArchiveGaps(t *testing.T) {
	t.Parallel()
	var gaps ArchiveGaps
	base := time.Unix(100, 0)
	for _, n := range []int64{3, 2, 4, 3, 1_000_000_000} {
		gaps.Record(base.Add(time.Duration(n)))
	}
	if len(gaps.spans) != 2 {
		t.Fatalf("got %d spans", len(gaps.spans))
	}
	for _, tc := range []struct {
		name       string
		start, end time.Duration
		want       bool
	}{
		{"before", 0, 1, false}, {"lower", 1, 2, true}, {"inside", 3, 3, true}, {"upper", 4, 5, true}, {"between", 5, time.Second - 1, false}, {"next", time.Second, time.Second, true}, {"after", time.Second + 1, 2 * time.Second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := gaps.Overlaps(base.Add(tc.start), base.Add(tc.end)); got != tc.want {
				t.Fatalf("overlap=%t", got)
			}
		})
	}
}

// TestArchiveGapBound preserves the oldest and newest evidence through repeated compaction.
func TestArchiveGapBound(t *testing.T) {
	t.Parallel()
	var gaps ArchiveGaps
	const count = 4096
	at := func(i int) time.Time { return time.Unix(int64(2*i), 0) }
	for i := range count {
		gaps.Record(at(i))
		if len(gaps.spans) > 1024 {
			t.Fatal("unbounded loss history")
		}
	}
	for i := range count {
		if !gaps.Overlaps(at(i), at(i)) {
			t.Fatalf("forgot loss %d", i)
		}
	}
	if gaps.Overlaps(at(count-1).Add(-time.Second), at(count-1).Add(-time.Second)) || gaps.Overlaps(at(-1), at(-1)) {
		t.Fatal("compaction covered an unrelated edge")
	}
}

// TestArchiveGapPartialBatch keeps uncertain rows scoped to the session even after source replacement.
func TestArchiveGapPartialBatch(t *testing.T) {
	t.Parallel()
	var gaps ArchiveGaps
	p := gaps.Pipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 1, errors.New("partial write") }, DefaultQueue)
	for _, i := range []int{1, 10, 20} {
		p.accept(pipelineFrame(i))
	}
	p.persist([]store.Packet{queuedFrame(t, p), queuedFrame(t, p)})
	next := gaps.Pipeline(store.NewRing(1, 0), nil, DefaultQueue)
	reader := store.NewArchiveReader(t.TempDir())
	for _, tc := range []struct {
		name      string
		index     int
		uncertain bool
	}{
		{"first", 1, true}, {"middle", 6, false}, {"second", 10, true}, {"resident", 20, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			at := pipelineFrame(tc.index).Time
			_, err := next.Window(reader, at, at)
			if (err != nil) != tc.uncertain {
				t.Fatalf("window %v", err)
			}
		})
	}
}
