package capture

import (
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// repeatedViews changes the transport port without merging timestamps in the packet records.
func repeatedViews(distinct int) Offline {
	records := make([]record, recordsPerBlock)
	src := netip.MustParseAddr("192.0.2.1")
	dst := netip.MustParseAddr("198.51.100.8")
	for i := range records {
		records[i].packet = store.Packet{
			Time: time.Unix(1, int64(i)), Proto: store.ProtoUDP,
			SrcIP: src, DstIP: dst, SrcPort: testsupport.Uint16(i % distinct),
		}
	}
	return Offline{blocks: []recordBlock{completeBlock(records)}}
}

// TestOfflineViewStorage checks exact view sharing and the first input beyond one byte of IDs.
func TestOfflineViewStorage(t *testing.T) {
	t.Parallel()
	const limit = 256
	for _, tc := range []struct {
		name              string
		distinct, entries int
	}{
		{"one repeated view", 1, 1},
		{"two alternating views", 2, 2},
		{"last byte value", limit, limit},
		{"first overflow", limit + 1, recordsPerBlock},
		{"every row distinct", recordsPerBlock, recordsPerBlock},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file := repeatedViews(tc.distinct)
			if got := len(file.blocks[0].views); got != tc.entries {
				t.Errorf("stored %d views, want %d", got, tc.entries)
			}
			for i := range file.Len() {
				if file.View(i).SrcPort() != testsupport.Uint16(i%tc.distinct) || !file.Metadata(i).Time.Equal(time.Unix(1, int64(i))) {
					t.Fatalf("wrong view or original timestamp at row %d", i)
				}
			}
		})
	}
}

// BenchmarkOfflineViewMatcher applies a fresh filter to a completed block on every iteration.
func BenchmarkOfflineViewMatcher(b *testing.B) {
	const limit = 256
	query := filter.Filter{
		SrcIP: netip.MustParsePrefix("192.0.2.0/24"), DstIP: netip.MustParsePrefix("198.51.100.8/32"),
		Proto: store.ProtoUDP, SrcPort: 1,
	}
	for _, distinct := range []int{2, limit, limit + 1, 4096} {
		file := repeatedViews(distinct)
		for _, mode := range []string{"direct", "shared"} {
			b.Run(fmt.Sprintf("%d/%s", distinct, mode), func(b *testing.B) {
				var want int
				for i := range file.Len() {
					if query.Matches(file.Metadata(i)) {
						want++
					}
				}
				for b.Loop() {
					matches := func(i int) bool { return query.MatchesView(file.View(i)) }
					if mode == "shared" {
						matches = file.ViewMatcher(query.MatchesView)
					}
					var got int
					for i := range file.Len() {
						if matches(i) {
							got++
						}
					}
					if got != want {
						b.Fatalf("matched %d, want %d", got, want)
					}
				}
			})
		}
	}
}

// TestOfflineMatchVisits checks stable row order and predicate costs at each view cardinality.
func TestOfflineMatchVisits(t *testing.T) {
	t.Parallel()
	const (
		classes = 256
		tail    = 7
		end     = 3*recordsPerBlock + tail
	)
	var file Offline
	for i := range end {
		count := 2
		switch i / recordsPerBlock {
		case 1:
			count = classes
		case 2:
			count = classes + 1
		}
		// A class reused in the next block must not inherit the previous block's result.
		port := testsupport.Uint16((i%recordsPerBlock + i/recordsPerBlock) % count)
		file.appendRecord(record{packet: store.Packet{SrcPort: port, Length: count + int(port), Time: time.Unix(0, int64(i))}})
	}
	for _, tc := range []struct {
		name       string
		start, end int
		port       uint16
		calls      int
	}{
		{"even", 0, recordsPerBlock, 0, 2},
		{"last class", recordsPerBlock, 2 * recordsPerBlock, classes - 1, classes},
		{"full block miss", recordsPerBlock, 2 * recordsPerBlock, classes, classes},
		{"dictionary overflow", 2 * recordsPerBlock, 3 * recordsPerBlock, classes, recordsPerBlock},
		{"unsealed", 3 * recordsPerBlock, end, 1, tail},
		{"empty", end, end, 0, 0},
		{"two partial blocks", recordsPerBlock - 3, recordsPerBlock + 5, 1, 2 + classes},
		{"new class after boundary", recordsPerBlock - 1, recordsPerBlock + 7, 4, 2 + classes},
		{"all storage kinds", 1, end - 1, 0, 2 + classes + recordsPerBlock + tail - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got, want []int
			for i := tc.start; i < tc.end; i++ {
				if file.Metadata(i).SrcPort == tc.port {
					want = append(want, i)
				}
			}
			var calls int
			matches := file.ViewMatcher(func(v store.PacketView) bool {
				calls++
				return v.SrcPort() == tc.port
			})
			for i := tc.start; i < tc.end; i++ {
				if matches(i) {
					got = append(got, i)
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("out-of-order selection, got %d rows, want %d", len(got), len(want))
			}
			if calls > tc.calls {
				t.Fatalf("tested %d views, want at most %d", calls, tc.calls)
			}

			type summary struct {
				port  uint16
				bytes int
			}
			var classified int
			classify := ClassifyViews(&file, func(v store.PacketView) summary {
				classified++
				return summary{v.SrcPort(), v.Length()}
			})
			for i := tc.start; i < tc.end; i++ {
				record := file.recordAt(i)
				if got := classify(i); got != (summary{record.packet.SrcPort, record.packet.Length}) {
					t.Fatalf("wrong view classification for %d: %+v", i, got)
				}
			}
			if classified > tc.calls {
				t.Fatalf("classified %d views, want at most %d", classified, tc.calls)
			}
		})
	}
}
