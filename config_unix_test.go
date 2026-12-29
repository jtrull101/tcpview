//go:build unix

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// TestConfigPipe uses a cooperating writer so an unexpected blocking open still terminates.
func TestConfigPipe(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	const name = "settings.json"
	path := filepath.Join(dir, name)
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		peer, err := root.OpenFile(name, os.O_WRONLY, 0)
		if err == nil {
			_, err = io.WriteString(peer, `{"no_archive":true}`)
			err = errors.Join(err, peer.Close())
		}
		done <- err
	}()
	settings, err := loadConfig(path)
	// Once the loader rejects a pipe, the fixture must release the blocked writer itself.
	reader, openErr := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if openErr != nil {
		t.Fatal(openErr)
	}
	if peerErr := errors.Join(<-done, reader.Close()); peerErr != nil {
		t.Fatal(peerErr)
	}
	if !errors.Is(err, os.ErrInvalid) || settings != (Config{}) {
		t.Fatalf("pipe supplied configuration %v, error %v", settings, err)
	}
}

// TestConfigPath follows an explicit settings link and lets the kernel resolve parent traversal.
func TestConfigPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		suffix string
		want   string
	}{
		{"file link across directories", "linked", "selected"},
		{"parent link then traversal", "alias/../settings", "selected"},
		{"dangling link", "missing", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "real", "leaf"), 0700); err != nil {
				t.Fatal(err)
			}
			write := func(path, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, path), []byte(`{"archive_dir":"`+value+`"}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("real/settings", "selected")
			base := filepath.Join(dir, "inputs")
			if err := os.Mkdir(base, 0700); err != nil {
				t.Fatal(err)
			}
			write("inputs/settings", "decoy")
			for _, link := range []struct{ target, name string }{{"../real/leaf", "alias"}, {"../real/settings", "linked"}, {"../real/absent", "missing"}} {
				if err := os.Symlink(link.target, filepath.Join(base, link.name)); err != nil {
					t.Fatal(err)
				}
			}
			got, err := loadConfig(base + "/" + tc.suffix)
			if err != nil || got != (Config{ArchiveDir: tc.want}) {
				t.Fatalf("resolved config %v, error %v", got, err)
			}
		})
	}
}
