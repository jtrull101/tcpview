//go:build unix

package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// pinSegment keeps other writers from evicting an open segment. The writer unlocks after its final flush.
func pinSegment(file *os.File) error {
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	// A competing evictor can win between open and flock. Never write to a detached inode.
	held, statErr := file.Stat()
	named, pathErr := os.Lstat(file.Name())
	if err := errors.Join(statErr, pathErr); err != nil {
		return err
	}
	if !os.SameFile(held, named) {
		return &os.PathError{Op: "pin", Path: file.Name(), Err: os.ErrNotExist}
	}
	return nil
}

// evictSegment holds the same lock while unlinking, so a live writer keeps its directory entry.
func (a *Archive) evictSegment(path string) (err error) {
	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	defer func() {
		if file != nil {
			err = errors.Join(err, a.closeEvicted(file))
		}
	}()
	if err = pinSegment(file); err != nil {
		return err
	}
	if runtime.GOOS != "linux" {
		return os.Remove(path)
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	r := &a.retired
	// Wait before unlink so the directory still accounts for a blocked eviction.
	for range r.count {
		if r.count < maxClosingFiles && size <= maxClosingBytes-r.bytes {
			break
		}
		r.collect(1)
		// A rename can replace the directory entry while the writer waits.
		if err := pinSegment(file); err != nil {
			return err
		}
	}
	if err := os.Remove(path); err != nil || size > maxClosingBytes {
		return err
	}
	r.count++
	r.bytes += size
	detached := file
	file = nil
	go func() { r.done <- closeResult{size: size, err: a.closeEvicted(detached)} }()
	return nil
}

const segmentBusy = syscall.EWOULDBLOCK

// closeSegment releases the writer lock even when a fork still holds the file description.
func closeSegment(file *os.File) error {
	unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	return errors.Join(unlockErr, file.Close())
}

// snapshotMetadata uses the size and identity already provided by lstat on Unix.
func snapshotMetadata(files []archiveFileInfo) ([]archiveFileInfo, error) { return files, nil }
