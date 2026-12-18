package capture

import (
	"fmt"
	"sync"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
)

// ArchiveQueueCapacity bounds pending frame writes even when storage stalls.
const ArchiveQueueCapacity = 1024

// Progress distinguishes input from archive loss. Received excludes the initial UI handoff.
type Progress struct {
	Received, Dropped, Failed uint64
	Pending                   int
	LastError                 error
}

// Pipeline consumes one source after the initial frame and owns its archive queue.
type Pipeline struct {
	once      sync.Once
	inputDone chan struct{}
	ring      *store.Ring
	write     func(store.Packet) error
	mu        sync.Mutex
	progress  Progress
	queue     chan store.Packet
	pending   []store.Packet
	commit    sync.Mutex
}

// NewPipeline associates a ring with an optional archive writer for one capture.
func NewPipeline(ring *store.Ring, write func(store.Packet) error) *Pipeline {
	return &Pipeline{inputDone: make(chan struct{}), ring: ring, write: write, queue: make(chan store.Packet, ArchiveQueueCapacity)}
}

// Run drains one source exactly once, including outstanding writes before returning.
func (p *Pipeline) Run(packets <-chan store.Packet) {
	p.once.Do(func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			for frame := range p.queue {
				p.persist(frame)
			}
		}()
		for frame := range packets {
			p.accept(frame)
		}
		close(p.queue)
		close(p.inputDone)
		<-done
	})
}

// accept never waits on disk. Rejected evictions leave the newest live view intact.
func (p *Pipeline) accept(frame store.Packet) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.progress.Received++
	evicted := p.ring.Add(frame)
	if p.write == nil {
		return
	}
	for _, old := range evicted {
		select {
		case p.queue <- old:
			p.pending = append(p.pending, old)
		default:
			p.progress.Dropped++
		}
	}
}

// persist advances the pending boundary only after the write result is known.
func (p *Pipeline) persist(frame store.Packet) {
	p.commit.Lock()
	defer p.commit.Unlock()
	err := p.write(frame)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending[0] = store.Packet{}
	p.pending = p.pending[1:]
	if err != nil {
		p.progress.Failed++
		p.progress.LastError = err
	}
}

// Progress returns a consistent snapshot without waiting on the archive writer.
func (p *Pipeline) Progress() Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	stats := p.progress
	stats.Pending = len(p.pending)
	return stats
}

// Loss reports missing archive frames after a drain, preserving the latest storage error.
func (s Progress) Loss() error {
	if s.Dropped == 0 && s.Failed == 0 {
		return nil
	}
	return fmt.Errorf("archive queue dropped %d, writes failed %d: %v", s.Dropped, s.Failed, s.LastError)
}

// Window snapshots live and pending frames at the disk boundary to avoid gaps or duplicates.
func (p *Pipeline) Window(reader *store.ArchiveReader, from, to time.Time) ([]store.Packet, error) {
	p.commit.Lock()
	p.mu.Lock()
	recent := p.ring.Range(from, to)
	for _, frame := range p.pending {
		if !frame.Time.Before(from) && !frame.Time.After(to) {
			recent = append(recent, frame)
		}
	}
	p.mu.Unlock()
	read := reader.Snapshot()
	p.commit.Unlock()
	archived, err := read(from, to)
	return append(archived, recent...), err
}
