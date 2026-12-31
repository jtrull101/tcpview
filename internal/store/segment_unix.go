//go:build unix

package store

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

// pinSegment keeps other writers from evicting an open segment. The writer unlocks after its final flush.
func pinSegment(file *os.File) error {
	_, err := lockSegment(file)
	// A fork can retain an evictor's lock after unlink. Check identity only
	// to classify a failed pin, never to grant access without the lock.
	if errors.Is(err, segmentBusy) {
		if _, pathErr := pinnedSize(file); errors.Is(pathErr, os.ErrNotExist) {
			return pathErr
		}
	}
	return err
}

// lockSegment returns the logical size observed while checking the locked directory entry.
func lockSegment(file *os.File) (int64, error) {
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return 0, err
	}
	return pinnedSize(file)
}

// pinnedSize revalidates identity and size together and is authoritative only under the advisory lock.
func pinnedSize(file *os.File) (int64, error) {
	// A competing evictor can win between open and flock. Never write to a detached inode.
	held, statErr := file.Stat()
	named, pathErr := os.Lstat(file.Name())
	if err := errors.Join(statErr, pathErr); err != nil {
		return 0, err
	}
	if !os.SameFile(held, named) {
		return 0, &os.PathError{Op: "pin", Path: file.Name(), Err: os.ErrNotExist}
	}
	return held.Size(), nil
}

const maxClosingBytes = 64 << 20

// reservedBytes sums at most two reservations under the writer lock.
func (r *retirement) reservedBytes() int64 {
	var total int64
	for _, size := range r.pending {
		total += size
	}
	return total
}

// evictSegment holds the same lock while unlinking, so a live writer keeps its directory entry.
func (a *Archive) evictSegment(path string) (err error) {
	file, err := OpenCaptureFile(path)
	if err != nil {
		return err
	}
	defer func() {
		if file != nil {
			err = errors.Join(err, a.closeEvicted(file))
		}
	}()
	// The listing can go stale. Only regular files can enter the lock and unlink protocol.
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &os.PathError{Op: "evict", Path: path, Err: os.ErrInvalid}
	}
	size, err := lockSegment(file)
	if err != nil {
		return err
	}
	if runtime.GOOS != "linux" {
		return a.removeSegment(file)
	}
	r := &a.retired
	// Wait before unlink so the directory still accounts for a blocked eviction.
	for range len(r.pending) {
		if len(r.pending) < maxClosingFiles && size <= maxClosingBytes-r.reservedBytes() {
			break
		}
		r.collect(1)
		// A noncooperating writer can resize or replace the segment during the wait.
		size, err = pinnedSize(file)
		if err != nil {
			return err
		}
	}
	if err := a.removeSegment(file); err != nil || size > maxClosingBytes {
		return err
	}
	r.pending[file] = size
	detached := file
	file = nil
	go func() { r.done <- closeResult{file: detached, err: a.closeEvicted(detached)} }()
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
