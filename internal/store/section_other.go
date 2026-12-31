//go:build !unix

package store

import "os"

// OpenCaptureRoot keeps native directory and volume resolution on non-Unix systems.
func OpenCaptureRoot(dir string) (*os.Root, error) {
	return os.OpenRoot(dir)
}

// openArchiveReadOnly opens a confined read-only handle on non-Unix platforms.
func openArchiveReadOnly(dir, name string) (*os.File, error) {
	return os.OpenInRoot(dir, name)
}
