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
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := renameResult(tc.input); !errors.Is(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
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
			defer dir.Close()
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
