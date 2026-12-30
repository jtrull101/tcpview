package store

import (
	"fmt"
	"net/netip"
	"reflect"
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

// TestRingFirstWrite checks that idle rings retain no packet storage and reserve it only once.
func TestRingFirstWrite(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		request, capacity int
	}{
		{"minimum", 0, 1}, {"small", 4, 4}, {"live", 1000, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := NewRing(tc.request, 0)
			at := time.Unix(1, 0)
			_, oldest := r.Oldest()
			_, newest := r.Newest()
			if r.Cap() != tc.capacity || r.Len() != 0 || oldest || newest ||
				len(r.Range(at, at)) != 0 || len(r.Snapshot()) != 0 {
				t.Fatal("idle ring did not report an empty view at the requested capacity")
			}
			if cap(r.buf) != 0 {
				t.Fatalf("idle ring reserved %d slots", cap(r.buf))
			}
			if evicted := r.Add(pkt(at, "first")); len(evicted) != 0 || len(r.buf) != tc.capacity {
				t.Fatalf("first insertion evicted %d and reserved %d slots", len(evicted), len(r.buf))
			}
			first := &r.buf[0]
			for i := range tc.capacity {
				evicted := r.Add(pkt(at, "next"))
				if i == tc.capacity-1 {
					if len(evicted) != 1 || evicted[0].Summary != "first" {
						t.Fatal("wrap lost the first packet")
					}
				} else if len(evicted) != 0 {
					t.Fatal("early eviction")
				}
			}
			if first != &r.buf[0] || r.Len() != tc.capacity {
				t.Fatal("wrap replaced the backing array or lost packets")
			}
		})
	}
}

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

// TestRingSnapshotInto preserves earlier pages on size changes and copies both wrapped spans.
func TestRingSnapshotInto(t *testing.T) {
	t.Parallel()
	const capacity = 3
	for _, tc := range []struct {
		name  string
		size  int
		reuse bool
	}{
		{"short", capacity - 1, false}, {"exact", capacity, true}, {"long", capacity + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := NewRing(capacity, 0)
			for i := range capacity + 1 {
				r.Add(Packet{Length: i})
			}
			previous := make([]Packet, tc.size)
			got := r.SnapshotInto(previous)
			if len(got) != capacity || (&got[0] == &previous[0]) != tc.reuse {
				t.Fatalf("size %d, wanted reuse %t", len(got), tc.reuse)
			}
			for i, p := range got {
				if p.Length != i+1 {
					t.Fatalf("position %d got %d", i, p.Length)
				}
			}
			if !tc.reuse && previous[0].Length != 0 {
				t.Fatal("overwrote previous page")
			}
			frozen := r.Snapshot()
			r.Add(Packet{Length: capacity + 1})
			r.SnapshotInto(got)
			if frozen[0].Length != 1 || got[0].Length != 2 {
				t.Fatal("snapshots share mutable rows")
			}
		})
	}
}

// TestRingSnapshotStorage checks wraparound, independent ownership and age eviction.
func TestRingSnapshotStorage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		adds int
		age  time.Duration
		want string
	}{
		{"empty", 0, 0, ""},
		{"partial", 2, 0, "ab"},
		{"full", 4, 0, "abcd"},
		{"wrap at first", 5, 0, "bcde"},
		{"wrap at last", 7, 0, "defg"},
		{"partial after expiry", 6, time.Second, "ef"},
		{"wrapped after expiry", 5, time.Second, "de"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const capacity = 4
			r := NewRing(capacity, tc.age)
			for i := range tc.adds {
				r.Add(pkt(time.Unix(int64(i), 0), "abcdefg"[i:i+1]))
			}
			snapshot := r.Snapshot()
			if len(snapshot) != len(tc.want) || cap(snapshot) != len(tc.want) {
				t.Fatalf("retained %d/%d slots, want %d", len(snapshot), cap(snapshot), len(tc.want))
			}
			for i, frame := range snapshot {
				if frame.Summary != tc.want[i:i+1] {
					t.Fatalf("position %d was %q, want %q", i, frame.Summary, tc.want[i:i+1])
				}
				snapshot[i].Summary = "changed"
			}
			for i, frame := range r.Snapshot() {
				if frame.Summary != tc.want[i:i+1] {
					t.Fatalf("snapshot replaced ring position %d", i)
				}
			}
		})
	}
}

