//go:build unix

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestCLIArtifactSymlink keeps a parent step relative to its resolved target when selecting the summary binary.
func TestCLIArtifactSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	nested := filepath.Join(dir, "target")
	child := filepath.Join(nested, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "current")
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	const name = "tcpview"
	want := filepath.Join(nested, name)
	// Both spellings exist, so a successful lookup alone cannot prove the correct choice.
	for _, path := range []string{want, filepath.Join(dir, name)} {
		if err := os.WriteFile(path, []byte("staged"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixture := newCLIArtifact(func(context.Context, string) error {
		t.Fatal("rebuilt the staged CLI")
		return os.ErrInvalid
	})
	path, err := fixture.resolve(t.Context(), link+"/../"+name)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(path)
	if err != nil || !filepath.IsAbs(path) || !os.SameFile(expected, got) {
		t.Fatalf("selected the wrong staged file %q: %v", path, err)
	}
}
