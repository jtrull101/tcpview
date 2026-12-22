package capture

import (
	"sync"
	"time"
)

// Reserve up to 1,024 recent loss intervals before compacting the older half.
const gapLimit = 1024

// gapSpan bounds uncertain packet timestamps, including out-of-order capture clocks.
type gapSpan struct {
	first, last time.Time
}

// include expands both bounds independently for late arrivals.
func (s *gapSpan) include(at time.Time) {
	if at.Before(s.first) {
		s.first = at
	}
	if at.After(s.last) {
		s.last = at
	}
}

// ArchiveGaps tracks storage uncertainty for one capture session across interface switches.
// The zero value starts empty. Only timestamps are retained.
type ArchiveGaps struct {
	mu    sync.Mutex
	spans []gapSpan
}

// Record groups consecutive losses within a second. Older intervals are conservatively
// merged when full so a long-running capture cannot silently forget a missing record.
func (g *ArchiveGaps) Record(at time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if n := len(g.spans); n != 0 {
		last := &g.spans[n-1]
		if last.first.Unix() == at.Unix() {
			last.include(at)
			return
		}
	}
	if len(g.spans) == gapLimit {
		const half = gapLimit / 2
		for _, span := range g.spans[1:half] {
			g.spans[0].include(span.first)
			g.spans[0].include(span.last)
		}
		g.spans = append(g.spans[:1], g.spans[half:]...)
	}
	g.spans = append(g.spans, gapSpan{first: at, last: at})
}

// Overlaps reports possible archive loss within the inclusive rewind interval.
func (g *ArchiveGaps) Overlaps(from, to time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, span := range g.spans {
		if !span.last.Before(from) && !span.first.After(to) {
			return true
		}
	}
	return false
}
