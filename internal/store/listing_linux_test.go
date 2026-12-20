package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
	"golang.org/x/sys/unix"
)

// TestStableRetentionListing observes directory reads independently of the writer.
func TestStableRetentionListing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.Write(archivePacket(time.Unix(42, 0), "first")); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if _, err := unix.InotifyAddWatch(fd, dir, unix.IN_ACCESS|unix.IN_ONLYDIR); err != nil {
		t.Fatal(err)
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err != nil {
		t.Fatal(err)
	}
	fallback := fs.Type != unix.EXT4_SUPER_MAGIC && fs.Type != unix.TMPFS_MAGIC
	var event [4096]byte
	check := func(extra int64, scan bool) {
		t.Helper()
		size, err := a.TotalBytes()
		if err != nil || size != a.curBytes+extra {
			t.Fatalf("size=%d extra=%d err=%v", size, extra, err)
		}
		n, err := unix.Read(fd, event[:])
		if scan && (err != nil || n <= 0) || !scan && !errors.Is(err, unix.EAGAIN) {
			t.Fatalf("directory scan want %t got %d bytes %v", scan, n, err)
		}
	}
	check(0, fallback)
	path := filepath.Join(dir, "tcpview-external.tv1")
	if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	check(3, true)
	if err := os.Truncate(path, 99); err != nil {
		t.Fatal(err)
	}
	check(99, fallback)
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	check(0, true)
	check(0, fallback)
}

// TestRetentionListingReplacement forces an identity change without moving the watched inode.
func TestRetentionListingReplacement(t *testing.T) {
	t.Parallel()
	first, second := retentionDirectory(t, 1), retentionDirectory(t, 2)
	var l directoryListing
	defer l.close()
	check := func(dir string, count int) {
		t.Helper()
		names, err := l.names(dir)
		if err != nil || len(names) != count {
			t.Fatalf("names %v want %d: %v", names, count, err)
		}
	}
	check(first, 1)
	check(second, 2)
	check(first, 1)
	if err := l.close(); err != nil {
		t.Fatal(err)
	}
	if l.events != nil || l.cached != nil || l.root != nil {
		t.Fatal("listing survived close")
	}
	check(second, 2)
}

// TestRetentionListingFaults checks invalidation after notification loss and fallback on descriptor errors.
func TestRetentionListingFaults(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		closeFD bool
	}{{"watch removed", false}, {"descriptor closed", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, 1)
			var l directoryListing
			defer l.close()
			verify := func(t *testing.T) {
				t.Helper()
				names, err := l.names(dir)
				if err != nil || len(names) != 1 {
					t.Fatalf("listing %v: %v", names, err)
				}
			}
			verify(t)
			if l.events == nil {
				// Unsupported filesystems must always enumerate.
				if l.root != nil || l.cached != nil {
					t.Fatal("cache without a watch")
				}
				verify(t)
				return
			}
			fd := int(l.events.Fd())
			wd, err := unix.InotifyAddWatch(fd, dir, unix.IN_MASK_ADD|unix.IN_CREATE)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "tcpview-added.jsonl")
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() {
					if tc.closeFD {
						if err := l.events.Close(); err != nil {
							t.Fatal(err)
						}
					} else if _, err := unix.InotifyRmWatch(fd, uint32(wd)); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, nil, 0600); err != nil {
						t.Fatal(err)
					}
				}, Remediate: func() {
					if err := os.Rename(path, path+".bak"); err != nil {
						t.Fatal(err)
					}
					if tc.closeFD {
						if err := l.close(); !errors.Is(err, os.ErrClosed) {
							t.Fatalf("lost close error %v", err)
						}
					}
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				names, err := l.names(dir)
				if err != nil || len(names) != 2 {
					t.Fatalf("fault listing %v: %v", names, err)
				}
			}}, After: []func(*testing.T){verify}}.Build()
			run(t)
		})
	}
}

// TestRetentionEventBurst requires a complete scan even when one read cannot drain all events.
func TestRetentionEventBurst(t *testing.T) {
	t.Parallel()
	dir := retentionDirectory(t, 1)
	var l directoryListing
	defer l.close()
	if _, err := l.names(dir); err != nil {
		t.Fatal(err)
	}
	const burst = 256
	for range burst {
		f, err := os.CreateTemp(dir, "tcpview-*.tv1")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	names, err := l.names(dir)
	if err != nil || len(names) != burst+1 {
		t.Fatalf("after burst: %d names, %v", len(names), err)
	}
	if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
		t.Fatal(err)
	}
	names, err = l.names(dir)
	if err != nil || len(names) != burst {
		t.Fatalf("after removal: %d names, %v", len(names), err)
	}
}

// TestRetentionUnsupportedFilesystem verifies that procfs never supplies a reusable listing.
func TestRetentionUnsupportedFilesystem(t *testing.T) {
	t.Parallel()
	var l directoryListing
	defer l.close()
	if _, err := l.names("/proc/self"); err != nil {
		t.Fatal(err)
	}
	if l.events != nil || l.root != nil || l.cached != nil {
		t.Fatal("cached a virtual directory")
	}
}
