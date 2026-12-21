//go:build performance

package capture

import (
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestStorageStallBudget checks both the original 321 ms stall and a modeled cluster of stalls.
func TestStorageStallBudget(t *testing.T) {
	t.Parallel()
	const rate = 105000
	const stallMillis = 321
	const cluster = 85294
	const allocation = 1152
	const bufferedFrames = (128 << 20) / allocation
	for _, tc := range []struct {
		name            string
		profile         QueueProfile
		payloadDrops    uint64
		frames, dropped int
	}{
		{"321 ms", DefaultQueue, 0, rate * stallMillis / 1000, 0},
		{"clustered stalls", DefaultQueue, 0, cluster, 35294},
		{"buffered clustered stalls", BufferedQueue, 0, cluster, 0},
		{"buffered first payload overflow", BufferedQueue, 1, bufferedFrames + 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frames := tc.frames
			const frameBytes = 1078
			ring := store.NewRing(1, 0)
			written := 0
			write := func(batch []store.Packet) (uint64, error) {
				for _, packet := range batch {
					if packet.Length != written {
						t.Errorf("record %d out of sequence at %d", packet.Length, written)
					}
					written++
				}
				return 0, nil
			}
			var p *Pipeline
			if tc.profile == DefaultQueue {
				p = NewPipeline(ring, write)
			} else {
				p = new(ArchiveGaps).Pipeline(ring, write, tc.profile)
			}
			start := time.Unix(0, 0)
			const interval = time.Second / rate
			for i := range frames + 1 {
				p.accept(store.Packet{Time: start.Add(time.Duration(i) * interval), Length: i, Raw: make([]byte, frameBytes, allocation)})
			}
			before := p.Progress()
			const lookback = 75000
			if frames >= lookback {
				target := frames - lookback
				stamp := start.Add(time.Duration(target) * interval)
				rows := p.Preview(nil, stamp, stamp)
				if len(rows) != 1 || rows[0].Length != target {
					t.Fatalf("pending rewind to %d returned %d rows or the wrong frame", target, len(rows))
				}
			}
			input := make(chan store.Packet)
			close(input)
			p.Run(input)
			after := p.Progress()
			accepted := frames - tc.dropped
			if before.PeakPayloadBytes != accepted*allocation || before.PeakPending != accepted || after.payloadDrops != tc.payloadDrops || p.pendingBytes != 0 {
				t.Fatalf("stalled %+v drained %+v remaining bytes %d", before, after, p.pendingBytes)
			}
			if before.Pending != accepted || after.Pending != 0 || after.Dropped != uint64(tc.dropped) || after.Failed != 0 || (after.Loss() != nil) != (tc.dropped != 0) || written != accepted {
				t.Fatalf("stalled %+v drained %+v written %d", before, after, written)
			}
		})
	}
}
