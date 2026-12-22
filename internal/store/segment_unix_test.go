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
