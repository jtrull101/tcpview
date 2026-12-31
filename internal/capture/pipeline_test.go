package capture

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// pipelineFrame supplies unique, ordered timestamps without depending on the wall clock.
func pipelineFrame(index int) store.Packet {
	return store.Packet{Time: time.Unix(int64(index), 0), Length: index, Iface: "eth0"}
}

// queuedFrame requires immediate availability after synchronous acceptance with no concurrent reader.
func queuedFrame(t *testing.T, p *Pipeline) store.Packet {
	t.Helper()
	var frame [1]store.Packet
	if p.take(frame[:]) != 1 {
		t.Fatalf("missing queued frame after synchronous acceptance: %+v", p.Progress())
	}
	return frame[0]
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
			if p.queueLimit != 50_000 {
				t.Fatalf("archive queue capacity %d", p.queueLimit)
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
			if stats.Received != testsupport.Count(total) || stats.Dropped != testsupport.Count(tc.overflow) || stats.Failed != testsupport.Count(failed) || stats.PeakPending != accepted || stats.Pending != 0 || errors.Is(stats.LastError, fault) != tc.fail {
				t.Fatalf("progress %+v", stats)
			}
			if tc.overflow > 0 {
				checkDropCauses(t, stats, tc.overflow, 0)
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
	p.persist([]store.Packet{queuedFrame(t, p)})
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
		frame := pipelineFrame(i)
		frame.Raw = []byte{byte(i)}
		p.accept(frame)
	}
	for _, size := range []int{3, 4} {
		if p.waiting < size {
			t.Fatalf("insufficient queued evictions: %d", p.waiting)
		}
		batch := make([]store.Packet, size)
		for i := range batch {
			batch[i] = queuedFrame(t, p)
		}
		p.persist(batch)
	}
	if stats := p.Progress(); stats.Failed != 5 || stats.PendingPayloadBytes != 0 || stats.Pending != 0 || !errors.Is(stats.LastError, fault) {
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
	if stats := p.Progress(); stats.Pending != 2 || stats.Dropped != 1 || stats.PendingPayloadBytes != budget {
		t.Fatalf("byte boundary: %+v", stats)
	}
	checkDropCauses(t, p.Progress(), 0, 1)
	p.persist([]store.Packet{queuedFrame(t, p), queuedFrame(t, p)})
	p.accept(store.Packet{})
	if stats := p.Progress(); stats.Pending != 1 || stats.Dropped != 1 || stats.PendingPayloadBytes != 1 {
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
						p.persist([]store.Packet{queuedFrame(t, p)})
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

// TestPendingStorageBound caps packet slots at the queue plus one writer batch.
func TestPendingStorageBound(t *testing.T) {
	t.Parallel()
	const limit = ArchiveQueueCapacity + 128
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	for i := range ArchiveQueueCapacity + 1 {
		p.accept(pipelineFrame(i))
	}
	if stats := p.Progress(); stats.Pending != ArchiveQueueCapacity || stats.Dropped != 0 {
		t.Fatal(stats)
	}
	if cap(p.pending) > limit {
		t.Fatalf("pending metadata allocated %d slots for a %d slot budget", cap(p.pending), limit)
	}
}

// BenchmarkPipelineBacklog measures metadata allocations when the writer trails by half a queue.
func BenchmarkPipelineBacklog(b *testing.B) {
	const batchSize = 128
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	for i := range ArchiveQueueCapacity/2 + 1 {
		p.accept(pipelineFrame(i))
	}
	if p.waiting != ArchiveQueueCapacity/2 {
		b.Fatal(p.Progress())
	}
	batch := make([]store.Packet, batchSize)
	frame := pipelineFrame(1)
	b.ReportAllocs()
	for b.Loop() {
		if p.take(batch) != len(batch) {
			b.Fatal(p.Progress())
		}
		for range batch {
			p.accept(frame)
		}
		p.persist(batch)
	}
	if stats := p.Progress(); stats.Pending != ArchiveQueueCapacity/2 || stats.Dropped != 0 {
		b.Fatal(stats)
	}
}

// TestPendingWrap verifies a full queue cannot overwrite an in-flight batch at either boundary.
func TestPendingWrap(t *testing.T) {
	t.Parallel()
	const batchSize = 128
	const slots = ArchiveQueueCapacity + batchSize
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	if len(p.pending) != slots {
		t.Fatalf("got %d slots want %d", len(p.pending), slots)
	}
	for i := range ArchiveQueueCapacity + 1 {
		p.accept(pipelineFrame(i))
	}
	batch := make([]store.Packet, batchSize)
	for round := range 3 {
		for i := range batch {
			batch[i] = queuedFrame(t, p)
		}
		for i := range batchSize {
			p.accept(pipelineFrame(ArchiveQueueCapacity + 1 + round*batchSize + i))
		}
		first := round * batchSize
		frames, err := p.Window(store.NewArchiveReader(t.TempDir()), pipelineFrame(first).Time, pipelineFrame(first+slots).Time)
		if err != nil || len(frames) != slots+1 {
			t.Fatalf("window %d: %v", len(frames), err)
		}
		for i, frame := range frames {
			if frame.Length != first+i {
				t.Fatalf("window %d got %d want %d", i, frame.Length, first+i)
			}
		}
		// A preview racing reclamation must see either side of the whole batch.
		drained := make(chan struct{})
		go func() {
			defer close(drained)
			p.persist(batch)
		}()
		preview := p.BufferedWindow(pipelineFrame(first).Time, pipelineFrame(first+slots).Time)
		<-drained
		if len(preview) != slots+1 && len(preview) != slots+1-batchSize {
			t.Fatalf("preview crossed a partial batch: %d rows", len(preview))
		}
		for i, frame := range preview {
			want := first + slots + 1 - len(preview) + i
			if frame.Length != want {
				t.Fatalf("preview %d got %d want %d", i, frame.Length, want)
			}
		}
	}
	input := make(chan store.Packet)
	close(input)
	p.Run(input)
	if stats := p.Progress(); stats.Pending != 0 || stats.Loss() != nil {
		t.Fatal(stats)
	}
	for _, frame := range p.pending {
		if !frame.Time.IsZero() {
			t.Fatal("retained a committed frame")
		}
	}
}

// checkDropCauses requires mutually exclusive rejection counts in the user-facing error.
func checkDropCauses(t *testing.T, stats Progress, queue, payload int) {
	t.Helper()
	want := fmt.Sprintf("archive queue dropped %d (queue full %d, payload limit %d)", queue+payload, queue, payload)
	if err := stats.Loss(); err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("want %q, got %v", want, err)
	}
}

// TestPipelineCombinedPressure counts each rejection once when both limits are reached.
func TestPipelineCombinedPressure(t *testing.T) {
	t.Parallel()
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	tiny := store.Packet{Time: pipelineFrame(7).Time, Raw: []byte{1}}
	full := store.Packet{Time: pipelineFrame(9).Time, Raw: []byte{2}}
	run := chaos.Builder{Name: "withhold archive writes until both limits apply", Faults: []chaos.Fault{{
		Inject: func() {
			p.accept(store.Packet{Raw: make([]byte, pendingPayloadLimit)})
			p.accept(tiny)
			p.accept(tiny)
			p.accept(store.Packet{})
			for range ArchiveQueueCapacity - 1 {
				p.accept(store.Packet{})
			}
			p.accept(full)
			p.accept(store.Packet{})
		},
		Remediate: func() {
			p.persist([]store.Packet{queuedFrame(t, p)})
		},
	}}, During: []func(*testing.T){func(t *testing.T) {
		checkDropCauses(t, p.Progress(), 2, 2)
	}}, After: []func(*testing.T){func(t *testing.T) {
		p.accept(tiny)
		checkDropCauses(t, p.Progress(), 2, 2)
		input := make(chan store.Packet)
		close(input)
		p.Run(input)
		stats := p.Progress()
		checkDropCauses(t, stats, 2, 2)
		reader := store.NewArchiveReader(t.TempDir())
		for _, at := range []time.Time{tiny.Time, full.Time} {
			if _, err := p.Window(reader, at, at); !errors.Is(err, ErrArchiveGap) {
				t.Fatalf("missing rejection at %v: %v", at, err)
			}
		}
		if stats.PeakPending != ArchiveQueueCapacity || stats.PeakPayloadBytes != pendingPayloadLimit {
			t.Fatalf("lost peaks after recovery: %+v", stats)
		}
		if stats.Pending != 0 || stats.PendingPayloadBytes != 0 {
			t.Fatalf("incomplete drain: %+v, %d bytes", stats, stats.PendingPayloadBytes)
		}
	}}}.Build()
	run(t)
}

// TestPendingPeaks checks independent maxima when one large buffer precedes several tiny frames.
func TestPendingPeaks(t *testing.T) {
	t.Parallel()
	const capacity = 4096
	for _, tc := range []struct {
		name          string
		archive       bool
		frames, bytes int
	}{
		{"live only", false, 0, 0}, {"backing capacity", true, 3, capacity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var write func([]store.Packet) (uint64, error)
			if tc.archive {
				write = func([]store.Packet) (uint64, error) { return 0, nil }
			}
			p := NewPipeline(store.NewRing(1, 0), write)
			p.accept(store.Packet{Raw: make([]byte, 1, capacity)})
			p.accept(store.Packet{Raw: []byte{1}})
			if tc.archive {
				p.persist([]store.Packet{queuedFrame(t, p)})
			}
			for range 3 {
				p.accept(store.Packet{Raw: []byte{2}})
			}
			if tc.archive {
				p.persist([]store.Packet{queuedFrame(t, p), queuedFrame(t, p), queuedFrame(t, p)})
			}
			p.accept(store.Packet{})
			stats := p.Progress()
			if stats.PeakPending != tc.frames || stats.PeakPayloadBytes != tc.bytes {
				t.Fatalf("unexpected peaks: %+v", stats)
			}
		})
	}
}

// BenchmarkPipelineWindow measures rewind with a saturated archive queue.
func BenchmarkPipelineWindow(b *testing.B) {
	for _, tc := range []struct {
		name        string
		first, last int
	}{
		{"full", 0, ArchiveQueueCapacity}, {"single", ArchiveQueueCapacity / 2, ArchiveQueueCapacity / 2},
	} {
		b.Run(tc.name, func(b *testing.B) {
			p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
			for i := range ArchiveQueueCapacity + 1 {
				p.accept(pipelineFrame(i))
			}
			reader := store.NewArchiveReader(b.TempDir())
			from, to := pipelineFrame(tc.first).Time, pipelineFrame(tc.last).Time
			for b.Loop() {
				frames, err := p.Window(reader, from, to)
				if err != nil || len(frames) != tc.last-tc.first+1 {
					b.Fatalf("window %d: %v", len(frames), err)
				}
			}
		})
	}
}

// TestPipelineWindowConcurrent checks for a contiguous snapshot while the queue fills.
func TestPipelineWindowConcurrent(t *testing.T) {
	t.Parallel()
	const half = ArchiveQueueCapacity / 2
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	reader := store.NewArchiveReader(t.TempDir())
	for i := range half {
		p.accept(pipelineFrame(i))
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := half; i <= ArchiveQueueCapacity; i++ {
			p.accept(pipelineFrame(i))
		}
	}()
	snapshot, err := p.Window(reader, pipelineFrame(0).Time, pipelineFrame(ArchiveQueueCapacity).Time)
	<-done
	if err != nil || len(snapshot) < half || len(snapshot) > ArchiveQueueCapacity+1 {
		t.Fatalf("window length %d: %v", len(snapshot), err)
	}
	input := make(chan store.Packet)
	close(input)
	p.Run(input)
	if stats := p.Progress(); stats.Pending != 0 || stats.Loss() != nil || stats.Received != ArchiveQueueCapacity+1 {
		t.Fatal(stats)
	}
	for i, frame := range snapshot {
		if frame.Length != i || frame.Time != pipelineFrame(i).Time {
			t.Fatalf("snapshot changed after drain at %d", i)
		}
	}
}

// TestPipelineWindowReadFailure preserves the in-memory result and error across archive outages.
func TestPipelineWindowReadFailure(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "archive")
	reader := store.NewArchiveReader(dir)
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	for _, index := range []int{3, 7, 2, 1, 4} {
		p.accept(pipelineFrame(index))
	}
	check := func(failed bool) func(*testing.T) {
		return func(t *testing.T) {
			frames, err := p.Window(reader, pipelineFrame(2).Time, pipelineFrame(4).Time)
			var got []int
			for _, frame := range frames {
				got = append(got, frame.Length)
			}
			if (err != nil) != failed || !slices.Equal(got, []int{3, 2, 4}) {
				t.Fatalf("frames %v: %v", got, err)
			}
		}
	}
	scenario := chaos.Builder{Name: "archive directory replaced by a file", Faults: []chaos.Fault{{
		Inject: func() {
			if err := os.WriteFile(dir, nil, 0600); err != nil {
				t.Fatal(err)
			}
		},
		Remediate: func() {
			if err := os.Rename(dir, dir+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
		},
	}}, During: []func(*testing.T){check(true)}, After: []func(*testing.T){check(false)}}
	scenario.Build()(t)
}

// TestPendingAllocation checks idle storage, incremental growth and reuse across queue wraps.
func TestPendingAllocation(t *testing.T) {
	t.Parallel()
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	if p.pending[0] != nil || p.allocated != 0 {
		t.Fatal("idle pipeline reserved packet records")
	}
	p.accept(pipelineFrame(0))
	for i := range ArchiveQueueCapacity + 1 {
		p.accept(pipelineFrame(i + 1))
		frame := queuedFrame(t, p)
		if frame.Length != i {
			t.Fatalf("got %d want %d", frame.Length, i)
		}
		p.persist([]store.Packet{frame})
	}

	if p.allocated != ArchiveBatchSize {
		t.Fatalf("repeated single writes allocated %d records", p.allocated)
	}
	for i := range ArchiveBatchSize + 1 {
		p.accept(pipelineFrame(i))
	}
	if p.allocated != 2*ArchiveBatchSize {
		t.Fatalf("growing backlog allocated %d records", p.allocated)
	}
	seen := make(map[*store.Packet]bool)
	for i := range p.allocated {
		slot := p.pendingAt(i)
		if slot == nil || seen[slot] {
			t.Fatalf("missing or duplicate slot %d", i)
		}
		seen[slot] = true
	}
	for _, slot := range p.pending {
		if slot != nil && !seen[slot] {
			t.Fatal("record outside allocated prefix")
		}
	}
}

// BenchmarkPipelineStorage measures queue metadata from idle through saturation without payloads.
func BenchmarkPipelineStorage(b *testing.B) {
	for _, pending := range []int{0, ArchiveBatchSize, ArchiveQueueCapacity / 2, ArchiveQueueCapacity} {
		b.Run(fmt.Sprintf("pending=%d", pending), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
				for i := range pending + 1 {
					p.accept(pipelineFrame(i))
				}
				if p.Progress().Pending != pending {
					b.Fatal(p.Progress())
				}
			}
		})
	}
}

