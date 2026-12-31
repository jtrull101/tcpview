package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestCaptureDirectoryPath rejects empty leaves and directory references before opening a child.
func TestCaptureDirectoryPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(dir)), []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, path string }{
		{"empty input", ""},
		{"trailing separator", dir + string(filepath.Separator)},
		{"current directory", "."},
		{"parent directory", ".."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, err := OpenCaptureFile(tc.path)
			if f != nil {
				testsupport.Cleanup(t, f.Close)
				t.Fatalf("opened a directory path as a file: %q", tc.path)
			}
			var detail *os.PathError
			if !errors.Is(err, os.ErrInvalid) || !errors.As(err, &detail) || detail.Path != tc.path {
				t.Fatalf("expected invalid path %q, got %v", tc.path, err)
			}
		})
	}
}

// TestArchiveSegmentPath checks scan keys without consulting the filesystem.
func TestArchiveSegmentPath(t *testing.T) {
	t.Parallel()
	const name = "tcpview-example.tv1"
	for _, tc := range []struct{ label, dir, prefix string }{
		{"working directory", ".", ""},
		{"current component", "captures/.", "captures/"},
		{"dots inside a directory name", "captures..old/.", "captures..old/"},
		{"parent through symlink", "link/../captures", "link/../captures/"},
		{"trailing separator", "link/../captures/", "link/../captures/"},
		{"ends in parent", "link/..", "link/../"},
		{"repeated separators", "link//..//captures//", "link//..//captures//"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			dir := filepath.FromSlash(tc.dir)
			files, err := inspectCandidates(dir, []string{name}, nil, func(_, _ string) (archiveFileInfo, bool, error) {
				return archiveFileInfo{}, true, nil
			})
			if err != nil || len(files) != 1 || files[0].path != filepath.FromSlash(tc.prefix+name) {
				t.Fatalf("directory %q returned %v: %v", dir, files, err)
			}
		})
	}
}

// TestSplitCapturePath retains each parent component until the OS resolves it.
func TestSplitCapturePath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, path, parent string }{
		{"bare name", "trace", "."},
		{"relative", "./trace", "./"},
		{"parent through symlink", "alias/../trace", "alias/../"},
		{"repeated separators", "one//two/trace", "one//two/"},
		{"root", "/trace", "/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, name, err := SplitCapturePath(filepath.FromSlash(tc.path))
			if err != nil || dir != filepath.FromSlash(tc.parent) || name != "trace" {
				t.Fatalf("split %q into %q and %q: %v", tc.path, dir, name, err)
			}
		})
	}
}
