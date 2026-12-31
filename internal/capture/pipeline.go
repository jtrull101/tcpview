package capture

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
)

// ArchiveQueueCapacity provides up to 500 ms of buffering at 100,000 frames/s.
const ArchiveQueueCapacity = 50_000

// ArchiveBatchSize bounds the additional slots owned by the single archive writer.
const ArchiveBatchSize = 128

// pendingPayloadLimit includes in-flight batches as well as queued frame buffers.
const pendingPayloadLimit = 64 << 20

// QueueProfile selects a bounded pair of packet and payload limits.
type QueueProfile uint8

const (
	DefaultQueue QueueProfile = iota
	LargeQueue
	BufferedQueue
)

// Progress distinguishes input from archive loss. Received excludes the initial UI handoff.
type Progress struct {
	Received, Dropped, Failed uint64
	Pending                   int
	PendingPayloadBytes       int // Backing buffer capacity charged to queued and in-flight frames.
	PeakPending               int // Most accepted frames awaiting completion, including the in-flight batch.
	PeakPayloadBytes          int // Largest sum of backing buffer capacities held by pending frames.
	LastError                 error
	longestDropRun            uint64 // Most consecutive evictions rejected before another admission.
	payloadDrops              uint64 // Subset of Dropped rejected while a queue slot was available.
}

// Pipeline consumes one source after the initial frame and owns its archive queue.
type Pipeline struct {
	once         sync.Once
	inputDone    chan struct{}
	ring         *store.Ring
	write        func([]store.Packet) (uint64, error)
	mu           sync.Mutex
	progress     Progress
	gaps         *ArchiveGaps
	ready        chan struct{} // Coalesced wakeup for the sole writer.
	waiting      int           // Pending frames outside the current write.
	queueLimit   int
	head         int
	scanPrefix   int // Fall back to scanning until these records have drained.
	allocated    int // Occupied and reusable records, starting at head.
	pending      []*store.Packet
	dropRun      uint64
	payloadLimit int
	active       []store.Packet // Identity of the single writer buffer, protected by mu.
	batches      uint64         // Completed writes, including failures, under mu.
	commit       sync.Mutex
	reclaim      sync.Mutex // Protects slot reuse without spanning disk I/O.
}

// NewPipeline associates a ring with an optional archive writer for one capture.
func NewPipeline(ring *store.Ring, write func([]store.Packet) (uint64, error)) *Pipeline {
	return new(ArchiveGaps).Pipeline(ring, write, DefaultQueue)
}

// Pipeline carries session loss information into the next source's rewind queries.
func (g *ArchiveGaps) Pipeline(ring *store.Ring, write func([]store.Packet) (uint64, error), profile QueueProfile) *Pipeline {
	capacity, payloadLimit := ArchiveQueueCapacity, pendingPayloadLimit
	switch profile {
	case BufferedQueue:
		const bufferedCapacity = 125_000
		const bufferedPayloadLimit = 128 << 20
		capacity, payloadLimit = bufferedCapacity, bufferedPayloadLimit
	case LargeQueue:
		const largeCapacity = 1_000_000
		const largePayloadLimit = 1 << 30
		capacity, payloadLimit = largeCapacity, largePayloadLimit
	}
	var pending []*store.Packet
	if write == nil {
		capacity = 0
	} else {
		pending = make([]*store.Packet, capacity+ArchiveBatchSize)
	}
	return &Pipeline{payloadLimit: payloadLimit, gaps: g, inputDone: make(chan struct{}), ring: ring, write: write, pending: pending, ready: make(chan struct{}, 1), queueLimit: capacity}
}

// Run drains one source exactly once, including outstanding writes before returning.
func (p *Pipeline) Run(packets <-chan store.Packet) {
	p.once.Do(func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			batch := make([]store.Packet, ArchiveBatchSize)
			for range p.ready {
				for n := p.take(batch); n != 0; n = p.take(batch) {
					p.persist(batch[:n])
					clear(batch[:n])
				}
			}
		}()
		for frame := range packets {
			p.accept(frame)
		}
		close(p.ready)
		close(p.inputDone)
		<-done
	})
}