// TestPipelineQueueProfiles fills the byte budget with shared buffers and checks recovery on drain.
func TestPipelineQueueProfiles(t *testing.T) {
	t.Parallel()
	const mib = 1 << 20
	for _, tc := range []struct {
		name             string
		profile          QueueProfile
		slots, megabytes int
	}{
		{"default", DefaultQueue, 50000, 64},
		{"large", LargeQueue, 1000000, 1024},
		{"buffered", BufferedQueue, 125000, 128},
		{"unknown stays bounded", QueueProfile(255), 50000, 64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var gaps ArchiveGaps
			disabled := gaps.Pipeline(store.NewRing(1, 0), nil, tc.profile)
			if disabled.queueLimit != 0 || len(disabled.pending) != 0 {
				t.Fatal("storage reserved without a writer")
			}
			written := 0
			p := gaps.Pipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) { written += len(batch); return 0, nil }, tc.profile)
			if p.queueLimit != tc.slots || len(p.pending) != tc.slots+ArchiveBatchSize {
				t.Fatalf("queue %d pending %d", p.queueLimit, len(p.pending))
			}
			// The pipeline charges backing capacity even for a short slice.
			frame := store.Packet{Raw: make([]byte, 1, mib)}
			for range tc.megabytes + 2 {
				p.accept(frame)
			}
			checkDropCauses(t, p.Progress(), 0, 1)
			if stats := p.Progress(); stats.PendingPayloadBytes != tc.megabytes*mib || stats.PeakPayloadBytes != tc.megabytes*mib {
				t.Fatal(p.Progress())
			}
			p.persist([]store.Packet{queuedFrame(t, p)})
			p.accept(frame)
			input := make(chan store.Packet)
			close(input)
			p.Run(input)
			checkDropCauses(t, p.Progress(), 0, 1)
			if stats := p.Progress(); written != tc.megabytes+1 || stats.PendingPayloadBytes != 0 || stats.Pending != 0 {
				t.Fatalf("written %d pending bytes %d stats %+v", written, stats.PendingPayloadBytes, stats)
			}
		})
	}
}

