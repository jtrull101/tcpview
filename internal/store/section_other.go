//go:build !linux

package store

import "os"

// openArchiveSection opens a confined read-only handle on platforms without Linux O_NOATIME.
func openArchiveSection(dir, name string) (*os.File, error) {
	return os.OpenInRoot(dir, name)
}
