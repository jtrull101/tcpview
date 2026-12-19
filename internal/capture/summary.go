package capture

import (
	"time"

	"github.com/jtrull101/tcpview/internal/store"
)

// TrafficTotals separates truncated captures from original wire traffic.
type TrafficTotals struct {
	Frames    int   `json:"frames"`
	Truncated int   `json:"truncated"`
	Wire      int64 `json:"wire_bytes"`
	Captured  int64 `json:"captured_bytes"`
}

// add counts one indexed frame without retaining its contents.
func (s *TrafficTotals) add(length, captured int) {
	s.Frames++
	s.Wire += int64(length)
	s.Captured += int64(captured)
	if captured < length {
		s.Truncated++
	}
}

// Summary contains aggregate observations only. Untimed selections omit both timestamps.
type Summary struct {
	Signals   Diagnostics                   `json:"diagnostics"`
	Total     TrafficTotals                 `json:"total"`
	Protocols map[store.Proto]TrafficTotals `json:"protocols"`
	First     time.Time                     `json:"first,omitzero"`
	Last      time.Time                     `json:"last,omitzero"`
	Missing   int                           `json:"missing_timestamps"`
}

// Observe tracks timestamp extrema even if the capture clock jumps backward.
func (s *Summary) Observe(p store.Packet, captured int) {
	if s.Protocols == nil {
		s.Protocols = make(map[store.Proto]TrafficTotals)
	}
	s.Total.add(p.Length, captured)
	totals := s.Protocols[p.Proto]
	totals.add(p.Length, captured)
	s.Protocols[p.Proto] = totals
	if p.Time.IsZero() {
		s.Missing++
		return
	}
	if s.First.IsZero() || p.Time.Before(s.First) {
		s.First = p.Time.UTC()
	}
	if s.Last.IsZero() || p.Time.After(s.Last) {
		s.Last = p.Time.UTC()
	}
}

// Summary aggregates file indices in the same order and scope as a filtered export.
func (o *Offline) Summary(indices []int) Summary {
	s := Summary{Protocols: make(map[store.Proto]TrafficTotals), Signals: o.Diagnostics(indices)}
	for _, i := range indices {
		s.Observe(o.Metadata(i), o.CapturedLength(i))
	}
	return s
}