// BenchmarkPipelineLargeLookup isolates exact timestamp queries from disk and terminal delays.
func BenchmarkPipelineLargeLookup(b *testing.B) {
	p := new(ArchiveGaps).Pipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil }, LargeQueue)
	n := p.queueLimit
	for i := range n + 1 {
		p.accept(pipelineFrame(i))
	}
	// The moving stride is coprime to the million-slot queue so every slot is visited.
	for _, tc := range []struct {
		name   string
		stride int
	}{{"fixed", 0}, {"moving", 75001}} {
		b.Run(tc.name, func(b *testing.B) {
			index := n / 2
			b.ReportAllocs()
			for b.Loop() {
				at := pipelineFrame(index).Time
				got := p.BufferedWindow(at, at)
				if len(got) != 1 || got[0].Length != index {
					b.Fatalf("missing target %d", index)
				}
				index = (index + tc.stride) % n
			}
		})
	}
}

// TestPendingBounds checks candidate offsets, including ties and empty windows.
func TestPendingBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                 string
		ordered              bool
		from, to, start, end int
	}{
		{"empty before", true, 0, 0, 0, 0}, {"empty after", true, 6, 7, 5, 5}, {"ties", true, 2, 2, 1, 3}, {"both ends", true, 2, 4, 1, 4}, {"reversed", true, 4, 2, 3, 3}, {"unordered", false, 2, 2, 0, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
			order := []int{1, 2, 2, 4, 5, 6}
			if !tc.ordered {
				order[0] = 3
			}
			for _, n := range order {
				p.accept(pipelineFrame(n))
			}
			start, end := p.pendingBounds(pipelineFrame(tc.from).Time, pipelineFrame(tc.to).Time)
			if start != tc.start || end != tc.end {
				t.Fatalf("got [%d,%d) want [%d,%d)", start, end, tc.start, tc.end)
			}
		})
	}
}

