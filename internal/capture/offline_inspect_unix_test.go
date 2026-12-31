//go:build unix

package capture

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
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
			info, err := InspectInput(path)
			if !tc.local {
				if err == nil || info != nil {
					t.Fatalf("inspection followed an escaped target: %v, %v", info, err)
				}
				if f, err := OpenOffline(path); err == nil {
					testsupport.Cleanup(t, f.Close)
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
			defer testsupport.Cleanup(t, f.Close)
			checkOfflineExport(t, f, []int{0, 1})
		})
	}
}

// TestOfflineParentTraversal leaves resolution of a parent step to the filesystem.
func TestOfflineParentTraversal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		linked bool
	}{
		{"missing directory", false},
		{"symlink to nested directory", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "capture"), replacementFixture(t, "pcap", 96), 0600); err != nil {
				t.Fatal(err)
			}
			parent := filepath.Join(dir, "parent")
			// Join would collapse the very component under test.
			path := parent + "/../capture"
			const captured = 64
			if tc.linked {
				child := filepath.Join(dir, "other", "child")
				if err := os.MkdirAll(child, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(child, parent); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "other", "capture"), replacementFixture(t, "pcapng", captured), 0600); err != nil {
					t.Fatal(err)
				}
			}
			f, err := OpenOffline(path)
			if f != nil {
				defer testsupport.Cleanup(t, f.Close)
			}
			if !tc.linked {
				if f != nil || !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("missing ancestor resolved to another capture: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			p, err := f.Packet(0)
			if err != nil || len(p.Raw) != captured {
				t.Fatalf("resolved wrong parent: got %d bytes and %v", len(p.Raw), err)
			}
		})
	}
}
