//go:build unix

package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// seedArchiveDirectory gives two private directories a valid segment with the same name.
func seedArchiveDirectory(t *testing.T, dir string, binary bool, at time.Time, summary string) string {
	t.Helper()
	opts := ArchiveOptions{Dir: dir, Binary: binary, Session: ArchiveSession{suffix: "-seed"}}
	writer, err := NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writer.Write(archivePacket(at, summary)), writer.Close()); err != nil {
		t.Fatal(err)
	}
	entries, err := archiveNames(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("seeded segments %v: %v", entries, err)
	}
	return entries[0]
}

// TestArchiveParentTraversal uses the OS-selected directory throughout listing, rotation and eviction.
func TestArchiveParentTraversal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
		suffix string
	}{
		{"JSONL", false, ""},
		{"binary", true, "/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			child := filepath.Join(root, "nested", "child")
			link := filepath.Join(root, "alias")
			if err := os.MkdirAll(child, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(child, link); err != nil {
				t.Fatal(err)
			}
			at := time.Unix(1700000000, 0)
			actual, other := filepath.Join(root, "nested", "archive"), filepath.Join(root, "archive")
			dir := link + "/../archive" + tc.suffix
			name := seedArchiveDirectory(t, actual, tc.binary, at, "inside")
			if name != seedArchiveDirectory(t, other, tc.binary, at, "decoy!") {
				t.Fatal("expected identical segment names")
			}
			decoy := filepath.Join(other, name)
			before, err := os.ReadFile(decoy)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				after, err := os.ReadFile(decoy)
				if err != nil || !bytes.Equal(before, after) {
					t.Errorf("unrelated segment changed: %v", err)
				}
				if entries, err := os.ReadDir(other); err != nil || len(entries) != 1 {
					t.Errorf("unrelated directory contains %d files: %v", len(entries), err)
				}
			})
			check := func(t *testing.T, read func(time.Time, time.Time) ([]Packet, error), summary string) {
				t.Helper()
				rows, err := read(at, at)
				if err != nil || len(rows) != 1 || rows[0].Summary != summary {
					t.Errorf("wanted one %q packet, read %v: %v", summary, rows, err)
				}
			}
			check(t, NewArchiveReader(dir).Range, "inside")
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary, Session: session, MaxFileBytes: 1, MaxTotalBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			const rotations = 32
			for i := range rotations {
				packet := archivePacket(at, "rotated")
				packet.Length = i
				if err := writer.Write(packet); err != nil {
					t.Fatal(errors.Join(err, writer.Close()))
				}
			}
			check(t, writer.HistoricalReader().Range, "rotated")
			reader := session.Reader(dir)
			check(t, reader.Range, "rotated")
			if indexed := reader.IndexedSnapshot(); indexed == nil {
				t.Error("missing active index for the selected directory")
			} else if rows, err := indexed(at, at); err != nil || len(rows) != 1 || rows[0].Length != rotations-1 {
				t.Errorf("wanted only the newest segment after rotation, got %v: %v", rows, err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(actual, name)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("expected eviction from the selected directory: %v", err)
			}
			check(t, NewArchiveReader(actual).Range, "rotated")
			read := reader.Snapshot()
			moved := link + ".moved"
			rename := func(from, to string) {
				t.Helper()
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			run := chaos.Builder{Name: "missing traversal component", Faults: []chaos.Fault{{
				Inject:    func() { rename(link, moved) },
				Remediate: func() { rename(moved, link) },
			}}, During: []func(*testing.T){func(t *testing.T) {
				if rows, err := read(at, at); !errors.Is(err, os.ErrNotExist) || len(rows) != 0 {
					t.Errorf("missing traversal returned %d packets: %v", len(rows), err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				check(t, read, "rotated")
			}}}.Build()
			run(t)
		})
	}
}
