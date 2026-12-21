package store

import (
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"time"
)

func pkt(t time.Time, summary string) Packet {
	return Packet{
		Time:    t,
		Iface:   "eth0",
		SrcIP:   netip.MustParseAddr("10.0.0.1"),
		DstIP:   netip.MustParseAddr("10.0.0.2"),
		SrcPort: 1234,
		DstPort: 443,
		Proto:   ProtoTCP,
		Length:  60,
		Summary: summary,
	}
}

// --- positive ---

func TestRing_AddAndSnapshot_Order(t *testing.T) {
	t.Parallel()
	r := NewRing(10, 0)
	base := time.Now()
	for i := 0; i < 5; i++ {
		evicted := r.Add(pkt(base.Add(time.Duration(i)*time.Second), fmt.Sprintf("p%d", i)))
		if len(evicted) != 0 {
			t.Fatalf("unexpected eviction below capacity: %v", evicted)
		}
	}
	snap := r.Snapshot()
	if len(snap) != 5 {
		t.Fatalf("expected 5 packets, got %d", len(snap))
	}
	for i, p := range snap {
		want := fmt.Sprintf("p%d", i)
		if p.Summary != want {
			t.Fatalf("snapshot out of order: index %d got %q want %q", i, p.Summary, want)
		}
	}
}

func TestRing_OldestNewest(t *testing.T) {
	t.Parallel()
	r := NewRing(3, 0)
	base := time.Now()
	r.Add(pkt(base, "a"))
	r.Add(pkt(base.Add(time.Second), "b"))
	r.Add(pkt(base.Add(2*time.Second), "c"))

	oldest, ok := r.Oldest()
	if !ok || oldest.Summary != "a" {
		t.Fatalf("oldest = %+v, ok=%v, want a", oldest, ok)
	}
	newest, ok := r.Newest()
	if !ok || newest.Summary != "c" {
		t.Fatalf("newest = %+v, ok=%v, want c", newest, ok)
	}
}

// --- negative ---

func TestRing_EmptyRing(t *testing.T) {
	t.Parallel()
	r := NewRing(5, 0)
	if r.Len() != 0 {
		t.Fatalf("Len() = %d, want 0", r.Len())
	}
	if snap := r.Snapshot(); len(snap) != 0 {
		t.Fatalf("Snapshot() = %v, want empty", snap)
	}
	if _, ok := r.Oldest(); ok {
		t.Fatal("Oldest() on empty ring returned ok=true")
	}
	if _, ok := r.Newest(); ok {
		t.Fatal("Newest() on empty ring returned ok=true")
	}
}

func TestRing_NewRing_NonPositiveCapacityClampsToOne(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, -1, -100} {
		r := NewRing(n, 0)
		if r.Cap() != 1 {
			t.Fatalf("NewRing(%d,0).Cap() = %d, want 1", n, r.Cap())
		}
	}
}

func TestRing_Range_NoMatches(t *testing.T) {
	t.Parallel()
	r := NewRing(5, 0)
	base := time.Now()
	r.Add(pkt(base, "a"))
	r.Add(pkt(base.Add(time.Minute), "b"))

	// window entirely before anything inserted
	got := r.Range(base.Add(-time.Hour), base.Add(-time.Minute))
	if len(got) != 0 {
		t.Fatalf("Range outside window = %v, want empty", got)
	}

	// window entirely after everything inserted (exercises the upper-bound branch)
	got = r.Range(base.Add(time.Hour), base.Add(2*time.Hour))
	if len(got) != 0 {
		t.Fatalf("Range after window = %v, want empty", got)
	}
}

func TestRing_Range_InclusiveBounds(t *testing.T) {
	t.Parallel()
	r := NewRing(5, 0)
	base := time.Now()
	r.Add(pkt(base, "a"))
	r.Add(pkt(base.Add(time.Minute), "b"))
	r.Add(pkt(base.Add(2*time.Minute), "c"))

	got := r.Range(base, base.Add(time.Minute))
	if len(got) != 2 {
		t.Fatalf("Range(base, base+1m) = %d packets, want 2 (inclusive both ends)", len(got))
	}
}

// --- load ---

func TestRing_Load_SustainedInsertionStaysBounded(t *testing.T) {
	t.Parallel()
	const cap = 1000
	const total = 200_000
	r := NewRing(cap, 0)
	base := time.Now()

	evictedCount := 0
	for i := 0; i < total; i++ {
		evicted := r.Add(pkt(base.Add(time.Duration(i)*time.Millisecond), fmt.Sprintf("p%d", i)))
		evictedCount += len(evicted)
		if r.Len() > cap {
			t.Fatalf("ring exceeded capacity at i=%d: Len()=%d", i, r.Len())
		}
	}
	if r.Len() != cap {
		t.Fatalf("final Len() = %d, want %d", r.Len(), cap)
	}
	if evictedCount != total-cap {
		t.Fatalf("evictedCount = %d, want %d (conservation of packets)", evictedCount, total-cap)
	}
	newest, ok := r.Newest()
	if !ok || newest.Summary != fmt.Sprintf("p%d", total-1) {
		t.Fatalf("newest after sustained load = %+v, want p%d", newest, total-1)
	}
}

