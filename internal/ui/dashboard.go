package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

// trafficTotals separates truncated captures from original wire traffic.
type trafficTotals struct {
	frames, truncated int
	wire, captured    int64
}

// add counts one indexed frame without retaining its contents.
func (s *trafficTotals) add(length, captured int) {
	s.frames++
	s.wire += int64(length)
	s.captured += int64(captured)
	if captured < length {
		s.truncated++
	}
}

// captureSummary describes the current selection in file order.
type captureSummary struct {
	signals     capture.Diagnostics
	total       trafficTotals
	protocols   map[store.Proto]trafficTotals
	first, last time.Time
	missing     int
}

// observe tracks timestamp extrema even if the capture clock jumps backward.
func (s *captureSummary) observe(p store.Packet, captured int) {
	s.total.add(p.Length, captured)
	totals := s.protocols[p.Proto]
	totals.add(p.Length, captured)
	s.protocols[p.Proto] = totals
	if p.Time.IsZero() {
		s.missing++
		return
	}
	if s.first.IsZero() || p.Time.Before(s.first) {
		s.first = p.Time
	}
	if s.last.IsZero() || p.Time.After(s.last) {
		s.last = p.Time
	}
}

// summarize computes the dashboard once on entry so repaints do not rescan the file.
func (o offlineBrowser) summarize() string {
	s := captureSummary{protocols: make(map[store.Proto]trafficTotals)}
	for _, index := range o.matches {
		s.observe(o.file.Metadata(index), o.file.CapturedLength(index))
	}
	s.signals = o.file.Diagnostics(o.matches)
	return s.view()
}

// view renders a stable protocol order and omits the time span for untimed captures.
func (s captureSummary) view() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Selection dashboard • %d frames\n%d wire bytes • %d captured bytes\n%d truncated • %d without timestamps\n", s.total.frames, s.total.wire, s.total.captured, s.total.truncated, s.missing)
	if !s.first.IsZero() {
		fmt.Fprintf(&b, "Start %s • span %s\n", s.first.UTC().Format(time.RFC3339Nano), s.last.Sub(s.first))
	}
	const row = "%-10s %10v %15v %15v %10v\n"
	fmt.Fprintf(&b, "\n"+row, "Protocol", "Frames", "Wire bytes", "Captured bytes", "Truncated")
	for _, proto := range slices.Sorted(maps.Keys(s.protocols)) {
		t := s.protocols[proto]
		fmt.Fprintf(&b, row, proto, t.frames, t.wire, t.captured, t.truncated)
	}
	d := s.signals
	fmt.Fprintf(&b, "\nTCP flags • SYN %d • SYN-ACK %d • FIN %d • RST %d\n", d.SYN, d.SYNACK, d.FIN, d.RST)
	fmt.Fprintf(&b, "UDP DNS • %d queries • %d responses • TC %d\n", d.Queries, d.Responses, d.TruncatedDNS)
	fmt.Fprintf(&b, "DNS errors • NXDOMAIN %d • SERVFAIL %d • other %d\n", d.NXDomain, d.ServFail, d.OtherErrors)
	b.WriteString("\nPress any key to return")
	return b.String()
}
