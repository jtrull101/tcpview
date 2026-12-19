package export

import (
	"errors"
	"os"
	"strings"
	"testing"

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
			defer dir.Close()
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
