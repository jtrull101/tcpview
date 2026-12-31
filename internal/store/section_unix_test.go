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
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestCaptureOpenFlags checks both required flags before entering a potentially blocking system call.
func TestCaptureOpenFlags(t *testing.T) {
	t.Parallel()
	const segment = "capture.tv1"
	calls := 0
	_, err := openSectionReadOnly(func(name string, flags int, mode os.FileMode) (*os.File, error) {
		calls++
		const required = unix.O_NONBLOCK | unix.O_NOCTTY
		if name != segment || flags&required != required || flags&unix.O_ACCMODE != os.O_RDONLY || mode != 0 {
			t.Fatalf("unexpected open %s %#x %v", name, flags, mode)
		}
		return nil, os.ErrNotExist
	}, segment)
	if calls != 1 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open called %d times: %v", calls, err)
	}
}

// TestCapturePipe rejects a named pipe substituted after a regular segment was enumerated.
func TestCapturePipe(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "replaced.tv1")
	capturePipe(t, path)
	if packets, skipped, err := readSegment(path, 0); !errors.Is(err, os.ErrInvalid) || len(packets) != 0 || skipped != 0 {
		t.Fatalf("pipe produced %d packets, %d skipped: %v", len(packets), skipped, err)
	}
}

// capturePipe keeps a peer open so a blocking regression fails an assertion without hanging the suite.
func capturePipe(t *testing.T, path string) {
	t.Helper()
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	reader, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, reader.Close) })
	peer, err := os.OpenFile(path, os.O_WRONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, peer.Close) })
}

// TestCaptureRoot preserves empty-path failures and resolves directory names with one separator.
func TestCaptureRoot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, tc := range []struct {
		name, path, want string
	}{
		{"empty", "", ""},
		{"relative", ".", "./"},
		{"absolute", dir, dir + "/"},
		{"terminated", dir + "/", dir + "/"},
		{"root", "/", "/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root, err := OpenCaptureRoot(tc.path)
			if tc.want == "" {
				if root != nil || !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("empty path selected a directory: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, root.Close)
			if root.Name() != tc.want {
				t.Fatalf("root %q, want %q", root.Name(), tc.want)
			}
		})
	}
}

// TestCaptureDirectory checks both read and rotation paths when the parent changes type.
func TestCaptureDirectory(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"file", "pipe"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			dir, saved := filepath.Join(base, "capture"), filepath.Join(base, "saved")
			writer, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			packet := archivePacket(time.Unix(42, 0), "restored")
			rename := func(from, to string) {
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			run := chaos.Builder{Name: kind, Faults: []chaos.Fault{{
				Inject: func() {
					rename(dir, saved)
					if kind == "pipe" {
						capturePipe(t, dir)
					} else if err := os.WriteFile(dir, nil, 0600); err != nil {
						t.Fatal(err)
					}
				},
				Remediate: func() {
					rename(dir, filepath.Join(base, "replacement"))
					rename(saved, dir)
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				if _, err := archiveNames(dir); !errors.Is(err, unix.ENOTDIR) {
					t.Errorf("read substituted directory: %v", err)
				}
				if err := writer.Write(packet); !errors.Is(err, unix.ENOTDIR) || writer.Acknowledged() != 0 {
					t.Errorf("write substituted directory: %v", err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if err := writer.Write(packet); err != nil || writer.Acknowledged() != 1 {
					t.Fatalf("resume: %v", err)
				}
				rows, err := NewArchiveReader(dir).Range(packet.Time, packet.Time)
				if err != nil || len(rows) != 1 || rows[0].Summary != packet.Summary {
					t.Fatalf("reopened %v: %v", rows, err)
				}
			}}}.Build()
			run(t)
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
