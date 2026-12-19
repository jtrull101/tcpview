package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// pinSegment needs no extra lock because Go opens files without FILE_SHARE_DELETE.
func pinSegment(*os.File) error { return nil }

// evictSegment relies on Windows refusing to remove a writer's open file.
func evictSegment(path string) error { return os.Remove(path) }

// segmentBusy is the Win32 ERROR_SHARING_VIOLATION result.
const segmentBusy = syscall.Errno(32)

// closeSegment restores delete sharing by closing the writer handle.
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
