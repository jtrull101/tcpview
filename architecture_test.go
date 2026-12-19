package main

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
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
		case "internal/capture", "internal/export", "internal/filter", "internal/remote", "internal/store", "internal/testsupport/chaos", "internal/ui":
		default:
			t.Errorf("%s needs an explicit dependency rule", name)
		}
		data, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, data, parser.PackageClauseOnly)
		if err != nil {
			return err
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
