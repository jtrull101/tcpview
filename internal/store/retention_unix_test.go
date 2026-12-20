//go:build unix

package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"

	"golang.org/x/sys/unix"
)

// TestRetentionSpecialFiles checks nonregular candidates without ever opening a blocking pipe.
func TestRetentionSpecialFiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		create func(string) error
	}{
		{"symlink", func(path string) error { return os.Symlink("tcpview-000001.jsonl", path) }},
		{"pipe", func(path string) error { return unix.Mkfifo(path, 0600) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, 1)
			path := filepath.Join(dir, "tcpview-000000.tv1")
			if err := tc.create(path); err != nil {
				t.Fatal(err)
			}
			files, err := listArchiveFiles(dir)
			if err != nil || len(files) != 1 || files[0].name != "tcpview-000001.jsonl" {
				t.Fatalf("unexpected archive candidates: %d %v", len(files), err)
			}
		})
	}
}

// TestRetentionMetadataRace distinguishes a vanished entry from a failed filesystem traversal.
func TestRetentionMetadataRace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		replace bool
		want    error
	}{
		{"directory moved", false, nil},
		{"directory replaced by file", true, syscall.ENOTDIR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, 2)
			entries, err := archiveNames(dir)
			if err != nil {
				t.Fatal(err)
			}
			moved := filepath.Join(t.TempDir(), "moved")
			rename := func(from, to string) {
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() {
					rename(dir, moved)
					if tc.replace {
						if err := os.WriteFile(dir, nil, 0600); err != nil {
							t.Fatal(err)
						}
					}
				},
				Remediate: func() {
					if tc.replace {
						rename(dir, filepath.Join(moved, "replacement"))
					}
					rename(moved, dir)
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				files, err := inspectArchiveEntries(dir, entries, nil)
				if !errors.Is(err, tc.want) || len(files) != 0 {
					t.Fatalf("metadata error %v want %v, files %d", err, tc.want, len(files))
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				files, err := inspectArchiveEntries(dir, entries, nil)
				if err != nil || len(files) != len(entries) {
					t.Fatalf("restored %d files: %v", len(files), err)
				}
			}}}.Build()
			run(t)
		})
	}
}

// TestArchiveNamesErrors distinguishes failed opens from failed directory reads.
func TestArchiveNamesErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"missing", os.ErrNotExist}, {"file", syscall.ENOTDIR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), tc.name)
			var names []string
			var err error
			if tc.err == syscall.ENOTDIR {
				f, openErr := os.CreateTemp(t.TempDir(), "regular")
				if openErr != nil {
					t.Fatal(openErr)
				}
				names, err = readArchiveNames(f)
				if _, statErr := f.Stat(); !errors.Is(statErr, os.ErrClosed) {
					t.Fatalf("handle still open: %v", statErr)
				}
			} else {
				names, err = archiveNames(path)
			}
			if !errors.Is(err, tc.err) || names != nil {
				t.Fatalf("got %v, %v want %v", names, err, tc.err)
			}
		})
	}
}
