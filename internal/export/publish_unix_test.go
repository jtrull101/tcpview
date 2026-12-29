//go:build linux || darwin

package export

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestExportDirectory requires the kernel to reject a nondirectory parent before opening it.
func TestExportDirectory(t *testing.T) {
	t.Parallel()
	parent := filepath.Join(t.TempDir(), "capture")
	if err := os.WriteFile(parent, nil, 0600); err != nil {
		t.Fatal(err)
	}
	frames := []store.Packet{exportPacket(time.Unix(42, 0), "payload")}
	if _, err := WritePcapNG(filepath.Join(parent, "test.pcapng"), frames); !errors.Is(err, unix.ENOTDIR) {
		t.Fatalf("expected nondirectory parent: %v", err)
	}
}

// TestExportRenameResult distinguishes absent kernel support from ordinary failures.
func TestExportRenameResult(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		input, want error
	}{
		{"success", nil, nil}, {"kernel", unix.ENOSYS, errors.ErrUnsupported}, {"flags", unix.EINVAL, errors.ErrUnsupported},
		{"filesystem", unix.EOPNOTSUPP, errors.ErrUnsupported}, {"collision", unix.EEXIST, os.ErrExist}, {"permission", unix.EACCES, os.ErrPermission},
		{"combined failure", errors.Join(unix.EOPNOTSUPP, os.ErrClosed), os.ErrClosed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := renameResult(tc.input); !errors.Is(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

// TestExportParentTraversal checks both recovery and the location of the published file.
func TestExportParentTraversal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	alias := filepath.Join(dir, "alias")
	target := filepath.Join(dir, "other")
	child := filepath.Join(target, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "export.pcapng"
	// Keep the parent step until the OS has resolved the symlink.
	path := alias + "/../" + name
	frames := []store.Packet{exportPacket(time.Unix(42, 0), "payload")}
	if _, err := WritePcapNG(path, frames); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing parent accepted: %v", err)
	}
	if err := os.Symlink(child, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := WritePcapNG(path, frames); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrote to the cleaned path: %v", err)
	}
	if got := readBackPcapNG(t, filepath.Join(target, name)); len(got) != 1 || string(got[0]) != "payload" {
		t.Fatalf("wrong output in the original parent: %v", got)
	}
}

// TestExportClosedDirectory rejects publication after the parent handle closes.
func TestExportClosedDirectory(t *testing.T) {
	t.Parallel()
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := dir.Close(); err != nil {
		t.Fatal(err)
	}
	if err := renameExclusive(dir, "stage", "target"); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed directory: %v", err)
	}
}

// TestExportUnsupportedRename exercises the entire fallback after a kernel rejection.
func TestExportUnsupportedRename(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		rejection error
	}{{"kernel", unix.ENOSYS}, {"flags", unix.EINVAL}, {"filesystem", unix.EOPNOTSUPP}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, dir.Close)
			const stage, target = "private", "capture"
			if err := dir.WriteFile(stage, []byte(stage), 0600); err != nil {
				t.Fatal(err)
			}
			unsupported := func(root *os.Root, from, to string) error {
				return renameInRoot(root, from, to, func(int, string, string) error { return tc.rejection })
			}
			if err := publishCapture(dir, stage, target, unsupported); err != nil {
				t.Fatal(err)
			}
			if data, err := dir.ReadFile(target); err != nil || string(data) != stage {
				t.Fatalf("fallback capture: %q %v", data, err)
			}
			if _, err := dir.Stat(stage); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("staging file remains: %v", err)
			}
		})
	}
}
