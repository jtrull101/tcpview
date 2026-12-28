package store

import (
	"errors"
	"fmt"
	"os"
	"syscall"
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

// names opens the current directory on every call to enforce access and identity checks.
func (l *directoryListing) names(dir string) ([]string, error) {
	f, err := openArchiveReadOnly(dir, ".")
	if err != nil {
		return nil, err
	}
	root, err := f.Stat()
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	if l.root != nil {
		if !os.SameFile(root, l.root) {
			if err := l.close(); err != nil {
				return nil, errors.Join(err, f.Close())
			}
		} else if l.unchanged() {
			return l.cached, f.Close()
		}
	}
	l.root = nil
	l.cached = nil
	if !l.watch(f) {
		return readArchiveNames(f)
	}
	names, err := readArchiveNames(f)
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
func inspectRetention(dir string, entries []string, reuse []archiveFileInfo) ([]archiveFileInfo, error) {
	root, err := OpenCaptureRoot(dir)
	if err != nil {
		return nil, err
	}
	files, err := inspectCandidates(dir, entries, reuse, func(_, name string) (archiveFileInfo, bool, error) {
		info, err := root.Lstat(name)
		if err != nil {
			return archiveFileInfo{}, false, err
		}
		return archiveFileInfo{size: info.Size()}, info.Mode().IsRegular(), nil
	})
	return files, errors.Join(err, root.Close())
}
