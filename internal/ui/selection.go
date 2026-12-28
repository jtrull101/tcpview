package ui

import (
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
)

// packetSelection indexes noncontiguous matches and tracks ownership of the backing slice.
type packetSelection struct {
	packets         []store.Packet
	offsets         []int
	hasMetadataOnly bool
	reusable        bool // Only live snapshots still owned exclusively by the UI.
}

// count includes all matching packets, even those outside the rendered page.
func (s packetSelection) count() int {
	if s.offsets == nil {
		return len(s.packets)
	}
	return len(s.offsets)
}

// at borrows the packet at a filtered position. The caller must not modify it.
func (s packetSelection) at(i int) *store.Packet {
	if s.offsets != nil {
		i = s.offsets[i]
	}
	return &s.packets[i]
}

// filterPackets checks export eligibility once per selection, including records outside the viewport.
func filterPackets(pkts []store.Packet, active filter.Filter) packetSelection {
	selected := matchingPackets(pkts, active)
	for i := range selected.count() {
		packet := selected.at(i)
		if packet.MetadataOnly {
			selected.hasMetadataOnly = true
			break
		}
	}
	return selected
}

// matchingPackets retains capture order while sharing packet data with detail and pending exports.
func matchingPackets(pkts []store.Packet, active filter.Filter) packetSelection {
	if active.IsZero() {
		return packetSelection{packets: pkts}
	}
	offsets := scanOffsets(make([]int, len(pkts)), func(_, start, end int, matches []int) []int {
		for i := start; i < end; i++ {
			if active.MatchesView(pkts[i].View()) {
				matches = append(matches, i)
			}
		}
		return matches
	})
	if len(offsets) == 0 {
		return packetSelection{}
	}
	// scanOffsets returns unique positions in increasing order.
	first := offsets[0]
	end := first + len(offsets)
	if offsets[len(offsets)-1] == end-1 {
		return packetSelection{packets: pkts[first:end:end]}
	}
	return packetSelection{packets: pkts, offsets: offsets}
}
