package capture

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// pipelineFrame supplies unique, ordered timestamps without depending on the wall clock.
func pipelineFrame(index int) store.Packet {
	return store.Packet{Time: time.Unix(int64(index), 0), Length: index, Iface: "eth0"}
}

// TestPipelineBackpressure holds the first write until every overflow frame has reached the ring.
func TestPipelineBackpressure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		overflow int
		fail     bool
	}{
		{"full queue", 0, false}, {"overflow", 17, false}, {"failed first write", 0, true}, {"failure and overflow", 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			entered, release := make(chan struct{}), make(chan struct{})
			fault := errors.New("disk full")
			var written []int
			ring := store.NewRing(1, 0)
			p := NewPipeline(ring, func(batch []store.Packet) (uint64, error) {
				for _, frame := range batch {
					if frame.Length == 0 {
						close(entered)
						<-release
						if tc.fail {
							return 1, fault
						}
					}
					written = append(written, frame.Length)
				}
				return 0, nil
			})
			if cap(p.queue) != 50_000 {
				t.Fatalf("archive queue capacity %d", cap(p.queue))
			}
			frames := make(chan store.Packet)
			done := make(chan struct{})
			go func() { defer close(done); p.Run(frames) }()
			frames <- pipelineFrame(0)
			frames <- pipelineFrame(1)
			const startBudget = 2 * time.Second
			select {
			case <-entered:
			case <-time.After(startBudget):
				close(frames)
				close(release)
				<-done
				t.Fatal("first eviction never reached archive writer")
			}
			const accepted = ArchiveQueueCapacity + 1
			total := accepted + tc.overflow + 1
			for i := 2; i < total; i++ {
				frames <- pipelineFrame(i)
			}
			close(frames)
			<-p.inputDone
			close(release)
			<-done
			stats := p.Progress()
			failed := 0
			if tc.fail {
				failed = 1
			}
			if stats.Received != uint64(total) || stats.Dropped != uint64(tc.overflow) || stats.Failed != uint64(failed) || stats.Pending != 0 || errors.Is(stats.LastError, fault) != tc.fail {
				t.Fatalf("progress %+v", stats)
			}
			if (stats.Loss() != nil) != (tc.fail || tc.overflow > 0) {
				t.Fatalf("loss %v", stats.Loss())
			}
			if len(written) != accepted-failed || ring.Snapshot()[0].Length != total-1 {
				t.Fatalf("written %d ring %v", len(written), ring.Snapshot())
			}
			for i, n := range written {
				if n != i+failed {
					t.Fatalf("frame %d out of order: %d", i, n)
				}
			}
		})
	}
}

// TestPipelineWindow checks inclusion at both edges across pending, stored and resident frames.
func TestPipelineWindow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := store.NewArchive(store.ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	p := NewPipeline(store.NewRing(1, 0), a.WriteBatch)
	for i := range 6 {
		p.accept(pipelineFrame(i))
	}
	if p.Progress().Pending != 5 {
		t.Fatal("pending count")
	}
	p.persist([]store.Packet{<-p.queue})
	for _, tc := range []struct {
		lo, hi int
		want   []int
	}{
		{0, 5, []int{0, 1, 2, 3, 4, 5}}, {2, 3, []int{2, 3}}, {3, 3, []int{3}}, {7, 8, nil},
	} {
		t.Run(fmt.Sprintf("%d through %d", tc.lo, tc.hi), func(t *testing.T) {
			t.Parallel()
			frames, err := p.Window(store.NewArchiveReader(dir), pipelineFrame(tc.lo).Time, pipelineFrame(tc.hi).Time)
			var got []int
			for _, frame := range frames {
				got = append(got, frame.Length)
			}
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("frames %v: %v", got, err)
			}
		})
	}
}

// TestPipelineLoad enforces local synthetic acceptance budgets without involving disk or a terminal.
func TestPipelineLoad(t *testing.T) {
	t.Parallel()
	const count = 100000
	const budget = 5 * time.Second
	const latencyBudget = time.Millisecond
	p := NewPipeline(store.NewRing(1000, 0), nil)
	times := make([]time.Duration, count)
	start := time.Now()
	for i := range count {
		frame := pipelineFrame(i)
		before := time.Now()
		p.accept(frame)
		times[i] = time.Since(before)
	}
	elapsed := time.Since(start)
	slices.Sort(times)
	p95 := times[count*95/100]
	t.Logf("%.0f frames/s, p95 %v", count/elapsed.Seconds(), p95)
	if elapsed > budget || p95 > latencyBudget || p.Progress().Received != count || p.Progress().Loss() != nil || p.ring.Len() != 1000 {
		t.Fatalf("elapsed %v p95 %v stats %+v", elapsed, p95, p.Progress())
	}
}

// BenchmarkPipelineAccept measures the live ring hot path with archival disabled.
func BenchmarkPipelineAccept(b *testing.B) {
	p := NewPipeline(store.NewRing(1000, 0), nil)
	frame := pipelineFrame(1)
	b.ReportAllocs()
	for b.Loop() {
		p.accept(frame)
	}
}

