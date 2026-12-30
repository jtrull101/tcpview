package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
	"golang.org/x/sys/unix"
)

// TestStableRetentionOpens counts the two writer checks separately from enumeration and cursor setup.
func TestStableRetentionOpens(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			const when = 42
			p := archivePacket(time.Unix(when, 0), "stable")
			if err := writer.Write(p); err != nil {
				t.Fatal(err)
			}
			primeRetentionWatch(t, writer)
			const want = 2
			fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, func() error { return unix.Close(fd) })
			// A close separates the two sequential opens used for verification.
			if _, err := unix.InotifyAddWatch(fd, dir, unix.IN_OPEN|unix.IN_CLOSE_NOWRITE|unix.IN_ONLYDIR); err != nil {
				t.Fatal(err)
			}
			if err := writer.Write(p); err != nil {
				t.Fatal(err)
			}
			const pair = 2 * unix.SizeofInotifyEvent
			var events [notificationBytes]byte
			if n, err := unix.Read(fd, events[:]); err != nil || n != want*pair {
				t.Fatalf("stable batch used %d directory events, want %d: %v", n/unix.SizeofInotifyEvent, want*2, err)
			}
			if writer.Acknowledged() != 2 {
				t.Fatal("lost a validated batch")
			}
		})
	}
}

// TestStableRetentionRefresh checks current sizes and that draining a name change forces a fresh scan.
func TestStableRetentionRefresh(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	if err := writer.Write(archivePacket(time.Unix(1, 0), "active")); err != nil {
		t.Fatal(err)
	}
	const extra = "tcpview-neighbor.tv1"
	check := func(want int64) {
		t.Helper()
		files, err := writer.listFilesLocked(writer.retention)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.name == extra {
				if want == 0 || f.size != want || f.info != nil {
					t.Fatalf("neighbor size %d, want %d, info %v", f.size, want, f.info)
				}
				return
			}
		}
		if want != 0 {
			t.Fatalf("missed neighbor of size %d", want)
		}
	}
	primeRetentionWatch(t, writer)
	check(0)
	const data = "first"
	if err := root.WriteFile(extra, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	check(int64(len(data)))
	primeRetentionWatch(t, writer)
	f, err := root.OpenFile(extra, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	const resized = 1 << 20
	if err := errors.Join(f.Truncate(resized), f.Close()); err != nil {
		t.Fatal(err)
	}
	check(resized)
	if err := root.Rename(extra, extra+".old"); err != nil {
		t.Fatal(err)
	}
	check(0)
}

// primeRetentionWatch provides a real notification stream even on CI mounts outside the cache allowlist.
func primeRetentionWatch(t *testing.T, a *Archive) {
	t.Helper()
	if a.listing.root != nil {
		return
	}
	if err := a.listing.close(); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	a.listing.events = os.NewFile(uintptr(fd), "stable retention watch")
	const changes = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVE | unix.IN_MOVE_SELF | unix.IN_ONLYDIR
	if _, err := unix.InotifyAddWatch(fd, a.opts.Dir, changes); err != nil {
		t.Fatal(err)
	}
	a.listing.cached, err = archiveNames(a.opts.Dir)
	if err != nil {
		t.Fatal(err)
	}
	a.listing.root = a.directoryInfo
}

// TestPinnedRetentionRecovery makes the configured path disappear or point to a different directory without notifying the watch.
func TestPinnedRetentionRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		missing bool
	}{
		{"missing", true},
		{"different directory", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			other := t.TempDir()
			if tc.missing {
				other = filepath.Join(other, "absent")
			}
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			if err := writer.Write(archivePacket(time.Unix(1, 0), "original")); err != nil {
				t.Fatal(err)
			}
			primeRetentionWatch(t, writer)
			check := func(t *testing.T) {
				t.Helper()
				files, hit, err := writer.cachedRetention(writer.retention)
				if !hit || err != nil || len(files) != 1 || files[0].path != writer.curPath || files[0].size != writer.curBytes {
					t.Fatalf("expected current segment in pinned directory, hit %t files %v err %v", hit, files, err)
				}
			}
			check(t)
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { writer.opts.Dir = other },
					Remediate: func() { writer.opts.Dir = dir },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					if files, hit, err := writer.cachedRetention(writer.retention); hit || files != nil || err != nil {
						t.Fatalf("trusted detached name, hit %t files %v err %v", hit, files, err)
					}
					if files, err := writer.listFilesLocked(writer.retention); err == nil || files != nil {
						t.Fatalf("detached listing returned %v, %v", files, err)
					}
				}},
				After: []func(*testing.T){check},
			}.Build()
			run(t)
		})
	}
}

