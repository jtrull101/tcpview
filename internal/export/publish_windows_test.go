package export

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"golang.org/x/sys/windows"
)

// TestExportWindowsRename checks relative UTF-16 destinations and rejects invalid components.
func TestExportWindowsRename(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, target string
		want         error
	}{
		{"unicode", "記録-📡.pcapng", nil},
		{"parent", "..", os.ErrInvalid},
		{"subdirectory", `sub\capture`, os.ErrInvalid},
		{"current", ".", os.ErrInvalid},
		{"oversized", strings.Repeat("x", windows.MAX_PATH+1), windows.ERROR_FILENAME_EXCED_RANGE},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, dir.Close)
			const stage = "stage"
			if err := dir.WriteFile(stage, []byte(stage), 0600); err != nil {
				t.Fatal(err)
			}
			if err := renameExclusive(dir, stage, tc.target); !errors.Is(err, tc.want) {
				t.Fatalf("rename: %v want %v", err, tc.want)
			}
			expected := stage
			if tc.want == nil {
				expected = tc.target
			}
			if got, err := dir.ReadFile(expected); err != nil || string(got) != stage {
				t.Fatalf("capture: %q %v", got, err)
			}
		})
	}
}

// TestExportWindowsStatus preserves collisions and distinguishes unsupported media from denied access.
func TestExportWindowsStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		status, want error
	}{
		{"collision", windows.STATUS_OBJECT_NAME_COLLISION, os.ErrExist},
		{"unsupported", windows.STATUS_NOT_SUPPORTED, errors.ErrUnsupported},
		{"device", windows.STATUS_INVALID_DEVICE_REQUEST, errors.ErrUnsupported},
		{"implementation", windows.STATUS_NOT_IMPLEMENTED, errors.ErrUnsupported},
		{"denied", windows.STATUS_ACCESS_DENIED, os.ErrPermission},
		{"success", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := publicationError(tc.status); !errors.Is(err, tc.want) {
				t.Fatalf("status: %v want %v", err, tc.want)
			}
		})
	}
}

// TestExportWindowsFallback uses native parent and staging handles around an unsupported rename.
func TestExportWindowsFallback(t *testing.T) {
	t.Parallel()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	const stage, target = "stage", "published"
	if err := root.WriteFile(stage, []byte(stage), 0600); err != nil {
		t.Fatal(err)
	}
	reject := func(parent, file windows.Handle, name string) error {
		if parent == file || parent == 0 || file == 0 || name != target {
			t.Fatal("missing native publication handles or target")
		}
		return publicationError(windows.STATUS_NOT_SUPPORTED)
	}
	err = renameInRoot(root, stage, target, reject)
	if err != errors.ErrUnsupported {
		t.Fatalf("clean native rejection lost its fallback signal: %v", err)
	}
	if err := finishPublication(root, stage, target, err, root.Link); err != nil {
		t.Fatal(err)
	}
	if data, err := root.ReadFile(target); err != nil || string(data) != stage {
		t.Fatalf("fallback capture: %q, %v", data, err)
	}
	if _, err := root.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging file survived: %v", err)
	}
}
