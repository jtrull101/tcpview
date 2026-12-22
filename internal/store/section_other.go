//go:build !linux

package store

import "os"

// openArchiveReadOnly opens a confined read-only handle on platforms without Linux O_NOATIME.
func openArchiveReadOnly(dir, name string) (*os.File, error) {
	return os.OpenInRoot(dir, name)
}
