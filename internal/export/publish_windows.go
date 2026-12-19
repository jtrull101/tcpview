package export

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// renameExclusive requests a same-volume Windows move without replacement or copying.
func renameExclusive(root *os.Root, stage, target string) error {
	src, err := windows.UTF16PtrFromString(filepath.Join(root.Name(), stage))
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(filepath.Join(root.Name(), target))
	if err != nil {
		return err
	}
	err = windows.MoveFileEx(src, dst, 0)
	if errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_FUNCTION) {
		return errors.ErrUnsupported
	}
	return err
}