// --- stress ---

func TestRing_Stress_ExactCapacityNoEviction(t *testing.T) {
	t.Parallel()
	const cap = 50
	r := NewRing(cap, 0)
	base := time.Now()
	for i := 0; i < cap; i++ {
		if evicted := r.Add(pkt(base.Add(time.Duration(i)*time.Second), "x")); len(evicted) != 0 {
			t.Fatalf("eviction before ring full at i=%d: %v", i, evicted)
		}
	}
	if r.Len() != cap {
		t.Fatalf("Len() = %d, want %d", r.Len(), cap)
	}

	evicted := r.Add(pkt(base.Add(time.Duration(cap)*time.Second), "overflow"))
	if len(evicted) != 1 {
		t.Fatalf("expected exactly 1 eviction on first overflow, got %d", len(evicted))
	}
	if r.Len() != cap {
		t.Fatalf("Len() after overflow = %d, want %d (still bounded)", r.Len(), cap)
	}
}

func TestRing_Stress_MaxAgePrunesBacklogInOneAdd(t *testing.T) {
	t.Parallel()
	r := NewRing(1000, time.Second)
	base := time.Now()

	// Pack in 100 packets all within the same millisecond-ish window, well under capacity.
	for i := 0; i < 100; i++ {
		r.Add(pkt(base.Add(time.Duration(i)*time.Millisecond), "old"))
	}
	if r.Len() != 100 {
		t.Fatalf("Len() before prune = %d, want 100", r.Len())
	}

	// A single packet far enough in the future should prune the entire backlog
	// (all older than maxAge relative to it) in one Add call.
	evicted := r.Add(pkt(base.Add(time.Hour), "new"))
	if len(evicted) != 100 {
		t.Fatalf("expected 100 packets pruned by maxAge in one Add, got %d", len(evicted))
	}
	if r.Len() != 1 {
		t.Fatalf("Len() after prune = %d, want 1", r.Len())
	}
}

// --- chaos ---

func TestRing_Chaos_OutOfOrderTimestampsDoNotPanic(t *testing.T) {
	t.Parallel()
	r := NewRing(100, time.Minute)
	base := time.Now()

	offsets := []time.Duration{0, 5 * time.Second, -10 * time.Second, 3 * time.Hour, -time.Hour, 0, time.Millisecond}
	for i, off := range offsets {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("Add panicked on out-of-order timestamp at i=%d: %v", i, rec)
				}
			}()
			r.Add(pkt(base.Add(off), fmt.Sprintf("o%d", i)))
		}()
	}
	// No crash and ring stays internally consistent (Len never exceeds cap).
	if r.Len() > r.Cap() {
		t.Fatalf("Len() = %d exceeds Cap() = %d after out-of-order chaos", r.Len(), r.Cap())
	}
}

func TestRing_Chaos_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()
	const cap = 500
	const writers = 8
	const perWriter = 2000
	r := NewRing(cap, 0)
	base := time.Now()

	var readersWG, writersWG sync.WaitGroup
	stop := make(chan struct{})

	// Concurrent readers hammering Snapshot/Len/Oldest/Newest while writers
	// run. A tiny sleep between iterations (rather than a pure busy-spin)
	// keeps this representative of real usage (the UI polls on a tick, it
	// never spins) and avoids the readers monopolizing CPU on a
	// resource-constrained runner - a pure spin loop here was observed to
	// make this test time out under -race on GitHub Actions' shared CI
	// runners (plenty fast on a many-core dev machine, but Snapshot()
	// allocates a fresh slice every call, and four unthrottled readers doing
	// that back-to-back under race instrumentation starved the writers of
	// CPU/memory bandwidth badly enough to blow the deadline).
	for i := 0; i < 4; i++ {
		readersWG.Add(1)
		go func() {
			defer readersWG.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = r.Snapshot()
					_ = r.Len()
					_, _ = r.Oldest()
					_, _ = r.Newest()
					time.Sleep(50 * time.Microsecond)
				}
			}
		}()
	}

	for w := 0; w < writers; w++ {
		writersWG.Add(1)
		go func(w int) {
			defer writersWG.Done()
			for i := 0; i < perWriter; i++ {
				r.Add(pkt(base.Add(time.Duration(w*perWriter+i)*time.Microsecond), "c"))
			}
		}(w)
	}

	// Wait for writers only, then stop readers.
	writerDone := make(chan struct{})
	go func() {
		writersWG.Wait()
		close(writerDone)
	}()
	select {
	case <-writerDone:
	case <-time.After(60 * time.Second):
		t.Fatal("concurrent chaos test timed out - possible deadlock")
	}
	close(stop)
	readersWG.Wait()

	if r.Len() > cap {
		t.Fatalf("Len() = %d exceeds cap %d after concurrent chaos", r.Len(), cap)
	}
}

