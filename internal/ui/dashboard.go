package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
)

// summarize computes the dashboard once on entry so repaints do not rescan the file.
func (o offlineBrowser) summarize() string {
	return dashboardView(o.file.Summary(o.matches))
}

// dashboardView renders protocols in stable order and omits the time span for untimed captures.
func dashboardView(s capture.Summary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Selection dashboard • %d frames\n%d wire bytes • %d captured bytes\n%d truncated • %d without timestamps\n", s.Total.Frames, s.Total.Wire, s.Total.Captured, s.Total.Truncated, s.Missing)
	if !s.First.IsZero() {
		fmt.Fprintf(&b, "Start %s • span %s\n", s.First.UTC().Format(time.RFC3339Nano), s.Last.Sub(s.First))
	}
	const row = "%-10s %10v %15v %15v %10v\n"
	fmt.Fprintf(&b, "\n"+row, "Protocol", "Frames", "Wire bytes", "Captured bytes", "Truncated")
	for _, proto := range slices.Sorted(maps.Keys(s.Protocols)) {
		t := s.Protocols[proto]
		fmt.Fprintf(&b, row, proto, t.Frames, t.Wire, t.Captured, t.Truncated)
	}
	d := s.Signals
	fmt.Fprintf(&b, "\nTCP flags • SYN %d • SYN-ACK %d • FIN %d • RST %d\n", d.SYN, d.SYNACK, d.FIN, d.RST)
	fmt.Fprintf(&b, "UDP DNS • %d queries • %d responses • TC %d\n", d.Queries, d.Responses, d.TruncatedDNS)
	fmt.Fprintf(&b, "DNS errors • NXDOMAIN %d • SERVFAIL %d • other %d\n", d.NXDomain, d.ServFail, d.OtherErrors)
	b.WriteString("\nPress any key to return")
	return b.String()
}
