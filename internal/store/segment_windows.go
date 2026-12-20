package store

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// pinSegment reserves a byte beyond the data range. Rooted Windows handles
// permit deletion, so writers and evictors need an explicit shared protocol.
func pinSegment(file *os.File) error {
	const lockOffsetHigh = 1 << 30
	pos := windows.Overlapped{OffsetHigh: lockOffsetHigh}
	return windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &pos)
}

// evictSegment holds the writer lock through deletion and respects legacy handles.
func (a *Archive) evictSegment(path string) (err error) {
	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := pinSegment(file); err != nil {
		return err
	}
	if err := os.Remove(path); errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return segmentBusy
	} else {
		return err
	}
}

const segmentBusy = windows.ERROR_LOCK_VIOLATION

// closeSegment releases the byte lock with the handle.
func closeSegment(file *os.File) error { return file.Close() }

// snapshotMetadata captures file IDs and active lengths from handles because Windows
// directory metadata can lag writes and resolve identity lazily by pathname.
func snapshotMetadata(files []archiveFileInfo) ([]archiveFileInfo, error) {
	out := files[:0]
	for _, entry := range files {
		f, err := os.OpenInRoot(filepath.Dir(entry.path), entry.name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		info, statErr := f.Stat()
		if err := errors.Join(statErr, f.Close()); err != nil {
			return nil, err
		}
		entry.info, entry.size = info, info.Size()
		out = append(out, entry)
	}
	return out, nil
}
