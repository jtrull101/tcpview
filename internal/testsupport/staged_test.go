package testsupport

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestStagedPath requires a real file lookup and recovers the original fixture after a rename.
func TestStagedPath(t *testing.T) {
	t.Parallel()
	const name = "staged command"
	const moved = "not ready"
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer Cleanup(t, dir.Close)
	if err := dir.WriteFile(name, []byte("staged"), 0600); err != nil {
		t.Fatal(err)
	}
	original, err := dir.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir.Name(), name)
	rename := func(before, after string) func() {
		return func() {
			if err := dir.Rename(before, after); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := chaos.Builder{
		Name:   "staged executable temporarily unavailable",
		Faults: []chaos.Fault{{Inject: rename(name, moved), Remediate: rename(moved, name)}},
		During: []func(*testing.T){func(t *testing.T) {
			if resolved, err := StagedPath(path); resolved != "" || !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("resolved missing file %q: %v", resolved, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			got, err := StagedPath(path)
			if err != nil || !filepath.IsAbs(got) {
				t.Fatalf("expected absolute path to restored file, got %q: %v", got, err)
			}
			info, err := os.Stat(got)
			if err != nil || !os.SameFile(original, info) {
				t.Fatalf("resolved a different file %q: %v", got, err)
			}
		}},
	}.Build()
	run(t)
}
