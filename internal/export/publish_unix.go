//go:build linux || darwin

package export

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// renameExclusive anchors both names to the same open directory, even if its parent moves.
func renameExclusive(root *os.Root, stage, target string) error {
	return renameInRoot(root, stage, target, renameAt)
}

// renameInRoot closes the directory descriptor before allowing a fallback.
func renameInRoot(root *os.Root, stage, target string, move func(int, string, string) error) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	err = move(int(dir.Fd()), stage, target)
	return finishRename(renameResult(err), dir.Close())
}

// renameResult recognizes unsupported flags separately from collisions and access errors.
func renameResult(err error) error {
	switch err {
	case unix.ENOSYS, unix.EINVAL, unix.EOPNOTSUPP:
		return errors.ErrUnsupported
	}
	return err
}
