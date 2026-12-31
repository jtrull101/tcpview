package store

import (
	"errors"
	"os"
	"syscall"
)

// openSectionReadOnly avoids access-time writes on the capture disk when the caller owns the file.
func openSectionReadOnly(open sectionOpener, name string) (*os.File, error) {
	f, err := open(name, sectionReadFlags|syscall.O_NOATIME, 0)
	// Linux requires ownership or CAP_FOWNER for O_NOATIME even on a readable file.
	if errors.Is(err, syscall.EPERM) {
		return open(name, sectionReadFlags, 0)
	}
	return f, err
}
