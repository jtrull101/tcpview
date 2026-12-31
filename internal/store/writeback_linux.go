package store

import (
	"errors"
	"os"
	"syscall"
)

// enableHDD installs Linux range writeback for binary segments only.
func (a *Archive) enableHDD() error {
	if !a.opts.Binary {
		return errors.New("store: HDD writeback requires binary archiving")
	}
	a.request = func(f *os.File, offset, length int64) error {
		const syncFileRangeWrite = 2 // SYNC_FILE_RANGE_WRITE in linux/fs.h, without either wait flag.
		return syscall.SyncFileRange(int(f.Fd()), offset, length, syncFileRangeWrite)
	}
	return nil
}
