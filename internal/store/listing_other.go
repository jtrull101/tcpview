//go:build !linux

package store

import (
	"errors"
	"os"
)

// directoryListing enumerates every batch on platforms without local change tracking.
type directoryListing struct{}

// openListing obtains a separate cursor under the verified parent.
func openListing(root *os.Root) (*os.File, error) { return root.Open(".") }

// names returns a fresh sorted list of candidates.
func (*directoryListing) names(dir *os.File) ([]string, error) { return sortedArchiveNames(dir) }

// close has no persistent directory resources to release.
func (*directoryListing) close() error { return nil }

// inspectRetention uses the portable snapshot metadata lookup outside Linux.
func (d directoryScan) inspectRetention(entries []string, reuse []archiveFileInfo) ([]archiveFileInfo, error) {
	return d.inspectRootEntries(entries, reuse)
}

// cachedRetention always requests a fresh directory scan without a Linux watch.
func (*Archive) cachedRetention([]archiveFileInfo) ([]archiveFileInfo, bool, error) {
	return nil, false, nil
}

// verifyWriter rejects a detached writer before appending or using a new listing for retention.
func (a *Archive) verifyWriter() error {
	dir, err := a.writerRoot()
	if err != nil {
		return err
	}
	if a.cur != nil {
		err = verifySegment(dir, a.cur)
	}
	return errors.Join(err, dir.Close())
}
