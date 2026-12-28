package store

import (
	"errors"
	"os"
	"syscall"
)

// openArchiveReadOnly confines both attempts to the same directory even if its path changes.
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

// openSectionReadOnly avoids access-time writes on the capture disk when the caller owns the file.
func openSectionReadOnly(open func(string, int, os.FileMode) (*os.File, error), name string) (*os.File, error) {
	// The name may now point at a pipe or terminal. Check the descriptor before reading.
	const flags = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOCTTY
	f, err := open(name, flags|syscall.O_NOATIME, 0)
	// Linux requires ownership or CAP_FOWNER for O_NOATIME even on a readable file.
	if errors.Is(err, syscall.EPERM) {
		return open(name, flags, 0)
	}
	return f, err
}
