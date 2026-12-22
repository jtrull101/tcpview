package capture

import (
	"sync"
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

// merge adds independent wire and capture totals.
func (s *TrafficTotals) merge(other TrafficTotals) {
	s.Frames += other.Frames
	s.Truncated += other.Truncated
	s.Wire += other.Wire
	s.Captured += other.Captured
}

// merge combines disjoint selections, excluding missing timestamps from the extrema.
func (s *Summary) merge(other Summary) {
	s.Total.merge(other.Total)
	s.Missing += other.Missing
	s.Signals.merge(other.Signals)
	for proto, part := range other.Protocols {
		totals := s.Protocols[proto]
		totals.merge(part)
		s.Protocols[proto] = totals
	}
	if other.First.IsZero() {
		return
	}
	if s.First.IsZero() || other.First.Before(s.First) {
		s.First = other.First
	}
	if s.Last.IsZero() || other.Last.After(s.Last) {
		s.Last = other.Last
	}
}

// summaryWorkers bounds concurrent scans and keeps small selections on the caller.
func summaryWorkers(count int) int {
	const perWorker = 1 << 16
	return min(4, 1+count/perWorker)
}

// Summary combines independent portions of the filtered export selection.
func (o *Offline) Summary(indices []int) Summary {
	workers := summaryWorkers(len(indices))
	parts := make([]Summary, workers-1)
	var group sync.WaitGroup
	width := len(indices) / workers
	for i := range parts {
		group.Go(func() {
			parts[i] = o.summarizeRange(indices[i*width : (i+1)*width])
		})
	}
	result := o.summarizeRange(indices[len(parts)*width:])
	group.Wait()
	for _, part := range parts {
		result.merge(part)
	}
	return result
}

// summarizeRange visits each record once and owns the resulting protocol map.
func (o *Offline) summarizeRange(indices []int) Summary {
	s := Summary{Protocols: make(map[store.Proto]TrafficTotals)}
	for _, i := range indices {
		r := &o.records[i]
		s.Observe(r.packet, r.size)
		s.Signals.observe(r.signals)
	}
	return s
}
