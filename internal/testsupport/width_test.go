package testsupport

import (
	"math"
	"testing"
)

// TestFixtureWidths accepts both endpoints and detects silent narrowing or sign changes in fixture builders.
func TestFixtureWidths(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		limit  int
		encode func(int) uint64
	}{
		{"byte", math.MaxUint8, func(n int) uint64 { return uint64(Uint8(n)) }},
		{"short", math.MaxUint16, func(n int) uint64 { return uint64(Uint16(n)) }},
		{"word", int(min(int64(math.MaxUint32), int64(math.MaxInt))), func(n int) uint64 { return uint64(Uint32(n)) }},
		{"count", math.MaxInt, Count},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, n := range []int{0, 1, tc.limit - 1, tc.limit} {
				if n < 0 || tc.encode(n) != uint64(n) {
					t.Fatalf("wrong value for %d", n)
				}
			}
			reject := func(n int) {
				t.Helper()
				defer func() {
					if recover() == nil {
						t.Fatalf("accepted invalid fixture value %d", n)
					}
				}()
				tc.encode(n)
			}
			reject(-1)
			reject(math.MinInt)
			if tc.limit < math.MaxInt {
				reject(tc.limit + 1)
				reject(math.MaxInt)
			}
		})
	}
}
