//go:build unix

package store

import (
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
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
			defer writer.Close()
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
			defer unix.Close(fd)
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
	a := &Archive{retired: newRetirement(), closeEvicted: (*os.File).Close}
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
			defer stale.Close()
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
			defer inherited.Close()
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
	defer holder.Close()
	if err := pinSegment(holder); err != nil {
		t.Fatal(err)
	}
	other, err := os.Open(holder.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := pinSegment(other); !errors.Is(err, segmentBusy) {
		t.Fatalf("active file: %v", err)
	}
}
