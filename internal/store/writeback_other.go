//go:build !linux

package store

import "errors"

// enableHDD rejects unsupported platforms before creating the archive directory.
func (a *Archive) enableHDD() error {
	return errors.New("store: HDD writeback requires Linux")
}
