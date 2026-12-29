package main

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
)

// TestPackagePlacement checks even build-tagged files for unreviewed layers or package names.
func TestPackagePlacement(t *testing.T) {
	t.Parallel()
	root := os.DirFS(".")
	err := fs.WalkDir(root, "internal", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			return nil
		}
		dir := path.Dir(name)
		switch dir {
		case "internal/capture", "internal/export", "internal/filter", "internal/remote", "internal/store", "internal/testsupport", "internal/testsupport/chaos", "internal/ui":
		default:
			t.Errorf("%s needs an explicit dependency rule", name)
		}
		data, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, data, parser.ImportsOnly)
		if err != nil {
			return err
		}
		if (dir == "internal/export" || dir == "internal/store") && !strings.HasSuffix(name, "_test.go") {
			for _, spec := range file.Imports {
				dep, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if strings.HasPrefix(dep, "golang.org/x/sys/") && dep != systemDependency(name) {
					t.Errorf("%s cannot import %s", name, dep)
				}
			}
		}
		if file.Name.Name != path.Base(dir) {
			t.Errorf("%s declares package %s", name, file.Name.Name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// systemDependency restricts native imports even for adapters excluded by the host's build tags.
func systemDependency(file string) string {
	switch file {
	case "internal/store/listing_linux.go", "internal/export/publish_linux.go", "internal/export/publish_darwin.go", "internal/export/publish_unix.go":
		return "golang.org/x/sys/unix"
	case "internal/store/segment_windows.go", "internal/export/publish_windows.go":
		return "golang.org/x/sys/windows"
	}
	return ""
}