// take copies queued records in order without releasing their rewind slots until persist.
func (p *Pipeline) take(batch []store.Packet) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch = batch[:min(len(batch), p.waiting)]
	start := p.progress.Pending - p.waiting
	for i := range batch {
		batch[i] = *p.pendingAt(start + i)
	}
	p.active = batch
	p.waiting -= len(batch)
	return len(batch)
}

// slot wraps offsets up to one full queue length.
func (p *Pipeline) slot(offset int) int {
	index := p.head + offset
	if index >= len(p.pending) {
		return index - len(p.pending)
	}
	return index
}

// pendingAt addresses a slot relative to the oldest uncommitted frame under mu or commit.
func (p *Pipeline) pendingAt(offset int) *store.Packet {
	return p.pending[p.slot(offset)]
}

// reserveBatch adds stable packet addresses beyond the occupied prefix under mu.
func (p *Pipeline) reserveBatch() {
	records := make([]store.Packet, min(ArchiveBatchSize, len(p.pending)-p.allocated))
	for i := range records {
		p.pending[p.slot(p.allocated)] = &records[i]
		p.allocated++
	}
}

// queueTime keeps both orderings used by time.Time comparisons with mixed clock sources.
type queueTime struct {
	stamp, wall time.Time
	monotonic   bool
}

// packetClock strips the monotonic reading for comparisons with wall-only requests.
func packetClock(at time.Time) queueTime {
	wall := at.Round(0)
	// Equal compares instants, but the representation tells us whether elapsed time is present.
	return queueTime{stamp: at, wall: wall, monotonic: at != wall}
}

// trackOrder keeps binary search disabled until both clock orders agree on the remaining suffix.
func (p *Pipeline) trackOrder(previous, next queueTime) {
	switch {
	case !next.monotonic && previous.monotonic:
		// Once the preceding monotonic sample drains, only wall time matters.
		p.scanPrefix = p.progress.Pending
	case next.stamp.Before(previous.stamp) || next.wall.Before(previous.wall) || (next.monotonic && !previous.monotonic):
		p.scanPrefix = p.progress.Pending + 1
	}
}

// reject records a capacity loss under mu. Only a new admission ends the run.
func (p *Pipeline) reject(at time.Time) {
	p.gaps.Record(at)
	p.progress.Dropped++
	p.dropRun++
	p.progress.longestDropRun = max(p.progress.longestDropRun, p.dropRun)
}

// accept never waits on disk. Rejected evictions leave the newest live view intact.
func (p *Pipeline) accept(frame store.Packet) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.progress.Received++
	// Capacity eviction needs one slot. Age pruning may grow the slice.
	var scratch [1]store.Packet
	evicted := p.ring.AppendEvictions(frame, scratch[:0])
	if p.write == nil {
		return
	}
	for _, old := range evicted {
		// Only this producer can fill the queue. The reader can only free space.
		if p.waiting == p.queueLimit {
			p.reject(old.Time)
			continue
		}
		if cap(old.Raw) > p.payloadLimit-p.progress.PendingPayloadBytes {
			p.progress.payloadDrops++
			p.reject(old.Time)
			continue
		}
		p.dropRun = 0
		if p.progress.Pending == p.allocated {
			p.reserveBatch()
		}
		slot := p.pendingAt(p.progress.Pending)
		if n := p.progress.Pending; n > 0 {
			p.trackOrder(packetClock(p.pendingAt(n-1).Time), packetClock(old.Time))
		}
		*slot = old
		p.progress.Pending++
		p.progress.PendingPayloadBytes += cap(old.Raw)
		p.progress.PeakPending = max(p.progress.PeakPending, p.progress.Pending)
		p.progress.PeakPayloadBytes = max(p.progress.PeakPayloadBytes, p.progress.PendingPayloadBytes)
		p.waiting++
		if p.waiting == 1 {
			// A previous wake may still be buffered while the writer drains.
			select {
			case p.ready <- struct{}{}:
			default:
			}
		}
	}
}

