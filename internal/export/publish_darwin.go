package export

import "golang.org/x/sys/unix"

// renameAt uses the macOS exclusive rename operation.
func renameAt(fd int, stage, target string) error {
	return unix.RenameatxNp(fd, stage, fd, target, unix.RENAME_EXCL)
}
