//go:build unix

package store

import (
	"errors"
	"os"
	"strings"
	"syscall"
)

// A segment may have been replaced by a pipe or terminal after enumeration.
const sectionReadFlags = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOCTTY

// sectionOpener resolves a basename within a single directory handle.
type sectionOpener func(string, int, os.FileMode) (*os.File, error)

// OpenCaptureRoot makes the kernel check the directory type before opening a possible FIFO.
func OpenCaptureRoot(dir string) (*os.Root, error) {
	if dir != "" && !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	return os.OpenRoot(dir)
}

// openArchiveReadOnly confines all open attempts to the same directory even if its path changes.
func openArchiveReadOnly(dir, name string) (*os.File, error) {
	root, err := OpenCaptureRoot(dir)
	if err != nil {
		return nil, err
	}
	f, err := openSectionReadOnly(root.OpenFile, name)
	return finishSectionOpen(f, err, root.Close())
}

// finishSectionOpen releases a successful file handle if its directory failed to close.
func finishSectionOpen(f *os.File, err, closeErr error) (*os.File, error) {
	if closeErr != nil {
		if f != nil {
			closeErr = errors.Join(closeErr, f.Close())
		}
		return nil, errors.Join(err, closeErr)
	}
	return f, err
}
