//go:build unix

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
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
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	// Hold a peer open so a regression to a blocking open fails without hanging the test.
	reader, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	peer, err := os.OpenFile(path, os.O_WRONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if packets, skipped, err := readSegment(path, 0); !errors.Is(err, os.ErrInvalid) || len(packets) != 0 || skipped != 0 {
		t.Fatalf("pipe produced %d packets, %d skipped: %v", len(packets), skipped, err)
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
