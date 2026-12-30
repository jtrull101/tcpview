package store

import (
	"sync"
	"time"
)

// Ring is a thread-safe, bounded in-memory buffer of the most recently
// observed packets. It is bounded by count (capacity) and, if maxAge is
// nonzero, additionally evicts anything older than that relative to the
// newest packet on every Add.
//
// Eviction is synchronous and returned to the caller rather than delivered
// via a callback: a callback invoked while holding the ring's lock risks
// deadlock or stalling every other Add/Snapshot call if it does anything
// slow (like a disk write), so instead the caller decides what to do with
// evicted packets (e.g. hand them to an archive writer) after Add returns.
type Ring struct {
	mu     sync.RWMutex
	buf    []Packet
	cap    int
	start  int
	count  int
	maxAge time.Duration
}

// NewRing reserves space on first insertion for at most maxLen packets (minimum 1).
// A nonzero maxAge also evicts packets older than that relative to the newest insertion.
func NewRing(maxLen int, maxAge time.Duration) *Ring {
	if maxLen <= 0 {
		maxLen = 1
	}
	return &Ring{
		cap:    maxLen,
		maxAge: maxAge,
	}
}

// Add inserts p, evicting the oldest packet(s) if the ring is at capacity or
// maxAge is exceeded, and returns whatever was evicted (oldest first, may be
// empty, may be more than one when maxAge prunes a backlog).
func (r *Ring) Add(p Packet) []Packet {
	return r.AppendEvictions(p, nil)
}

// AppendEvictions inserts p and appends evictions to dst oldest first.
// The ring never retains dst. Age pruning can exceed its capacity.
func (r *Ring) AppendEvictions(p Packet, dst []Packet) []Packet {
	r.mu.Lock()
	defer r.mu.Unlock()

	// An interface switch may retire the ring before the source opens.
	if r.buf == nil {
		r.buf = make([]Packet, r.cap)
	}
	if r.count == r.cap {
		// Reuse the outgoing slot before age pruning. Overwriting it releases the old payload.
		dst = append(dst, r.buf[r.start])
		r.buf[r.start] = p
		r.start = (r.start + 1) % r.cap
	} else {
		idx := (r.start + r.count) % r.cap
		r.buf[idx] = p
		r.count++
	}

	if r.maxAge > 0 {
		cutoff := p.Time.Add(-r.maxAge)
		for r.count > 0 && r.buf[r.start].Time.Before(cutoff) {
			dst = append(dst, r.evictOldestLocked())
		}
	}

	return dst
}

// evictOldestLocked removes and returns the oldest packet. Caller must hold r.mu.
func (r *Ring) evictOldestLocked() Packet {
	old := r.buf[r.start]
	r.buf[r.start] = Packet{} // drop the reference so GC can reclaim it
	r.start = (r.start + 1) % r.cap
	r.count--
	return old
}

// Len returns the current number of packets held.
func (r *Ring) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.count
}

// Cap returns the ring's fixed capacity.
func (r *Ring) Cap() int {
	return r.cap
}

// Snapshot returns a copy of all currently held packets, oldest first. Safe
// to use concurrently with Add; it never observes a torn/partial state.
func (r *Ring) Snapshot() []Packet {
	return r.SnapshotInto([]Packet{})
}

// SnapshotInto overwrites a caller-owned slice only when its length matches the ring.
// Passing nil requests new storage. Frame payloads remain immutable and shared.
func (r *Ring) SnapshotInto(out []Packet) []Packet {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(out) != r.count {
		out = make([]Packet, r.count)
	}
	// The result length bounds the first span even when the ring isn't full.
	n := copy(out, r.buf[r.start:])
	copy(out[n:], r.buf)
	return out
}

// Range returns held packets with Time in [from, to], oldest first.
func (r *Ring) Range(from, to time.Time) []Packet {
	r.mu.RLock()
	defer r.mu.RUnlock()
	// Rewind usually targets older packets. Count in place so a miss copies nothing.
	window := packetWindow{from: from, to: to}
	count := 0
	for i := range r.count {
		if window.contains(r.buf[(r.start+i)%r.cap].Time) {
			count++
		}
	}
	out := make([]Packet, 0, count)
	if count == 0 {
		return out
	}
	for i := range r.count {
		frame := &r.buf[(r.start+i)%r.cap]
		if window.contains(frame.Time) {
			out = append(out, *frame)
		}
	}
	return out
}

// Oldest returns the oldest held packet, if any.
func (r *Ring) Oldest() (Packet, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.count == 0 {
		return Packet{}, false
	}
	return r.buf[r.start], true
}

// Newest returns the most recently added packet, if any.
func (r *Ring) Newest() (Packet, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.count == 0 {
		return Packet{}, false
	}
	return r.buf[(r.start+r.count-1)%r.cap], true
}
