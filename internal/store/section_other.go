//go:build !unix

package store

import "os"

// openArchiveReadOnly opens a confined read-only handle on non-Unix platforms.
func openArchiveReadOnly(dir, name string) (*os.File, error) {
	return os.OpenInRoot(dir, name)
}