// BenchmarkPipelineArchive measures completed 1 KiB frame writes, including queue drain and retention.
func BenchmarkPipelineArchive(b *testing.B) {
	const payloadSize = 1024
	a, err := store.NewArchive(store.ArchiveOptions{Dir: b.TempDir(), Session: store.NewArchiveSession()})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := a.Close(); err != nil {
			b.Error(err)
		}
	})
	frame := pipelineFrame(1)
	frame.Raw = make([]byte, payloadSize)
	frame.Length = payloadSize
	ring := store.NewRing(1, 0)
	ring.Add(frame)
	b.ReportAllocs()
	b.SetBytes(ArchiveQueueCapacity * payloadSize)
	for b.Loop() {
		frames := make(chan store.Packet, ArchiveQueueCapacity)
		for range ArchiveQueueCapacity {
			frame.Time = frame.Time.Add(time.Microsecond)
			frames <- frame
		}
		close(frames)
		pipeline := NewPipeline(ring, a.WriteBatch)
		pipeline.Run(frames)
		stats := pipeline.Progress()
		if stats.Received != ArchiveQueueCapacity || stats.Loss() != nil || stats.Pending != 0 {
			b.Fatalf("unexpected loss %+v", stats)
		}
	}
	b.ReportMetric(float64(b.N)*ArchiveQueueCapacity/b.Elapsed().Seconds(), "frames/s")
}

// TestCumulativeBatchFailures counts all lost records across multiple partial commits.
func TestCumulativeBatchFailures(t *testing.T) {
	t.Parallel()
	fault := errors.New("write failed")
	p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) { return uint64(len(batch)) - 1, fault })
	for i := range 8 {
		p.accept(pipelineFrame(i))
	}
	for _, size := range []int{3, 4} {
		if len(p.queue) < size {
			t.Fatalf("insufficient queued evictions: %d", len(p.queue))
		}
		batch := make([]store.Packet, size)
		for i := range batch {
			batch[i] = <-p.queue
		}
		p.persist(batch)
	}
	if stats := p.Progress(); stats.Failed != 5 || stats.Pending != 0 || !errors.Is(stats.LastError, fault) {
		t.Fatalf("partial commits: %+v", stats)
	}
}

// TestPendingPayloadBudget verifies the inclusive byte limit and recovery after a drain.
func TestPendingPayloadBudget(t *testing.T) {
	t.Parallel()
	const budget = 64 << 20
	p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) { return 0, nil })
	for _, size := range []int{budget - 1, 1, 1, 1} {
		p.accept(store.Packet{Raw: make([]byte, size)})
	}
	if stats := p.Progress(); stats.Pending != 2 || stats.Dropped != 1 || p.pendingBytes != budget {
		t.Fatalf("byte boundary: %+v", stats)
	}
	p.persist([]store.Packet{<-p.queue, <-p.queue})
	p.accept(store.Packet{})
	if stats := p.Progress(); stats.Pending != 1 || stats.Dropped != 1 || p.pendingBytes != 1 {
		t.Fatalf("after drain: %+v", stats)
	}
}

// TestPipelineWindowTies preserves source order across archive, queue and ring for equal timestamps.
func TestPipelineWindowTies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                    string
		committed, queued, live int
	}{
		{"all tiers", 2, 3, 2}, {"empty archive", 0, 4, 1}, {"drained", 3, 0, 1}, {"backlog", 1, ArchiveQueueCapacity - 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			archive, err := store.NewArchive(store.ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := archive.Close(); err != nil {
					t.Error(err)
				}
			})
			at := time.Unix(1700000000, 0)
			p := NewPipeline(store.NewRing(tc.live, 0), archive.WriteBatch)
			count := tc.committed + tc.queued + tc.live
			reader := store.NewArchiveReader(dir)
			check := func(pending int) func(*testing.T) {
				return func(t *testing.T) {
					t.Helper()
					if stats := p.Progress(); stats.Pending != pending || stats.Loss() != nil {
						t.Fatalf("progress %+v", stats)
					}
					frames, err := p.Window(reader, at, at)
					if err != nil || len(frames) != count {
						t.Fatalf("window %d want %d: %v", len(frames), count, err)
					}
					for i, frame := range frames {
						if frame.Length != i {
							t.Fatalf("pending %d position %d got frame %d", pending, i, frame.Length)
						}
					}
				}
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() {
					for i := range count {
						frame := pipelineFrame(i)
						frame.Time = at
						p.accept(frame)
					}
					for range tc.committed {
						p.persist([]store.Packet{<-p.queue})
					}
				},
				Remediate: func() {
					input := make(chan store.Packet)
					close(input)
					p.Run(input)
				},
			}},
				During: []func(*testing.T){check(tc.queued)},
				After:  []func(*testing.T){check(0)},
			}.Build()
			run(t)
		})
	}
}