// TestWriterParentFields swaps one component of the directory identity before the first write and after a flush.
func TestWriterParentFields(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		active bool
		change func(*syscall.Stat_t)
	}{
		{"idle directory, wrong device", false, func(s *syscall.Stat_t) { s.Dev ^= 1 }},
		{"idle directory, wrong inode", false, func(s *syscall.Stat_t) { s.Ino ^= 1 }},
		{"active directory, wrong device", true, func(s *syscall.Stat_t) { s.Dev ^= 1 }},
		{"active directory, wrong inode", true, func(s *syscall.Stat_t) { s.Ino ^= 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			if tc.active {
				if err := a.Write(archivePacket(time.Unix(1, 0), "first")); err != nil {
					t.Fatal(err)
				}
			}
			original := a.directoryInfo
			other, err := a.directory.Stat()
			if err != nil {
				t.Fatal(err)
			}
			// Stat returns a private copy of the handle's metadata. Never change the filesystem.
			tc.change(other.Sys().(*syscall.Stat_t))
			check := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { a.directoryInfo = other },
					Remediate: func() { a.directoryInfo = original },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					// Rotation and retention check the parent again. Catch a missed check before either can reject the batch.
					if err := a.verifyWriter(); !errors.Is(err, os.ErrInvalid) {
						t.Fatalf("unverified directory accepted before append: %v", err)
					}
					before, size := a.Acknowledged(), a.curBytes
					err := a.Write(archivePacket(time.Unix(2, 0), "rejected"))
					var failure *os.PathError
					if !errors.Is(err, os.ErrInvalid) || !errors.As(err, &failure) || failure.Op != "verify archive directory" || failure.Path != a.opts.Dir || a.Acknowledged() != before || a.curBytes != size {
						t.Fatalf("unverified directory accepted or wrong error: %v", err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if err := a.Write(archivePacket(time.Unix(3, 0), "recovered")); err != nil {
						t.Fatalf("restored writer: %v", err)
					}
				}},
			}.Build()
			check(t)
		})
	}
}

// TestWriterDirectoryType keeps an alias to the same directory usable and rejects a replacement before opening it.
func TestWriterDirectoryType(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	const alias, target, spare, backup = "current", "records", "regular", "prior"
	if err := root.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(spare, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a, err := NewArchive(ArchiveOptions{Dir: filepath.Join(base, alias), Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	packet := archivePacket(time.Unix(1, 0), "through alias")
	if err := a.Write(packet); err != nil {
		t.Fatal(err)
	}
	rename := func(from, to string) {
		t.Helper()
		if err := root.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	run := chaos.Builder{
		Name: "directory replaced by a regular file",
		Faults: []chaos.Fault{{
			Inject:    func() { rename(alias, backup); rename(spare, alias) },
			Remediate: func() { rename(alias, spare); rename(backup, alias) },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			err := a.Write(packet)
			var failure *os.PathError
			if !errors.Is(err, unix.ENOTDIR) || !errors.As(err, &failure) || failure.Op != "open" || a.Acknowledged() != 1 {
				t.Fatalf("wrong directory type reached inspection: %v", err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if err := a.Write(packet); err != nil || a.Acknowledged() != 2 {
				t.Fatalf("writer did not recover through its alias: %v", err)
			}
		}},
	}.Build()
	run(t)
}

// BenchmarkRetentionIdentity measures one verification of a writer with an active segment.
func BenchmarkRetentionIdentity(b *testing.B) {
	writer, err := NewArchive(ArchiveOptions{Dir: b.TempDir(), Binary: true})
	if err != nil {
		b.Fatal(err)
	}
	defer testsupport.Cleanup(b, writer.Close)
	if err := writer.Write(archivePacket(time.Unix(2, 0), "verify")); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := writer.verifyWriter(); err != nil {
			b.Fatal(err)
		}
	}
}

// TestWriterDirectoryOpen delivers interruptions before success or a permanent open error.
func TestWriterDirectoryOpen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		interrupts int
		fail       error
	}{
		{"immediate success", 0, nil},
		{"two signals then success", 2, nil},
		{"one signal then denied", 1, unix.EACCES},
		{"out of descriptors", 0, unix.EMFILE},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			attempts := 0
			fd, err := openWriterDirectory(dir, func(name string, flags int, mode uint32) (int, error) {
				attempts++
				if attempts > tc.interrupts+1 || name != dir || mode != 0 || flags != unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_RDONLY {
					t.Fatalf("invalid open for %q with %#x, %#o on attempt %d", name, flags, mode, attempts)
				}
				if attempts <= tc.interrupts {
					return -1, unix.EINTR
				}
				if tc.fail != nil {
					return -1, tc.fail
				}
				return unix.Open(name, flags, mode)
			})
			if fd >= 0 {
				defer testsupport.Cleanup(t, func() error { return unix.Close(fd) })
			}
			if attempts != tc.interrupts+1 || !errors.Is(err, tc.fail) || (fd >= 0) != (tc.fail == nil) {
				t.Fatalf("directory result %d, %v after %d opens", fd, err, attempts)
			}
			if err != nil {
				var failure *os.PathError
				if !errors.As(err, &failure) || failure.Path != dir || failure.Op != "open" {
					t.Fatalf("lost open context: %v", err)
				}
			}
		})
	}
}
