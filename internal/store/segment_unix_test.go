//go:build unix

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// newEvictionWriter uses the same parent identity and retirement accounting as a capture writer.
func newEvictionWriter(t *testing.T, dir string) *Archive {
	t.Helper()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	return a
}

// TestEvictionTarget leaves nonregular replacements intact even if a prior listing selected the name.
func TestEvictionTarget(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"directory", "pipe"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "tcpview-stale.tv1")
			if kind == "pipe" {
				capturePipe(t, path)
			} else if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			a := newEvictionWriter(t, filepath.Dir(path))
			a.closeEvicted = func(file *os.File) error {
				flags, err := unix.FcntlInt(file.Fd(), unix.F_GETFL, 0)
				if err != nil || flags&unix.O_NONBLOCK == 0 {
					t.Errorf("blocking eviction open %#x: %v", flags, err)
				}
				return file.Close()
			}
			if err := errors.Join(a.evictSegment(path), a.Close()); !errors.Is(err, os.ErrInvalid) {
				t.Errorf("evicted %s: %v", kind, err)
			}
			if after, err := os.Lstat(path); err != nil || !os.SameFile(before, after) {
				t.Fatalf("lost %s: %v", kind, err)
			}
		})
	}
}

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

// TestSegmentSharedDescriptor holds the same open file description across rotation or shutdown.
func TestSegmentSharedDescriptor(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"rotate", "close"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			writer, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), MaxFileBytes: 1, MaxTotalBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			at := time.Unix(1700000000, 0)
			if err := writer.Write(archivePacket(at, "before")); err != nil {
				t.Fatal(err)
			}
			path := writer.curPath
			// A fork can retain the description until exec closes inherited descriptors.
			fd, err := unix.Dup(int(writer.cur.Fd()))
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, func() error { return unix.Close(fd) })
			if err := evictSegment(path); !errors.Is(err, segmentBusy) {
				t.Fatalf("active writer lost protection: %v", err)
			}
			if action == "rotate" {
				if err := writer.Write(archivePacket(at.Add(time.Second), "after")); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				if err := evictSegment(path); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("completed segment survived retention: %v", err)
			}
		})
	}
}

// evictSegment waits for all handles so lock tests observe a completed eviction.
func evictSegment(path string) error {
	a, err := NewArchive(ArchiveOptions{Dir: filepath.Dir(path)})
	if err != nil {
		return err
	}
	return errors.Join(a.evictSegment(path), a.Close())
}

// TestEvictionSharedDescriptor simulates a fork retaining the evictor's descriptor past close.
func TestEvictionSharedDescriptor(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"removed", "replaced"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			stale, err := os.CreateTemp(dir, "stale")
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, stale.Close)
			closeFile := a.closeEvicted
			var inherited *os.File
			a.closeEvicted = func(file *os.File) error {
				fd, err := unix.Dup(int(file.Fd()))
				if err == nil {
					inherited = os.NewFile(uintptr(fd), file.Name())
				}
				return errors.Join(err, closeFile(file))
			}
			if err := errors.Join(a.evictSegment(stale.Name()), a.Close()); err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, inherited.Close)
			if name == "replaced" {
				if err := os.WriteFile(stale.Name(), []byte("replacement"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := pinSegment(stale); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stale pin after completed eviction: %v", err)
			}
		})
	}
}

// TestPinBusySegment keeps the busy result when the locked file still owns its path.
func TestPinBusySegment(t *testing.T) {
	t.Parallel()
	holder, err := os.CreateTemp(t.TempDir(), "owned")
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, holder.Close)
	if err := pinSegment(holder); err != nil {
		t.Fatal(err)
	}
	other, err := os.Open(holder.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, other.Close)
	if err := pinSegment(other); !errors.Is(err, segmentBusy) {
		t.Fatalf("active file: %v", err)
	}
}

// TestRetirementRootBinding checks the locked inode and removes only the writer's directory entry.
func TestRetirementRootBinding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		linked bool
	}{{"same inode under another name", true}, {"same size and different inode", false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, 1)
			writer := newEvictionWriter(t, dir)
			const name = "tcpview-000001.jsonl"
			local, other := filepath.Join(dir, name), filepath.Join(t.TempDir(), name)
			if tc.linked {
				if err := os.Link(local, other); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(other, []byte("second"), 0600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(other)
			if err != nil {
				t.Fatal(err)
			}
			err = writer.evictSegment(other)
			if (tc.linked && err != nil) || (!tc.linked && !errors.Is(err, os.ErrInvalid)) {
				t.Errorf("retirement: %v", err)
			}
			if now, err := os.Lstat(other); err != nil || !os.SameFile(before, now) {
				t.Errorf("removed the foreign entry: %v", err)
			}
			if _, err := os.Lstat(local); (tc.linked && !errors.Is(err, os.ErrNotExist)) || (!tc.linked && err != nil) {
				t.Errorf("unexpected status under writer's parent: %v", err)
			}
		})
	}
}