// TestRingAppendEvictions checks caller storage and order across capacity and age limits.
func TestRingAppendEvictions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		age  time.Duration
		want string
	}{
		{"capacity reuses slot", 0, "pa"},
		{"age overflow preserves prefix", time.Second, "pab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := time.Unix(0, 0)
			r := NewRing(2, tc.age)
			buf := [2]Packet{pkt(base, "p")}
			dst := buf[:1]
			for _, label := range []string{"a", "b"} {
				dst = r.AppendEvictions(pkt(base, label), dst)
				if len(dst) != 1 || &dst[0] != &buf[0] {
					t.Fatal("insertion without eviction changed destination")
				}
			}
			got := r.AppendEvictions(pkt(base.Add(2*time.Second), "c"), dst)
			if len(got) <= len(buf) && &got[0] != &buf[0] {
				t.Fatal("capacity eviction allocated new storage")
			}
			var labels string
			for _, frame := range got {
				labels += frame.Summary
			}
			if labels != tc.want {
				t.Fatalf("got %q want %q", labels, tc.want)
			}
		})
	}
}

// TestRingRangeStorage checks exact capacity and arrival order despite wraps and clock jumps.
func TestRingRangeStorage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		from, to int64
		want     string
	}{
		{"before", 0, 1, ""}, {"after", 6, 7, ""}, {"reversed", 5, 2, ""}, {"tied", 2, 2, "bd"}, {"ends", 2, 4, "abd"}, {"full", 2, 5, "abcd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := NewRing(4, 0)
			for i, second := range []int64{2, 2, 4, 2, 5, 2} {
				r.Add(pkt(time.Unix(second, 0), "xxabcd"[i:i+1]))
			}
			got := r.Range(time.Unix(tc.from, 0), time.Unix(tc.to, 0))
			if len(got) != len(tc.want) || cap(got) != len(tc.want) {
				t.Fatalf("len %d cap %d want %d", len(got), cap(got), len(tc.want))
			}
			for i, p := range got {
				if p.Summary != tc.want[i:i+1] {
					t.Fatalf("row %d got %q want %q", i, p.Summary, tc.want[i:i+1])
				}
				got[i].Summary = "changed"
			}
			for i, p := range r.Snapshot() {
				if p.Summary != "abcd"[i:i+1] {
					t.Fatal("result aliases ring storage")
				}
			}
		})
	}
}

// BenchmarkRingRange measures the live portion of a rewind request at UI capacity.
func BenchmarkRingRange(b *testing.B) {
	const capacity = 1000
	r := NewRing(capacity, 0)
	for i := range capacity {
		r.Add(Packet{Time: time.Unix(int64(i), 0)})
	}
	for _, tc := range []struct {
		name     string
		from, to int64
		count    int
	}{
		{"empty", -1, -1, 0}, {"single", 500, 500, 1}, {"full", 0, capacity - 1, capacity},
	} {
		b.Run(tc.name, func(b *testing.B) {
			from, to := time.Unix(tc.from, 0), time.Unix(tc.to, 0)
			b.ReportAllocs()
			for b.Loop() {
				if got := r.Range(from, to); len(got) != tc.count {
					b.Fatalf("got %d want %d", len(got), tc.count)
				}
			}
		})
	}
}

// TestRingRangeConcurrent races a wrap against each read and requires one contiguous generation.
func TestRingRangeConcurrent(t *testing.T) {
	t.Parallel()
	const size = 32
	const rounds = 1024
	r := NewRing(size, 0)
	base := time.Unix(1, 0)
	appendFrame := func(i int) { r.Add(Packet{Time: base, Length: i}) }
	for i := range size {
		appendFrame(i)
	}
	for i := range rounds {
		done := make(chan struct{})
		go func() { defer close(done); appendFrame(size + i) }()
		got := r.Range(base, base)
		<-done
		if len(got) != size || cap(got) != size {
			t.Fatalf("round %d: len %d cap %d", i, len(got), cap(got))
		}
		first := got[0].Length
		if first != i && first != i+1 {
			t.Fatalf("round %d starts at %d", i, first)
		}
		for j, frame := range got {
			if frame.Length != first+j {
				t.Fatalf("round %d offset %d: got %d want %d", i, j, frame.Length, first+j)
			}
		}
	}
}
