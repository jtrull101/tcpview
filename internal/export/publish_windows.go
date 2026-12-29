package export

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// renameInformation mirrors FILE_RENAME_INFORMATION. A zero first byte forbids replacement.
// The handle alignment supplies the required padding on both 32-bit and 64-bit Windows.
type renameInformation struct {
	replaceIfExists byte
	directory       windows.Handle
	nameBytes       uint32
	name            [windows.MAX_PATH]uint16
}

// renameExclusive resolves both filenames against a live directory handle, never its original path.
func renameExclusive(root *os.Root, stage, target string) error {
	return renameInRoot(root, stage, target, renameStagedCapture)
}

// renameInRoot closes both Windows handles before reporting whether a fallback is safe.
func renameInRoot(root *os.Root, stage, target string, move func(windows.Handle, windows.Handle, string) error) (err error) {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer func() { err = finishRename(err, dir.Close()) }()
	parent := windows.Handle(dir.Fd())
	file, err := openStagedCapture(parent, stage)
	if err != nil {
		return err
	}
	defer func() { err = finishRename(err, windows.CloseHandle(file)) }()
	return move(parent, file, target)
}

// openStagedCapture requests synchronous rename access to the existing staging entry.
func openStagedCapture(parent windows.Handle, stage string) (windows.Handle, error) {
	name, err := windows.NewNTUnicodeString(stage)
	if err != nil {
		return 0, err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: parent, ObjectName: name, Attributes: windows.OBJ_DONT_REPARSE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var file windows.Handle
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	err = windows.NtCreateFile(&file, windows.DELETE|windows.SYNCHRONIZE, &attrs, &windows.IO_STATUS_BLOCK{}, nil, 0, share, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	return file, publicationError(err)
}

// renameStagedCapture passes a single relative component to the native no-replace operation.
func renameStagedCapture(parent, file windows.Handle, target string) error {
	if !filepath.IsLocal(target) || filepath.Base(target) != target || target == "." {
		return os.ErrInvalid
	}
	name, err := windows.NewNTUnicodeString(target)
	if err != nil {
		return err
	}
	info := renameInformation{directory: parent}
	if len(name.Slice()) > len(info.name) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	copy(info.name[:], name.Slice())
	// The native length counts bytes and excludes the trailing UTF-16 NUL.
	info.nameBytes = uint32(name.Length)
	err = windows.NtSetInformationFile(file, &windows.IO_STATUS_BLOCK{}, &info.replaceIfExists, uint32(unsafe.Sizeof(info)), windows.FileRenameInformation)
	return publicationError(err)
}

// publicationError preserves filesystem errors for callers and identifies unsupported operations.
func publicationError(err error) error {
	switch err {
	case windows.STATUS_OBJECT_NAME_COLLISION:
		return os.ErrExist
	case windows.STATUS_NOT_SUPPORTED, windows.STATUS_INVALID_DEVICE_REQUEST, windows.STATUS_NOT_IMPLEMENTED:
		return errors.ErrUnsupported
	}
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
