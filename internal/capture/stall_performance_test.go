//go:build performance

package capture

import (
	"testing"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestStorageStallBudget checks both the original 321 ms stall and a modeled cluster of stalls.
func TestStorageStallBudget(t *testing.T) {
	t.Parallel()
	const rate = 105000
	const stallMillis = 321
	const cluster = 85294
	for _, tc := range []struct {
		name            string
		frames, dropped int
	}{
		{"321 ms", rate * stallMillis / 1000, 0},
		{"clustered stalls", cluster, 35294},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frames := tc.frames
			const frameBytes = 1078
			const allocation = 1152
			ring := store.NewRing(1, 0)
			written := 0
			p := NewPipeline(ring, func(batch []store.Packet) (uint64, error) {
				for _, packet := range batch {
					if packet.Length != written {
						t.Errorf("record %d out of sequence at %d", packet.Length, written)
					}
					written++
				}
				return 0, nil
			})
			for i := range frames + 1 {
				p.accept(store.Packet{Length: i, Raw: make([]byte, frameBytes, allocation)})
			}
			before := p.Progress()
			input := make(chan store.Packet)
			close(input)
			p.Run(input)
			after := p.Progress()
			accepted := frames - tc.dropped
			if before.Pending != accepted || after.Pending != 0 || after.Dropped != uint64(tc.dropped) || after.Failed != 0 || (after.Loss() != nil) != (tc.dropped != 0) || written != accepted {
				t.Fatalf("stalled %+v drained %+v written %d", before, after, written)
			}
		})
	}
}