// BenchmarkRingSnapshot reads a wrapped queue at the concurrent workload's capacity.
func BenchmarkRingSnapshot(b *testing.B) {
	const capacity = 500
	r := NewRing(capacity, 0)
	for i := range capacity + capacity/2 {
		r.Add(Packet{Length: i})
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := r.Snapshot(); len(got) != capacity || got[0].Length != capacity/2 {
			b.Fatal("missing ring prefix")
		}
	}
}

// TestRing_Chaos_ConcurrentReadersAndWriters exercises all ring accessors during wraps.
func TestRing_Chaos_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()
	const capacity, writers, perWriter, readers = 500, 8, 2000, 4
	r := NewRing(capacity, 0)
	base := time.Unix(1, 0)
	var readersWG, writersWG sync.WaitGroup
	var changes [readers]chan struct{}
	// Every write schedules a read. Bound the backlog so activity overlaps
	// even when the writer goroutines get a head start on a busy host.
	for i := range changes {
		changes[i] = make(chan struct{}, 1)
		readersWG.Go(func() {
			observed := 0
			var snapshot []Packet
			for range changes[i] {
				snapshot = r.SnapshotInto(snapshot)
				size := r.Len()
				_, oldest := r.Oldest()
				_, newest := r.Newest()
				if len(snapshot) == 0 || len(snapshot) > capacity || size < len(snapshot) || size > capacity || !oldest || !newest {
					t.Errorf("reader %d saw %d packets, size %d, endpoints %t/%t", i, len(snapshot), size, oldest, newest)
				}
				observed++
			}
			if want := writers * perWriter / readers; observed != want {
				t.Errorf("reader %d observed %d writes, want %d", i, observed, want)
			}
		})
	}
	for w := range writers {
		writersWG.Go(func() {
			for i := range perWriter {
				r.Add(pkt(base.Add(time.Duration(w*perWriter+i)*time.Microsecond), "c"))
				changes[w%readers] <- struct{}{}
			}
		})
	}
	done := make(chan struct{})
	go func() {
		writersWG.Wait()
		for _, ch := range changes {
			close(ch)
		}
		readersWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("concurrent chaos test timed out - possible deadlock")
	}
	if r.Len() != capacity {
		t.Fatalf("Len() = %d, want %d after concurrent chaos", r.Len(), capacity)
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

// TestFullRingSlot compares every wrap and expiration with a linear queue, including unused payload storage.
func TestFullRingSlot(t *testing.T) {
	t.Parallel()
	const age = time.Second
	for _, capacity := range []int{1, 2, 5} {
		t.Run(fmt.Sprintf("capacity_%d", capacity), func(t *testing.T) {
			t.Parallel()
			base := time.Unix(4, 0)
			r := NewRing(capacity, age)
			prefix := archivePacket(base, "prefix")
			dst := make([]Packet, 1, capacity+1)
			dst[0] = prefix
			var want []Packet
			appendAt := func(offset time.Duration, label string) {
				t.Helper()
				current := archivePacket(base.Add(offset), label)
				want = append(want, current)
				drop := 0
				for len(want)-drop > capacity || current.Time.Sub(want[drop].Time) > age {
					drop++
				}
				evicted := append([]Packet{prefix}, want[:drop]...)
				want = want[drop:]
				got := r.AppendEvictions(current, dst)
				if &got[0] != &dst[0] || !reflect.DeepEqual(got, evicted) || !reflect.DeepEqual(r.Snapshot(), want) {
					t.Fatalf("changed full ring at %q: evicted %v, retained %v, want %v and %v", label, got, r.Snapshot(), evicted, want)
				}
				for i := r.count; i < capacity; i++ {
					if !reflect.DeepEqual(r.buf[(r.start+i)%capacity], Packet{}) {
						t.Fatalf("retained expired packet at %q in slot %d", label, i)
					}
				}
			}
			for i := range 3*capacity + 1 {
				appendAt(0, fmt.Sprintf("wrap %d", i))
			}
			appendAt(age, "boundary")
			appendAt(age+time.Nanosecond, "past boundary")
			appendAt(0, "out of order")
			appendAt(3*age, "expire remaining")
			appendAt(3*age, "after expiry")
		})
	}
}
