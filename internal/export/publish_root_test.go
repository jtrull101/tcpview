//go:build linux || darwin || windows

package export

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestExportReusedDirectory ensures a retired root cannot publish a different file under its former path.
func TestExportReusedDirectory(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	path := filepath.Join(base, "out")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(base, "retired")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	const stage, target, other = "stage", "capture", "unrelated"
	if err := os.WriteFile(filepath.Join(path, stage), []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	if err := renameExclusive(root, stage, target); !errors.Is(err, os.ErrClosed) {
		t.Errorf("retired directory accepted: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(path, stage)); err != nil || string(got) != other {
		t.Errorf("unrelated stage changed: %q %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(path, target)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("unrelated destination created: %v", err)
	}
}
