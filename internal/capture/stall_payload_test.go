package capture

import "testing"

// stallPayloads gives every arrival disjoint storage, including spare capacity charged by the queue.
// A single allocation keeps the race detector's per-object overhead bounded for large backlogs.
func stallPayloads(count int) func(int) []byte {
	const frameBytes, allocation = 1078, 1152
	buffers := make([][allocation]byte, count)
	return func(i int) []byte { return buffers[i][:frameBytes] }
}

// burstPayloads freezes each distinct synthetic payload within one simulation.
// Each arrival carries its own timestamp and incurs the full queue charge even when the marker repeats.
func burstPayloads() func(int) []byte {
	const frameBytes, markerCount = 1066, 1 << 8
	markers := make([][frameBytes]byte, markerCount)
	for i := range markers {
		markers[i][0] = byte(i)
	}
	return func(i int) []byte { return markers[i%len(markers)][:] }
}

// TestStallPayloads verifies packet ownership, the charged allocation and each repeated marker.
func TestStallPayloads(t *testing.T) {
	t.Parallel()
	const count = 3
	const markers = 256
	for _, tc := range []struct {
		name                       string
		payload                    func() func(int) []byte
		length, capacity, distinct int
	}{
		{"independent allocations", func() func(int) []byte { return stallPayloads(count) }, 1078, 1152, count},
		{"read-only markers", burstPayloads, 1066, 1066, markers},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first, second := tc.payload(), tc.payload()
			owners := make(map[*byte]bool)
			for i := range tc.distinct {
				for _, get := range []func(int) []byte{first, second} {
					raw := get(i)
					if len(raw) != tc.length || cap(raw) != tc.capacity {
						t.Fatalf("payload %d length %d capacity %d", i, len(raw), cap(raw))
					}
					if owners[&raw[0]] || &raw[0] != &get(i)[0] {
						t.Fatalf("payload %d lost ownership", i)
					}
					owners[&raw[0]] = true
					if tc.distinct == markers && (raw[0] != byte(i) || &raw[0] != &get(i + markers)[0]) {
						t.Fatalf("incorrect repeated marker %d", i)
					}
				}
			}
		})
	}
}
