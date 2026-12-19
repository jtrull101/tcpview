package export

import "golang.org/x/sys/unix"

// renameAt atomically refuses collisions on Linux filesystems with renameat2 support.
func renameAt(fd int, stage, target string) error {
	return unix.Renameat2(fd, stage, fd, target, unix.RENAME_NOREPLACE)
}
