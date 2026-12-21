//go:build !linux

package store

// directoryListing enumerates every batch on platforms without local change tracking.
type directoryListing struct{}

// names returns a fresh sorted list of candidates.
func (*directoryListing) names(dir string) ([]string, error) { return archiveNames(dir) }

// close has no persistent directory resources to release.
func (*directoryListing) close() error { return nil }

// inspectRetention uses the portable snapshot metadata lookup outside Linux.
func inspectRetention(dir string, entries []string, reuse []archiveFileInfo) ([]archiveFileInfo, error) {
	return inspectArchiveEntries(dir, entries, reuse)
}