// TestPendingClockRecovery keeps a conservative scan until the final suspect slot drains.
func TestPendingClockRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		at   time.Time
	}{
		{"late backward jump", pipelineFrame(2).Time},
		{"monotonic timestamp", time.Now()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
			for _, i := range []int{1, 3, 5} {
				p.accept(pipelineFrame(i))
			}
			p.accept(store.Packet{Time: tc.at, Length: 4})
			for i := range 4 {
				p.accept(store.Packet{Time: tc.at.Round(0).Add(time.Duration(i+1) * time.Second)})
			}
			if p.scanPrefix != 4 {
				t.Fatalf("scan prefix %d", p.scanPrefix)
			}
			got := p.BufferedWindow(tc.at, tc.at)
			if len(got) != 1 || got[0].Length != 4 {
				t.Fatalf("missing late arrival: %v", got)
			}
			p.persist([]store.Packet{queuedFrame(t, p), queuedFrame(t, p), queuedFrame(t, p)})
			if p.scanPrefix != 1 {
				t.Fatalf("partial drain prefix %d", p.scanPrefix)
			}
			p.persist([]store.Packet{queuedFrame(t, p)})
			start, end := p.pendingBounds(tc.at, tc.at)
			if p.scanPrefix != 0 || start != 0 || end != 0 {
				t.Fatalf("drained prefix %d bounds [%d,%d)", p.scanPrefix, start, end)
			}
		})
	}
}

