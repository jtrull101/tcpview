//go:build !linux

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestHDDUnsupported rejects Linux-only scheduling before creating any files.
func TestHDDUnsupported(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "history")
	if _, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true, HDD: true}); err == nil {
		t.Fatal("accepted HDD writeback")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
