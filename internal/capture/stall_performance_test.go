//go:build performance

package capture

import (
	"testing"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestStorageStallBudget queues the observed 321 ms backlog before starting the writer.
func TestStorageStallBudget(t *testing.T) {
	t.Parallel()
	const rate = 105000
	const stallMillis = 321
	const frames = rate * stallMillis / 1000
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
	if before.Pending != frames || after.Pending != 0 || after.Loss() != nil || written != frames {
		t.Fatalf("stalled %+v drained %+v written %d", before, after, written)
	}
}
