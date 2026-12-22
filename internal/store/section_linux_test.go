package store

import (
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestArchiveReadAccessTime catches metadata writes caused by reading a recently rotated file.
func TestArchiveReadAccessTime(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			at := time.Unix(42, 0)
			if err := a.Write(archivePacket(at, "committed")); err != nil {
				t.Fatal(err)
			}
			path := a.curPath
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, time.Unix(1, 0), at); err != nil {
				t.Fatal(err)
			}
			var before, after unix.Stat_t
			if err := unix.Stat(path, &before); err != nil {
				t.Fatal(err)
			}
			rows, err := session.Reader(dir).Range(at, at)
			if err != nil || len(rows) != 1 || rows[0].Summary != "committed" {
				t.Fatalf("read %v: %v", rows, err)
			}
			if err := unix.Stat(path, &after); err != nil {
				t.Fatal(err)
			}
			if before.Atim != after.Atim {
				t.Fatalf("read changed atime from %v to %v", before.Atim, after.Atim)
			}
		})
	}
}

// TestArchiveReadAccessTimeFallback verifies the exact open flags and preserves unrelated errors.
func TestArchiveReadAccessTimeFallback(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                string
		first, second, want error
		calls               int
	}{
		{"owned", nil, nil, nil, 1},
		{"other owner", unix.EPERM, nil, nil, 2},
		{"permission revoked", unix.EPERM, unix.EACCES, unix.EACCES, 2},
		{"absent", unix.ENOENT, nil, unix.ENOENT, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const segment = "history.tv1"
			calls := 0
			file := new(os.File)
			got, err := openSectionReadOnly(func(name string, flags int, mode os.FileMode) (*os.File, error) {
				expected, fault := unix.O_NOATIME, tc.first
				if calls > 0 {
					expected, fault = os.O_RDONLY, tc.second
				}
				calls++
				if name != segment || flags != expected || mode != 0 {
					t.Fatalf("unexpected open %s %d %v", name, flags, mode)
				}
				if fault != nil {
					return nil, &os.PathError{Op: "open", Path: name, Err: fault}
				}
				return file, nil
			}, segment)
			if calls != tc.calls || !errors.Is(err, tc.want) || (got == file) != (tc.want == nil) {
				t.Fatalf("calls %d file %p err %v", calls, got, err)
			}
		})
	}
}

// TestArchiveReadAccessTimeCleanup preserves both errors and releases any acquired handle.
func TestArchiveReadAccessTimeCleanup(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		openErr error
	}{{"acquired", nil}, {"open failed", unix.ENOENT}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var file *os.File
			if tc.openErr == nil {
				var err error
				file, err = os.CreateTemp(t.TempDir(), "segment")
				if err != nil {
					t.Fatal(err)
				}
			}
			got, err := finishSectionOpen(file, tc.openErr, unix.EIO)
			if got != nil || !errors.Is(err, unix.EIO) || (tc.openErr != nil && !errors.Is(err, tc.openErr)) {
				t.Fatalf("got %p error %v", got, err)
			}
			if file != nil {
				if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
					t.Fatalf("handle after failure: %v", err)
				}
			}
		})
	}
}

// TestArchiveDirectoryAccessTime verifies that fresh and invalidated scans leave directory access times intact.
func TestArchiveDirectoryAccessTime(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"rewind", "retention"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			var listing directoryListing
			scan := archiveNames
			if name == "retention" {
				scan = listing.names
			}
			t.Cleanup(func() {
				if err := listing.close(); err != nil {
					t.Error(err)
				}
			})
			for i, suffix := range []string{archiveSuffix, binarySuffix} {
				file, err := os.CreateTemp(dir, archivePrefix+"*"+suffix)
				if err != nil {
					t.Fatal(err)
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(dir, time.Unix(1, 0), time.Unix(2, 0)); err != nil {
					t.Fatal(err)
				}
				var before, after unix.Stat_t
				if err := unix.Stat(dir, &before); err != nil {
					t.Fatal(err)
				}
				names, err := scan(dir)
				if err != nil || len(names) != i+1 {
					t.Fatalf("scan %d returned %v: %v", i, names, err)
				}
				if err := unix.Stat(dir, &after); err != nil {
					t.Fatal(err)
				}
				if before.Atim != after.Atim {
					t.Errorf("scan %d changed directory atime from %v to %v", i, before.Atim, after.Atim)
				}
			}
		})
	}
}
