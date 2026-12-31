package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	if name == "" || name == "." || name == ".." || strings.IndexByte(name, '/') >= 0 || strings.IndexByte(name, 0) >= 0 {
		return archiveFileInfo{}, false, &os.PathError{Op: op, Path: name, Err: os.ErrInvalid}
	}
	var info unix.Stat_t
	if err := listingStat(fd, name, &info); err != nil {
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
	var parent syscall.Stat_t
	watch := l.root.Sys().(*syscall.Stat_t)
	if err := retryStat(func() error { return syscall.Stat(a.opts.Dir, &parent) }); err != nil || watch.Dev != parent.Dev || watch.Ino != parent.Ino {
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

// verifyWriter checks both names within one newly opened directory. O_DIRECTORY
// rejects a replaced path before opening a pipe or device. Looking up "." also
// checks search permission before a writer without an active file can proceed.
func (a *Archive) verifyWriter() (err error) {
	fd, err := openWriterDirectory(a.opts.Dir, unix.Open)
	if err != nil {
		return fmt.Errorf("store: open archive directory: %w", err)
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	if err := verifyListed(fd, ".", a.directoryInfo.Sys().(*syscall.Stat_t), "verify archive directory", a.opts.Dir); err != nil || a.cur == nil {
		return err
	}
	var held syscall.Stat_t
	if err := statSegment(a.cur, func(active int) error { return syscall.Fstat(active, &held) }); err != nil {
		return err
	}
	return verifyListed(fd, filepath.Base(a.cur.Name()), &held, "verify archive segment", a.cur.Name())
}

// statSegment gives closed descriptors and failed lookups the same context as File.Stat.
func statSegment(file *os.File, lookup func(int) error) error {
	const closed = -1
	fd := int(file.Fd())
	err := os.ErrClosed
	if fd != closed {
		err = retryStat(func() error { return lookup(fd) })
	}
	if err != nil {
		return &os.PathError{Op: "stat", Path: file.Name(), Err: err}
	}
	return nil
}

// retryStat preserves the interruption handling of os.Stat and File.Stat for raw lookups.
func retryStat(call func() error) error {
	for {
		switch err := call(); err {
		case syscall.EINTR:
			continue
		default:
			return err
		}
	}
}

// verifyListed compares a single basename to a handle's identity using the same fields as os.SameFile.
func verifyListed(fd int, name string, expected *syscall.Stat_t, op, path string) error {
	var info unix.Stat_t
	if err := listingStat(fd, name, &info); err != nil {
		return &os.PathError{Op: "fstatat", Path: path, Err: err}
	}
	if info.Dev != expected.Dev || info.Ino != expected.Ino {
		return &os.PathError{Op: op, Path: path, Err: os.ErrInvalid}
	}
	return nil
}

// listingStat reads a basename without following replacement symlinks.
func listingStat(fd int, name string, info *unix.Stat_t) error {
	return unix.Fstatat(fd, name, info, unix.AT_SYMLINK_NOFOLLOW)
}

// openWriterDirectory retries interrupted opens and rejects non-directories in the kernel.
func openWriterDirectory(path string, open func(string, int, uint32) (int, error)) (int, error) {
	const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC
	for {
		fd, err := open(path, flags, 0)
		switch err {
		case nil:
			return fd, nil
		case unix.EINTR:
			continue
		default:
			return fd, &os.PathError{Op: "open", Path: path, Err: err}
		}
	}
}