// persist advances the pending boundary only after the write result is known.
func (p *Pipeline) persist(batch []store.Packet) {
	p.commit.Lock()
	defer p.commit.Unlock()
	failed, err := p.write(batch)
	p.reclaim.Lock()
	defer p.reclaim.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, frame := range batch {
		p.progress.PendingPayloadBytes -= cap(frame.Raw)
		// Move the cleared record behind all unused slots, including on wrap.
		*p.pending[p.head] = store.Packet{}
		tail := p.slot(p.allocated)
		p.pending[p.head], p.pending[tail] = p.pending[tail], p.pending[p.head]
		p.head = p.slot(1)
	}
	p.active = nil
	p.batches++
	p.progress.Pending -= len(batch)
	p.scanPrefix = max(0, p.scanPrefix-len(batch))
	if err != nil {
		// A partial batch reports a count without identifying the failed records.
		for _, frame := range batch {
			p.gaps.Record(frame.Time)
		}
		p.progress.Failed += failed
		p.progress.LastError = err
	}
}

// Progress returns a consistent snapshot without waiting on the archive writer.
func (p *Pipeline) Progress() Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.progress
}

// LossCounts separates capacity rejections from failed writes without exposing storage errors.
func (s Progress) LossCounts() string {
	return fmt.Sprintf("archive queue dropped %d (queue full %d, payload limit %d), writes failed %d, longest drop run %d frames",
		s.Dropped, s.Dropped-s.payloadDrops, s.payloadDrops, s.Failed, s.longestDropRun)
}

// Loss reports missing archive frames after a drain, preserving the latest storage error.
func (s Progress) Loss() error {
	if s.Dropped == 0 && s.Failed == 0 {
		return nil
	}
	return fmt.Errorf("%s: %v", s.LossCounts(), s.LastError)
}

// ErrArchiveGap flags known storage uncertainty even when all surviving records decode.
var ErrArchiveGap = errors.New("archive loss in rewind window")

// Window snapshots live and pending frames at the disk boundary to avoid gaps or duplicates.
func (p *Pipeline) Window(reader *store.ArchiveReader, from, to time.Time) ([]store.Packet, error) {
	read, tail := p.windowSnapshot(reader, from, to)
	incomplete := p.gaps.Overlaps(from, to)
	archived, err := read(from, to)
	if incomplete && err == nil {
		err = ErrArchiveGap
	}
	if len(archived) == 0 {
		return tail, err
	}
	return append(archived, tail...), err
}

// windowSnapshot uses the serialized boundary whenever an independent disk view is unsafe.
func (p *Pipeline) windowSnapshot(reader *store.ArchiveReader, from, to time.Time) (func(time.Time, time.Time) ([]store.Packet, error), []store.Packet) {
	if !p.commit.TryLock() {
		if read, tail := p.independentWindow(reader, from, to); read != nil {
			return read, tail
		}
		p.commit.Lock()
	}
	defer p.commit.Unlock()
	tail := p.BufferedWindow(from, to)
	return reader.Snapshot(), tail
}

// windowReader offers only snapshots that can be checked against the pending queue.
type windowReader interface {
	PendingSnapshot([]store.Packet) func(time.Time, time.Time) ([]store.Packet, error)
	IndexedSnapshot() func(time.Time, time.Time) ([]store.Packet, error)
}

