package store

import (
	"os"
	"syscall"
)

// pinSegment needs no extra lock because Go opens files without FILE_SHARE_DELETE.
func pinSegment(*os.File) error { return nil }

// evictSegment relies on Windows refusing to remove a writer's open file.
func evictSegment(path string) error { return os.Remove(path) }

// segmentBusy is the Win32 ERROR_SHARING_VIOLATION result.
const segmentBusy = syscall.Errno(32)
