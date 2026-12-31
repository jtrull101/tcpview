package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
	"golang.org/x/sys/unix"
)

// BenchmarkRetentionNotifications measures the common no-event path between rotations.
func BenchmarkRetentionNotifications(b *testing.B) {
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		b.Fatal(err)
	}
	listing := directoryListing{events: os.NewFile(uintptr(fd), "empty event queue")}
	defer testsupport.Cleanup(b, listing.close)
	b.ReportAllocs()
	for b.Loop() {
		if !listing.unchanged() {
			b.Fatal("idle notification descriptor invalidated the listing")
		}
	}
}

// TestNotificationBatches requires every new event to invalidate once, even after buffer reuse.
func TestNotificationBatches(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	listing := directoryListing{events: os.NewFile(uintptr(fd), "notification batches")}
	defer testsupport.Cleanup(t, listing.close)
	if _, err := unix.InotifyAddWatch(fd, dir, unix.IN_CREATE); err != nil {
		t.Fatal(err)
	}
	for batch, count := range []int{32, 1, 16} {
		if !listing.unchanged() {
			t.Fatalf("batch %d retained old events", batch)
		}
		for i := range count {
			name := fmt.Sprintf("%d-%d.tv1", batch, i)
			if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if listing.unchanged() {
			t.Fatalf("missed batch %d", batch)
		}
	}
	if !listing.unchanged() {
		t.Fatal("last event batch was not drained")
	}
}

// TestStableRetentionListing observes directory reads independently of the writer.
func TestStableRetentionListing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	checkIdle := func() {
		t.Helper()
		if _, err := a.TotalBytes(); err != nil {
			t.Fatal(err)
		}
		if a.listing.root != nil || a.listing.events != nil || a.listing.cached != nil {
			t.Fatal("idle writer retained directory resources")
		}
		// Detect accidental use even where the filesystem cannot arm an inotify watch.
		a.listing.cached = []string{"unused"}
		if _, err := a.TotalBytes(); err != nil || len(a.listing.cached) != 1 {
			t.Fatalf("idle writer accessed listing cache: %v", err)
		}
		a.listing.cached = nil
	}
	checkIdle()
	if err := a.Write(archivePacket(time.Unix(42, 0), "first")); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, func() error { return unix.Close(fd) })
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
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	checkIdle()
}

// TestRetentionListingReplacement forces an identity change without moving the watched inode.
func TestRetentionListingReplacement(t *testing.T) {
	t.Parallel()
	first, second := retentionDirectory(t, 1), retentionDirectory(t, 2)
	var l directoryListing
	defer testsupport.Cleanup(t, l.close)
	check := func(dir string, count int) {
		t.Helper()
		names, err := listingNames(&l, dir)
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
			defer testsupport.Cleanup(t, l.close)
			verify := func(t *testing.T) {
				t.Helper()
				names, err := listingNames(&l, dir)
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
					} else if _, err := unix.InotifyRmWatch(fd, testsupport.Uint32(wd)); err != nil {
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
				names, err := listingNames(&l, dir)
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
	defer testsupport.Cleanup(t, l.close)
	if _, err := listingNames(&l, dir); err != nil {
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
	names, err := listingNames(&l, dir)
	if err != nil || len(names) != burst+1 {
		t.Fatalf("after burst: %d names, %v", len(names), err)
	}
	if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
		t.Fatal(err)
	}
	names, err = listingNames(&l, dir)
	if err != nil || len(names) != burst {
		t.Fatalf("after removal: %d names, %v", len(names), err)
	}
}

// TestRetentionUnsupportedFilesystem verifies that procfs never supplies a reusable listing.
func TestRetentionUnsupportedFilesystem(t *testing.T) {
	t.Parallel()
	var l directoryListing
	defer testsupport.Cleanup(t, l.close)
	if _, err := listingNames(&l, "/proc/self"); err != nil {
		t.Fatal(err)
	}
	if l.events != nil || l.root != nil || l.cached != nil {
		t.Fatal("cached a virtual directory")
	}
}

// TestWriterRetentionMetadata checks that only snapshots retain file identities.
func TestWriterRetentionMetadata(t *testing.T) {
	t.Parallel()
	for _, count := range []int{1, 32, 1024} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, count)
			names, err := archiveNames(dir)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, names[0])
			if err := os.Symlink(path, filepath.Join(dir, "tcpview-alias.tv1")); err != nil {
				t.Fatal(err)
			}
			writer, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			for _, size := range []int64{0, 1024, 7} {
				if err := os.Truncate(path, size); err != nil {
					t.Fatal(err)
				}
				files, err := writer.listFilesLocked(writer.retention[:])
				if err != nil || len(files) != count {
					t.Fatalf("got %d files, want %d: %v", len(files), count, err)
				}
				if files[0].path != path || files[0].size != size || files[0].info != nil {
					t.Fatalf("unexpected writer metadata for size %d: %+v", size, files[0])
				}
				snapshot, err := writer.listFilesLocked(nil)
				if err != nil || len(snapshot) != count || snapshot[0].info == nil || snapshot[0].info.Size() != size {
					t.Fatalf("incomplete snapshot for size %d: %v", size, err)
				}
			}
		})
	}
}

