//go:build unix

package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// pinSegment keeps other writers from evicting an open segment. Close releases the lock.
func pinSegment(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

// evictSegment holds the same lock while unlinking, so a live writer keeps its directory entry.
func evictSegment(path string) (err error) {
	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err = pinSegment(file); err != nil {
		return err
	}
	return os.Remove(path)
}

const segmentBusy = syscall.EWOULDBLOCK
