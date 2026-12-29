package capture

import (
	"encoding/json"
	"net/netip"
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

// HasTime reports whether at least one frame supplied a timestamp.
func (s Summary) HasTime() bool { return s.Total.Frames > s.Missing }

// MarshalJSON omits bounds only when all selected packets are untimed.
func (s Summary) MarshalJSON() ([]byte, error) {
	type fields Summary
	view := struct {
		fields
		First *time.Time `json:"first,omitempty"`
		Last  *time.Time `json:"last,omitempty"`
	}{fields: fields(s)}
	if s.HasTime() {
		view.First, view.Last = &s.First, &s.Last
	}
	return json.Marshal(view)
}

// Observe tracks timestamp extrema even if the capture clock jumps backward.
func (s *Summary) Observe(p store.Packet, captured int) {
	if s.Protocols == nil {
		s.Protocols = make(map[store.Proto]TrafficTotals)
	}
	totals := s.Protocols[p.Proto]
	s.observePacket(&p, captured, &totals)
	s.Protocols[p.Proto] = totals
}

// observePacket updates the selection and its current protocol without copying packet metadata.
func (s *Summary) observePacket(p *store.Packet, captured int, totals *TrafficTotals) {
	timed := s.HasTime()
	s.Total.add(p.Length, captured)
	totals.add(p.Length, captured)
	if !p.HasTime() {
		s.Missing++
		return
	}
	if !timed || p.Time.Before(s.First) {
		s.First = p.Time.UTC()
	}
	if !timed || p.Time.After(s.Last) {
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
	timed := s.HasTime()
	s.Total.merge(other.Total)
	s.Missing += other.Missing
	s.Signals.merge(other.Signals)
	for proto, part := range other.Protocols {
		totals := s.Protocols[proto]
		totals.merge(part)
		s.Protocols[proto] = totals
	}
	if !other.HasTime() {
		return
	}
	if !timed || other.First.Before(s.First) {
		s.First = other.First
	}
	if !timed || other.Last.After(s.Last) {
		s.Last = other.Last
	}
}

// A byte covers the complete set of distinct views in a compact block.
const maxSharedViews = 256

// recordBlock keeps a completed portion of the index and its immutable aggregate.
type recordBlock struct {
	records []record
	views   []store.PacketView
	classes []uint8 // Per-row view IDs, or nil when views stores one entry per record.
	summary Summary
}

// completeBlock computes the aggregate while the newly decoded records are still hot.
func completeBlock(records []record) recordBlock {
	// Only fields exposed by PacketView may be shared. Packet reads still use the original record.
	type identity struct {
		iface    string
		offset   int64
		proto    store.Proto
		src, dst netip.AddrPort
		length   int
	}
	var s Summary
	var views, dictionary []store.PacketView
	classes := make([]uint8, len(records))
	// Bound temporary storage even if every packet belongs to a different conversation.
	seen := make(map[identity]uint8)
	for i := range records {
		r := &records[i]
		p := &r.packet
		key := identity{iface: p.Iface, offset: p.InterfaceOffset, proto: p.Proto, src: netip.AddrPortFrom(p.SrcIP, p.SrcPort), dst: netip.AddrPortFrom(p.DstIP, p.DstPort), length: p.Length}
		code, known := seen[key]
		view := p.View()
		next := len(dictionary)
		switch {
		case known:
			view = dictionary[code]
		case next < maxSharedViews:
			code = uint8(next)
			seen[key] = code
			dictionary = append(dictionary, view)
		case views == nil:
			// The first overflow expands the prefix once. Keep sharing the first 256 views.
			views = make([]store.PacketView, len(records))
			for j, prior := range classes[:i] {
				views[j] = dictionary[prior]
			}
			classes = nil
		}
		if views == nil {
			classes[i] = code
		} else {
			views[i] = view
		}
		s.Observe(r.packet, r.size)
		s.Signals.observe(r.signals)
	}
	if views == nil {
		views = dictionary
	}
	return recordBlock{records: records, views: views, classes: classes, summary: s}
}

// startsWithBlock checks every selected index so gaps and duplicates cannot expand a filter.
func (o *Offline) startsWithBlock(indices []int) bool {
	if len(indices) < recordsPerBlock {
		return false
	}
	first := indices[0]
	if first%recordsPerBlock != 0 || first/recordsPerBlock >= len(o.blocks) {
		return false
	}
	for offset, index := range indices[:recordsPerBlock] {
		if index != first+offset {
			return false
		}
	}
	return true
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

// summarizeRange merges complete blocks and scans the remaining records individually.
func (o *Offline) summarizeRange(indices []int) Summary {
	s := Summary{Protocols: make(map[store.Proto]TrafficTotals)}
	// Each worker owns the counters. Copy them to the public map once per protocol.
	counters := make(map[store.Proto]*TrafficTotals)
	var proto store.Proto
	var totals *TrafficTotals
	for len(indices) != 0 {
		if o.startsWithBlock(indices) {
			s.merge(o.blocks[indices[0]/recordsPerBlock].summary)
			indices = indices[recordsPerBlock:]
			continue
		}
		r := o.recordAt(indices[0])
		indices = indices[1:]
		if totals == nil || r.packet.Proto != proto {
			proto = r.packet.Proto
			totals = counters[proto]
			if totals == nil {
				totals = new(TrafficTotals)
				counters[proto] = totals
			}
		}
		s.observePacket(&r.packet, r.size, totals)
		s.Signals.observe(r.signals)
	}
	for name, counts := range counters {
		total := s.Protocols[name]
		total.merge(*counts)
		s.Protocols[name] = total
	}
	return s
}