// TestWriterRetentionFaults exercises directory replacement between enumeration and lookup.
func TestWriterRetentionFaults(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		replace bool
		want    error
	}{
		{"missing", false, os.ErrNotExist},
		{"regular file", true, unix.ENOTDIR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, 1)
			names, err := archiveNames(dir)
			if err != nil {
				t.Fatal(err)
			}
			moved := filepath.Join(t.TempDir(), "moved")
			rename := func(from, to string) {
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() {
					rename(dir, moved)
					if tc.replace {
						if err := os.WriteFile(dir, nil, 0600); err != nil {
							t.Fatal(err)
						}
					}
				},
				Remediate: func() {
					if tc.replace {
						rename(dir, filepath.Join(moved, "replacement"))
					}
					rename(moved, dir)
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				if _, err := inspectListedNames(dir, nil, nil); !errors.Is(err, tc.want) {
					t.Fatalf("got %v want %v", err, tc.want)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				files, err := inspectListedNames(dir, append(names, "tcpview-gone.tv1"), nil)
				if err != nil || len(files) != 1 || files[0].name != names[0] {
					t.Fatalf("recovered %v: %v", files, err)
				}
			}}}.Build()
			run(t)
		})
	}
}

// TestRetentionBasenames checks the boundary between cached names and the open directory.
func TestRetentionBasenames(t *testing.T) {
	t.Parallel()
	const regular = "tcpview-one.tv1"
	for _, tc := range []struct {
		name  string
		entry string
		want  error
	}{
		{"empty", "", os.ErrInvalid},
		{"current", ".", os.ErrInvalid},
		{"parent", "..", os.ErrInvalid},
		{"absolute", "/" + regular, os.ErrInvalid},
		{"nested", "sub/" + regular, os.ErrInvalid},
		{"alias", "./" + regular, os.ErrInvalid},
		{"escape", "../" + regular, os.ErrInvalid},
		{"leading zero", "\x00" + regular, os.ErrInvalid},
		{"embedded zero", "tcpview-\x00one.tv1", os.ErrInvalid},
		{"zero byte", regular + "\x00", os.ErrInvalid},
		{"too long", strings.Repeat("a", 256), unix.ENAMETOOLONG},
		{"single name", regular, nil},
		{"literal backslash", "tcpview-dir\\name.tv1", nil},
		{"raw byte", "tcpview-\xff.tv1", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			check := func(name string) {
				t.Helper()
				const payload = "sample"
				root, err := os.OpenRoot(dir)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, root.Close)
				if err := root.WriteFile(name, []byte(payload), 0600); err != nil {
					t.Fatal(err)
				}
				files, err := inspectListedNames(dir, []string{name}, nil)
				if err != nil || len(files) != 1 || files[0].name != name || files[0].size != int64(len(payload)) || files[0].info != nil {
					t.Fatalf("retention size for %q: %+v, %v", name, files, err)
				}
			}
			if tc.want == nil {
				check(tc.entry)
				return
			}
			check(regular)
			files, err := inspectListedNames(dir, []string{regular, tc.entry}, nil)
			var pathErr *os.PathError
			if !errors.As(err, &pathErr) {
				t.Fatalf("invalid retention name %q produced %d entries and %q, want a path error", tc.entry, len(files), err)
			}
			if files != nil || !errors.Is(err, tc.want) || pathErr.Path != tc.entry || pathErr.Op != "fstatat" {
				t.Fatalf("invalid retention name %q produced %d entries and %q (%T), want %q (%T)", tc.entry, len(files), err, pathErr.Err, tc.want, tc.want)
			}
			check(regular)
		})
	}
}

// TestRetentionDescriptor distinguishes a bad directory handle from an evicted file.
func TestRetentionDescriptor(t *testing.T) {
	t.Parallel()
	const invalidDescriptor = -1
	const name = "tcpview-missing.tv1"
	_, regular, err := retentionEntry(invalidDescriptor, name)
	var pathErr *os.PathError
	if regular || !errors.Is(err, unix.EBADF) || !errors.As(err, &pathErr) || pathErr.Path != name {
		t.Fatalf("bad directory descriptor reported regular=%t, err=%v", regular, err)
	}
}

// openTestScan pins a fixture without requiring a live writer.
func openTestScan(dir string) (directoryScan, error) {
	root, err := OpenCaptureRoot(dir)
	if err != nil {
		return directoryScan{}, err
	}
	return openDirectoryScan(dir, root)
}

// listingNames supplies a new directory cursor to each cache lookup.
func listingNames(l *directoryListing, dir string) (names []string, err error) {
	scan, err := openTestScan(dir)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, scan.close()) }()
	return l.names(scan.cursor)
}

// inspectListedNames checks an explicit set of entries against a fresh directory.
func inspectListedNames(dir string, names []string, scratch []archiveFileInfo) (_ []archiveFileInfo, err error) {
	scan, err := openTestScan(dir)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, scan.close()) }()
	return scan.inspectRetention(names, scratch)
}
