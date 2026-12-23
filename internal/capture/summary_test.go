package capture

import (
	"reflect"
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

// TestSummaryRanges compares all counters with serial observations across uneven selections.
func TestSummaryRanges(t *testing.T) {
	t.Parallel()
	at := time.Unix(1700000000, 0).UTC()
	file := Offline{records: []record{
		{packet: store.Packet{Proto: store.ProtoTCP, Time: at, Length: 90}, size: 60, signals: frameSignals{syn: true, fin: true}},
		{packet: store.Packet{Proto: store.ProtoTCP, Time: at.Add(time.Second), Length: 60}, size: 60, signals: frameSignals{syn: true, ack: true, reset: true}},
		{packet: store.Packet{Proto: store.ProtoUDP, Length: 55}, size: 55, signals: frameSignals{dns: queryDNS}},
		{packet: store.Packet{Proto: store.ProtoUDP, Time: at.Add(-time.Hour), Length: 80}, size: 70, signals: frameSignals{dns: missingDNS, truncated: true}},
		{packet: store.Packet{Proto: store.ProtoUDP, Time: at.Add(time.Hour), Length: 80}, size: 80, signals: frameSignals{dns: failureDNS}},
		{packet: store.Packet{Proto: store.ProtoUDP, Length: 80}, size: 80, signals: frameSignals{dns: otherErrorDNS}},
	}}
	for _, tc := range []struct {
		name  string
		count int
	}{
		{"empty", 0}, {"single", 1}, {"uneven", 65537}, {"large", 262147},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			indices := make([]int, tc.count)
			want := Summary{Protocols: make(map[store.Proto]TrafficTotals)}
			for i := range indices {
				index := i % file.Len()
				indices[i] = index
				want.Observe(file.Metadata(index), file.CapturedLength(index))
			}
			want.Signals = file.Diagnostics(indices)
			if got := file.Summary(indices); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v want %+v", got, want)
			}
		})
	}
}

// TestSummaryWorkers verifies threshold boundaries independently of the result.
func TestSummaryWorkers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		records, want int
	}{
		{"empty", 0, 1}, {"small", 65535, 1}, {"pair", 65536, 2}, {"three", 131072, 3}, {"four", 196608, 4}, {"capped", 3000000, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := summaryWorkers(tc.records); got != tc.want {
				t.Fatalf("got %d workers, want %d", got, tc.want)
			}
		})
	}
}

// TestSummaryTimeMerge exercises missing, earlier and later timestamp bounds.
func TestSummaryTimeMerge(t *testing.T) {
	t.Parallel()
	at := time.Unix(1700000000, 0).UTC()
	for _, tc := range []struct {
		name                        string
		original, part, first, last time.Time
	}{
		{"untimed part", at, time.Time{}, at, at}, {"untimed original", time.Time{}, at, at, at},
		{"earlier", at, at.Add(-time.Hour), at.Add(-time.Hour), at},
		{"later", at, at.Add(time.Hour), at, at.Add(time.Hour)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var s, part Summary
			s.Observe(store.Packet{Time: tc.original}, 0)
			part.Observe(store.Packet{Time: tc.part}, 0)
			s.merge(part)
			if s.First != tc.first || s.Last != tc.last {
				t.Fatalf("span %v to %v", s.First, s.Last)
			}
		})
	}
}

// TestSummaryExplicitZero checks bounds across worker partitions and missing timestamps.
func TestSummaryExplicitZero(t *testing.T) {
	t.Parallel()
	const count = 1 << 17
	epoch := time.Unix(0, 0).UTC()
	file := Offline{records: []record{{}, {packet: store.Packet{ExplicitTime: true}}, {packet: store.Packet{Time: epoch}}}}
	for _, tc := range []struct {
		name        string
		first, last int
	}{
		{"early partition", 1, 2}, {"late partition", 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			indices := make([]int, count)
			indices[0], indices[count-1] = tc.first, tc.last
			s := file.Summary(indices)
			if s.Missing != count-2 || !s.First.IsZero() || s.Last != epoch || !s.HasTime() {
				t.Fatal(s)
			}
		})
	}
}

// TestSummaryProtocolChanges preserves arbitrary protocol names when earlier groups resume.
func TestSummaryProtocolChanges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		protos []store.Proto
	}{
		{"empty protocol first", []store.Proto{"", store.ProtoTCP, "", store.ProtoUDP}},
		{"custom and other", []store.Proto{"custom", store.ProtoOther, "custom", "custom", store.ProtoUDP}},
		{"alternating", []store.Proto{store.ProtoTCP, store.ProtoUDP}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var file Offline
			all := make([]int, len(tc.protos))
			for i, proto := range tc.protos {
				all[i] = i
				file.appendRecord(record{packet: store.Packet{Proto: proto, Length: 100 + i}, size: 100})
			}
			for _, ids := range [][]int{all, {0, 1, 0, 1}, {1, 0, 0, 1, 0}, {0}, {}} {
				want := Summary{Protocols: make(map[store.Proto]TrafficTotals)}
				for _, i := range ids {
					want.Observe(file.Metadata(i), file.CapturedLength(i))
				}
				if got := file.Summary(ids); !reflect.DeepEqual(got, want) {
					t.Fatalf("selection %v got %+v want %+v", ids, got, want)
				}
			}
		})
	}
}
