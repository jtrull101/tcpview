package capture

import (
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestSummarySelection checks exact totals on a nonchronological subset with missing time and partial frames.
func TestSummarySelection(t *testing.T) {
	t.Parallel()
	at := time.Unix(1700000000, 0).UTC()
	file := Offline{records: []record{
		{packet: store.Packet{Proto: store.ProtoTCP, Time: at.Add(time.Second), Length: 120}, size: 90, signals: frameSignals{syn: true}},
		{packet: store.Packet{Proto: store.ProtoUDP, Time: at.Add(time.Hour), Length: 512}, size: 512, signals: frameSignals{dns: queryDNS}},
		{packet: store.Packet{Proto: store.ProtoTCP, Time: at, Length: 64}, size: 64},
		{packet: store.Packet{Proto: store.ProtoUDP, Length: 128}, size: 80},
		{packet: store.Packet{Proto: store.ProtoTCP, Time: at.Add(2 * time.Second), Length: 60}, size: 60},
	}}
	s := file.Summary([]int{0, 2, 3, 4})
	if s.Total != (TrafficTotals{Frames: 4, Wire: 372, Captured: 294, Truncated: 2}) || s.Missing != 1 || s.First != at || s.Last != at.Add(2*time.Second) || s.Signals != (Diagnostics{SYN: 1}) {
		t.Fatalf("summary %+v", s)
	}
	if s.Protocols[store.ProtoTCP] != (TrafficTotals{Frames: 3, Wire: 244, Captured: 214, Truncated: 1}) || s.Protocols[store.ProtoUDP] != (TrafficTotals{Frames: 1, Wire: 128, Captured: 80, Truncated: 1}) {
		t.Fatal(s.Protocols)
	}
	var direct Summary
	direct.Observe(file.Metadata(0), file.CapturedLength(0))
	if direct.Protocols[store.ProtoTCP] != direct.Total || direct.Total.Frames != 1 {
		t.Fatal(direct)
	}
}