// TestPipelinePreviewOrder covers clock transitions, mixed live rows and scratch size boundaries.
func TestPipelinePreviewOrder(t *testing.T) {
	t.Parallel()
	now := time.Now()
	wall := now.Round(0)
	for _, tc := range []struct {
		name        string
		start, next time.Time
		prefix      int
	}{
		{"wall to monotonic", wall, now, 2},
		{"monotonic to wall", now, wall, 1},
		{"same monotonic", now, now, 0},
		{"increasing monotonic", now, now.Add(time.Second), 0},
		{"decreasing monotonic", now, now.Add(-time.Second), 2},
		{"decreasing wall", wall, wall.Add(-time.Second), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
			p.accept(store.Packet{Time: tc.start, Length: 1})
			p.accept(store.Packet{Time: tc.next, Length: 2})
			p.accept(store.Packet{Time: wall.Add(-2 * time.Second), Length: 3})
			if p.scanPrefix != tc.prefix {
				t.Fatalf("scan prefix %d want %d", p.scanPrefix, tc.prefix)
			}
			from, to := wall.Add(-time.Minute), wall.Add(time.Minute)
			frames := p.Preview(make([]store.Packet, 0, 2), from, to)
			if len(frames) != 3 || frames[0].Length != 3 || frames[1].Time.After(frames[2].Time) {
				t.Fatalf("out of order %v", frames)
			}
			spare := make([]store.Packet, 3)
			frames = p.Preview(spare[:0], from, to)
			if &frames[0] != &spare[0] {
				t.Fatal("did not reuse exact capacity")
			}
			_, ordered := p.bufferedWindow(nil, wall.Add(-time.Second), to)
			if ordered != (tc.prefix == 0) {
				t.Fatal("wrong queue order hint")
			}
		})
	}
}

