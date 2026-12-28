//go:build unix

package store

import (
	"errors"
	"os"
	"syscall"
)

// A segment may have been replaced by a pipe or terminal after enumeration.
const sectionReadFlags = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOCTTY

// sectionOpener resolves a basename within a single directory handle.
type sectionOpener func(string, int, os.FileMode) (*os.File, error)

// openArchiveReadOnly confines all open attempts to the same directory even if its path changes.
func openArchiveReadOnly(dir, name string) (*os.File, error) {
	root, err := os.OpenRoot(dir)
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
