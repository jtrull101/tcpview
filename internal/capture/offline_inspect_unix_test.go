//go:build unix

package capture

import (
	"os"
	"path/filepath"
	"testing"
)

// TestOfflineInspection requires the same directory boundary for metadata and capture data.
func TestOfflineInspection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, target string
		local        bool
	}{
		{"sibling", "capture", true},
		{"outside parent", "../capture", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "input")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, tc.target)
			if err := os.WriteFile(target, replacementFixture(t, "pcap", 64), 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "alias")
			if err := os.Symlink(tc.target, path); err != nil {
				t.Fatal(err)
			}
			info, err := inspectOffline(path)
			if !tc.local {
				if err == nil || info != nil {
					t.Fatalf("inspection followed an escaped target: %v, %v", info, err)
				}
				if f, err := OpenOffline(path); err == nil {
					f.Close()
					t.Fatal("indexed an escaped target")
				}
				return
			}
			expected, statErr := os.Stat(target)
			if err != nil || statErr != nil || !os.SameFile(info, expected) {
				t.Fatalf("inspection lost the local target: %v, %v", err, statErr)
			}
			f, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			checkOfflineExport(t, f, []int{0, 1})
		})
	}
}