// TestPendingClockSkew injects wall-clock corrections independently of elapsed time.
func TestPendingClockSkew(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		name          string
		elapsed, wall time.Duration
		want          int
	}{
		{"wall reversal", time.Second, -time.Second, 2},
		{"elapsed reversal", -time.Second, time.Second, 2},
		{"forward", time.Second, time.Second, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := Pipeline{progress: Progress{Pending: 1}}
			next := queueTime{stamp: now.Add(tc.elapsed), wall: now.Round(0).Add(tc.wall), monotonic: true}
			p.trackOrder(packetClock(now), next)
			if p.scanPrefix != tc.want {
				t.Fatalf("scan prefix %d want %d", p.scanPrefix, tc.want)
			}
		})
	}
}

// TestPendingZeroTime checks that a scan cannot return the unused slot after a clock jump.
func TestPendingZeroTime(t *testing.T) {
	t.Parallel()
	p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
	p.accept(pipelineFrame(3))
	p.accept(store.Packet{Length: 1})
	p.accept(pipelineFrame(4))
	got := p.Preview(nil, time.Time{}, time.Time{})
	if len(got) != 1 || got[0].Length != 1 {
		t.Fatalf("unexpected zero timestamp rows: %v", got)
	}
}

// TestPendingSlot checks every address including the insertion point of a full queue.
func TestPendingSlot(t *testing.T) {
	t.Parallel()
	for _, size := range []int{1, ArchiveBatchSize - 1, ArchiveBatchSize, ArchiveBatchSize + 1} {
		t.Run(fmt.Sprintf("slots=%d", size), func(t *testing.T) {
			t.Parallel()
			p := Pipeline{pending: make([]*store.Packet, size)}
			for i := range p.pending {
				p.pending[i] = new(store.Packet)
			}
			for head := range size {
				p.head = head
				for offset := range size + 1 {
					if p.pendingAt(offset) != p.pending[(head+offset)%size] {
						t.Fatalf("head %d offset %d", head, offset)
					}
				}
			}
		})
	}
}