// independentWindow keeps disk I/O outside the preview locks. The pending queue
// still covers any in-flight write if no batch completed during the directory scan.
func (p *Pipeline) independentWindow(reader windowReader, from, to time.Time) (func(time.Time, time.Time) ([]store.Packet, error), []store.Packet) {
	p.mu.Lock()
	before, batch := p.batches, p.active
	p.mu.Unlock()
	read := reader.PendingSnapshot(batch)
	if read != nil {
		tail := p.BufferedWindow(from, to)
		p.mu.Lock()
		unchanged := before == p.batches
		p.mu.Unlock()
		if unchanged {
			return read, tail
		}
		return nil, nil
	}
	read = reader.IndexedSnapshot()
	if read == nil {
		return nil, nil
	}
	p.reclaim.Lock()
	defer p.reclaim.Unlock()
	p.mu.Lock()
	start, end := p.pendingBounds(from, to)
	// A single writer can expose at most the first batch before incrementing
	// batches. Unordered queues conservatively start at zero.
	if before != p.batches || (start != end && start < ArchiveBatchSize) {
		p.mu.Unlock()
		return nil, nil
	}
	live := p.ring.Range(from, to)
	p.mu.Unlock()
	tail, _ := p.copyWindow(nil, live, start, end, true, from, to)
	return read, tail
}

// BufferedWindow copies queued and live frames in the inclusive range without
// waiting for disk. Only Window can combine this preview with committed history.
func (p *Pipeline) BufferedWindow(from, to time.Time) []store.Packet {
	frames, _ := p.bufferedWindow(nil, from, to)
	return frames
}

// Preview returns buffered rows in stable timestamp order without waiting for disk.
// The caller may supply cleared storage that no active window still references.
func (p *Pipeline) Preview(spare []store.Packet, from, to time.Time) []store.Packet {
	frames, ordered := p.bufferedWindow(spare, from, to)
	if !ordered {
		sort.SliceStable(frames, func(i, j int) bool { return frames[i].Time.Before(frames[j].Time) })
	}
	return frames
}

// bufferedWindow reports whether queue bounds already prove timestamp order.
func (p *Pipeline) bufferedWindow(spare []store.Packet, from, to time.Time) ([]store.Packet, bool) {
	p.reclaim.Lock()
	defer p.reclaim.Unlock()
	p.mu.Lock()
	live := p.ring.Range(from, to)
	ordered := p.scanPrefix == 0
	start, end := p.pendingBounds(from, to)
	p.mu.Unlock()

	return p.copyWindow(spare, live, start, end, ordered, from, to)
}

// copyWindow reads the pending prefix under reclaim after releasing the producer lock.
func (p *Pipeline) copyWindow(spare, live []store.Packet, start, end int, ordered bool, from, to time.Time) ([]store.Packet, bool) {
	// Only persist can advance the head or release a slot. New evictions
	// append beyond this prefix while reclaim protects the occupied slots.
	if start == end {
		return live, false
	}
	var queued []store.Packet
	if ordered {
		// Binary search already identified an exact range. Avoid growing a pointer list for wide previews.
		queued = windowStorage(spare, end-start, len(live))
		for i := range queued {
			queued[i] = *p.pendingAt(start + i)
		}
	} else {
		var matches []*store.Packet
		for i := start; i < end; i++ {
			frame := p.pendingAt(i)
			if !frame.Time.Before(from) && !frame.Time.After(to) {
				matches = append(matches, frame)
			}
		}
		if len(matches) == 0 {
			return live, false
		}
		// Grow only the pointer list, then copy each matching packet once.
		queued = windowStorage(spare, len(matches), len(live))
		for i, frame := range matches {
			queued[i] = *frame
		}
	}
	// Stable timestamp sorting preserves this order for equal timestamps.
	return append(queued, live...), ordered && len(live) == 0
}

// windowStorage reserves space for live rows without retaining unrelated packet references.
func windowStorage(spare []store.Packet, queued, live int) []store.Packet {
	total := queued + live
	if cap(spare) < total {
		return make([]store.Packet, queued, total)
	}
	return spare[:queued]
}

// pendingBounds selects a half-open candidate range under mu. Tied timestamps stay together.
func (p *Pipeline) pendingBounds(from, to time.Time) (int, int) {
	count := p.progress.Pending
	if p.scanPrefix != 0 {
		return 0, count
	}
	start := sort.Search(count, func(i int) bool { return !p.pendingAt(i).Time.Before(from) })
	width := sort.Search(count-start, func(i int) bool { return p.pendingAt(start + i).Time.After(to) })
	return start, start + width
}
