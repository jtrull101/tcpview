package main

import (
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestHDDOptions verifies that the HDD profile requires buffered binary capture.
func TestHDDOptions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		flags []string
		code  int
	}{
		{"enabled", []string{"-archive-buffered", "-archive-binary"}, 0},
		{"disabled", []string{"-archive-buffered", "-archive-binary", "-no-archive"}, 2},
		{"unbuffered", []string{"-archive-binary"}, 2},
		{"text", []string{"-archive-buffered"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			withStubs(t, nil, nil, func(cli command, captured *tea.Model) {
				open := cli.newArchive
				cli.newArchive = func(opts store.ArchiveOptions) (*store.Archive, error) {
					if !opts.HDD {
						t.Error("missing HDD option")
					}
					return open(opts)
				}
				args := append([]string{"-config", filepath.Join(t.TempDir(), "missing"), "-archive-hdd"}, tc.flags...)
				if code := cli.run(args, devNull(t)); code != tc.code || (*captured != nil) != (tc.code == 0) {
					t.Fatalf("exit %d, want %d", code, tc.code)
				}
			})
		})
	}
}
