//go:build unix

package store

import (
	"errors"
	"os"
	"testing"
)

// TestSegmentPinRace models eviction between opening the file and acquiring the writer lock.
func TestSegmentPinRace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		replace bool
	}{
		{"unlinked", false}, {"replaced", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, err := os.CreateTemp(t.TempDir(), "segment")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := f.Close(); err != nil {
					t.Error(err)
				}
			})
			if err := evictSegment(f.Name()); err != nil {
				t.Fatal(err)
			}
			if tc.replace {
				if err := os.WriteFile(f.Name(), []byte("other writer"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := pinSegment(f); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("pinned stale file: %v", err)
			}
		})
	}
}
