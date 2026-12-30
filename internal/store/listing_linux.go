package store

import (
	"fmt"
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const notificationBytes = 4 << 10

// directoryListing retains sorted names under the archive mutex, never file metadata.
type directoryListing struct {
	events *os.File
	root   os.FileInfo
	cached []string
	// The race-enabled syscall wrapper otherwise allocates a page on every batch.
	notifications [notificationBytes]byte
}

// openListing requests a private directory cursor and avoids access-time writes where permitted.
func openListing(root *os.Root) (*os.File, error) {
	return openSectionReadOnly(root.OpenFile, ".")
}

// names borrows the verified directory for cached and fresh listings.
func (l *directoryListing) names(f *os.File) ([]string, error) {
	root, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if l.root != nil {
		if !os.SameFile(root, l.root) {
			if err := l.close(); err != nil {
				return nil, err
			}
		} else if l.unchanged() {
			return l.cached, nil
		}
	}
	l.root = nil
	l.cached = nil
	if !l.watch(f) {
		return sortedArchiveNames(f)
	}
	names, err := sortedArchiveNames(f)
	if err != nil {
		return nil, err
	}
	l.root, l.cached = root, names
	return names, nil
}

// unchanged consumes one pending event batch. Any event, overflow or read error requires enumeration.
func (l *directoryListing) unchanged() bool {
	_, err := syscall.Read(int(l.events.Fd()), l.notifications[:])
	return err == syscall.EAGAIN
}

// watch arms the exact open directory before enumeration. Remote changes may bypass inotify.
func (l *directoryListing) watch(f *os.File) bool {
	var fs syscall.Statfs_t
	if syscall.Fstatfs(int(f.Fd()), &fs) != nil {
		return false
	}
	// Linux magic.h assigns one identifier to ext2, ext3 and ext4.
	const extMagic, tmpfsMagic = 0xef53, 0x01021994
	switch fs.Type {
	case extMagic, tmpfsMagic:
	default:
		return false
	}
	if l.events == nil {
		fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
		if err != nil {
			return false
		}
		l.events = os.NewFile(uintptr(fd), "archive directory notifications")
	}
	const mask = syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_MOVE | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF | syscall.IN_ATTRIB | syscall.IN_ONLYDIR
	_, err := syscall.InotifyAddWatch(int(l.events.Fd()), fmt.Sprintf("/proc/self/fd/%d", f.Fd()), mask)
	return err == nil
}

// close drops the cached names and releases the writer's notification descriptor.
func (l *directoryListing) close() error {
	events := l.events
	*l = directoryListing{}
	if events == nil {
		return nil
	}
	return events.Close()
}

// inspectRetention resolves enumerated basenames against one directory without retaining snapshot identities.
func (d directoryScan) inspectRetention(entries []string, reuse []archiveFileInfo) ([]archiveFileInfo, error) {
	fd := int(d.cursor.Fd())
	return inspectCandidates(d.path, entries, reuse, func(_, name string) (archiveFileInfo, bool, error) {
		return retentionEntry(fd, name)
	})
}

// retentionEntry accepts only a single Linux directory entry. Fstatat follows intermediate links.
func retentionEntry(fd int, name string) (archiveFileInfo, bool, error) {
	const op = "fstatat"
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return archiveFileInfo{}, false, &os.PathError{Op: op, Path: name, Err: os.ErrInvalid}
	}
	var info unix.Stat_t
	if err := unix.Fstatat(fd, name, &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return archiveFileInfo{}, false, &os.PathError{Op: op, Path: name, Err: err}
	}
	return archiveFileInfo{size: info.Size}, info.Mode&unix.S_IFMT == unix.S_IFREG, nil
}

// cachedRetention reads fresh metadata relative to the pinned directory only while its watch is current.
// The caller verifies the named directory and the active segment before acting on the result.
func (a *Archive) cachedRetention(reuse []archiveFileInfo) ([]archiveFileInfo, bool, error) {
	l := &a.listing
	if !os.SameFile(l.root, a.directoryInfo) {
		return nil, false, nil
	}
	parent, err := os.Stat(a.opts.Dir)
	if err != nil || !os.SameFile(l.root, parent) {
		return nil, false, nil
	}
	if !l.unchanged() {
		// The read consumed the invalidation. A new cursor must enumerate even if no other event arrives.
		l.root, l.cached = nil, nil
		return nil, false, nil
	}
	scan := directoryScan{path: a.opts.Dir, cursor: a.directory}
	files, err := scan.inspectRetention(l.cached, reuse)
	return files, true, err
}