// BenchmarkPipelineRelease isolates reclamation of a completed batch from disk waits.
func BenchmarkPipelineRelease(b *testing.B) {
	const slots = ArchiveQueueCapacity + ArchiveBatchSize
	for _, size := range []int{ArchiveBatchSize, ArchiveQueueCapacity / 2, slots} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
			for p.allocated < size {
				p.reserveBatch()
			}
			batch := make([]store.Packet, ArchiveBatchSize)
			for b.Loop() {
				p.progress.Pending = size
				p.persist(batch)
			}
		})
	}
}

// TestArchiveDropRuns separates bursts across successful admissions, even when disk writes fail.
func TestArchiveDropRuns(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		runs []int
		want int
		fail bool
	}{
		{"no loss", []int{0}, 0, false},
		{"early peak", []int{3, 1}, 3, false},
		{"late peak", []int{1, 4}, 4, false},
		{"failed write", []int{2, 2}, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
				if tc.fail {
					return uint64(len(batch)), errors.New("write failed")
				}
				return 0, nil
			})
			p.payloadLimit = 1
			total := 0
			for _, run := range tc.runs {
				for range run {
					p.accept(store.Packet{Raw: []byte{1, 2}})
				}
				p.accept(store.Packet{})
				total += run
			}
			p.accept(store.Packet{})
			for range p.waiting {
				p.persist([]store.Packet{queuedFrame(t, p)})
			}
			stats := p.Progress()
			want := fmt.Sprintf("longest drop run %d frames", tc.want)
			if stats.Dropped != uint64(total) || !strings.Contains(stats.LossCounts(), want) || (stats.Failed > 0) != tc.fail {
				t.Fatalf("drop run: %s, want %s", stats.LossCounts(), want)
			}
		})
	}
}

// TestPipelineBatchWake checks that one notification drains every queued batch in order.
func TestPipelineBatchWake(t *testing.T) {
	t.Parallel()
	for _, count := range []int{0, 1, ArchiveBatchSize, ArchiveBatchSize + 1, 3*ArchiveBatchSize + 1} {
		t.Run(fmt.Sprintf("evictions=%d", count), func(t *testing.T) {
			t.Parallel()
			written := 0
			p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
				if len(batch) != min(ArchiveBatchSize, count-written) {
					t.Errorf("batch of %d at %d", len(batch), written)
				}
				for _, frame := range batch {
					if frame.Length != written {
						t.Errorf("got frame %d, want %d", frame.Length, written)
					}
					written++
				}
				return 0, nil
			})
			for i := range count + 1 {
				p.accept(pipelineFrame(i))
			}
			if got := len(p.ready); got != min(count, 1) {
				t.Fatalf("%d notifications for %d queued frames", got, count)
			}
			input := make(chan store.Packet)
			close(input)
			p.Run(input)
			if stats := p.Progress(); written != count || stats.Pending != 0 || stats.Loss() != nil {
				t.Fatalf("wrote %d of %d, progress %+v", written, count, stats)
			}
		})
	}
}

// TestPipelineWakeRefill refills an active writer twice, then wakes it after it has gone idle.
func TestPipelineWakeRefill(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const blockedWrites = 3
		release := make(chan struct{})
		var written []int
		p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
			if len(written) < blockedWrites {
				<-release
			}
			for _, frame := range batch {
				written = append(written, frame.Length)
			}
			return 0, nil
		})
		input := make(chan store.Packet)
		done := make(chan struct{})
		go func() { defer close(done); p.Run(input) }()
		input <- pipelineFrame(0)
		input <- pipelineFrame(1)
		synctest.Wait()
		for i := range blockedWrites {
			input <- pipelineFrame(i + 2)
			synctest.Wait()
			if stats := p.Progress(); stats.Pending != 2 || len(p.ready) != 1 {
				t.Fatalf("refill %d: %+v, wakes %d", i, stats, len(p.ready))
			}
			release <- struct{}{}
			synctest.Wait()
		}
		if stats := p.Progress(); stats.Pending != 0 || len(p.ready) != 0 {
			t.Fatalf("idle: %+v, wakes %d", stats, len(p.ready))
		}
		input <- pipelineFrame(blockedWrites + 2)
		synctest.Wait()
		if !slices.Equal(written, []int{0, 1, 2, 3, 4}) {
			t.Fatalf("delivered before shutdown: %v", written)
		}
		close(input)
		<-done
	})
}
