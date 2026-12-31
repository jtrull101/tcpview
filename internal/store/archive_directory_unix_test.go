//go:build unix

package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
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

// TestActiveArchiveReplacement restores the original segment after each rejected batch.
func TestActiveArchiveReplacement(t *testing.T) {
	t.Parallel()
	const (
		missing  = "missing directory"
		absent   = "missing segment"
		replaced = "different directory"
		relinked = "hard-linked segment in different directory"
		swapped  = "same-size replacement segment"
		alias    = "symlink to original segment"
	)
	for _, tc := range []struct {
		name           string
		fault          string
		binary, rotate bool
		want           error
	}{
		{"absent JSONL directory", missing, false, false, os.ErrNotExist},
		{"absent binary directory", missing, true, false, os.ErrNotExist},
		{"absent binary segment", absent, true, false, os.ErrNotExist},
		{"different JSONL directory", replaced, false, false, os.ErrInvalid},
		{"different binary directory on rotation", replaced, true, true, os.ErrInvalid},
		{"active inode under another parent", relinked, false, false, os.ErrInvalid},
		{"equal-size binary", swapped, true, false, os.ErrInvalid},
		{"equal-size JSONL on rotation", swapped, false, true, os.ErrInvalid},
		{"symbolic alias", alias, true, false, os.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			dir := filepath.Join(base, "archive")
			session := NewArchiveSession()
			opts := ArchiveOptions{Dir: dir, Binary: tc.binary, Session: session, MaxTotalBytes: 1, MaxFileBytes: 1 << 20}
			if tc.rotate {
				opts.MaxFileBytes = 1
			}
			writer, err := NewArchive(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			at := time.Unix(1700000000, 0)
			if err := writer.Write(archivePacket(at, "initial")); err != nil {
				t.Fatal(err)
			}
			active := writer.curPath
			original, err := os.ReadFile(active)
			if err != nil {
				t.Fatal(err)
			}
			target, backup := dir, filepath.Join(base, "original")
			other := filepath.Join(base, "other")
			var candidate string
			switch tc.fault {
			case swapped, alias, absent:
				target = active
			case replaced, relinked:
				candidate = seedArchiveDirectory(t, other, tc.binary, at.Add(-time.Second), "unrelated")
			}
			rename := func(src, dst string) {
				t.Helper()
				if err := os.Rename(src, dst); err != nil {
					t.Fatal(err)
				}
			}
			run := chaos.Builder{Name: tc.fault, Faults: []chaos.Fault{{
				Inject: func() {
					rename(target, backup)
					switch tc.fault {
					case replaced, relinked:
						rename(other, dir)
						if tc.fault == relinked {
							if err := os.Link(filepath.Join(backup, filepath.Base(active)), active); err != nil {
								t.Fatal(err)
							}
						}
					case swapped:
						if err := os.WriteFile(active, original, 0600); err != nil {
							t.Fatal(err)
						}
					case alias:
						if err := os.Symlink(backup, active); err != nil {
							t.Fatal(err)
						}
					}
				},
				Remediate: func() {
					if tc.fault != missing && tc.fault != absent {
						rename(target, other)
					}
					rename(backup, target)
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				if tc.fault == missing {
					if got, err := NewArchiveReader(dir).Range(at, at); err != nil || len(got) != 0 {
						t.Errorf("absent independent history returned %d rows: %v", len(got), err)
					}
				}
				for range 3 {
					batch := []Packet{archivePacket(at, "reject"), archivePacket(at, "also reject")}
					if failed, err := writer.WriteBatch(batch); !errors.Is(err, tc.want) || failed != uint64(len(batch)) {
						t.Errorf("replacement batch failed=%d: %v, want %v", failed, err, tc.want)
					}
				}
				if count := writer.Acknowledged(); count != 1 {
					t.Errorf("acknowledged %d frames while detached", count)
				}
				if _, err := writer.TotalBytes(); !errors.Is(err, tc.want) {
					t.Errorf("untrusted directory size returned %v", err)
				}
				if got, err := writer.HistoricalReader().Range(at, at); !errors.Is(err, tc.want) || len(got) != 0 {
					t.Errorf("historical read returned %d rows: %v", len(got), err)
				}
				if candidate != "" {
					checkUnrelatedArchive(t, dir, at.Add(-time.Second), candidate)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if after, err := os.ReadFile(active); err != nil || !bytes.Equal(after, original) {
					t.Errorf("appended while detached: %v", err)
				}
				if err := writer.Write(archivePacket(at, "recovered")); err != nil || writer.Acknowledged() != 2 {
					t.Errorf("recovery count %d: %v", writer.Acknowledged(), err)
				}
				want := 2
				if tc.rotate {
					want = 1
				}
				reader := session.Reader(dir)
				for _, read := range []func(time.Time, time.Time) ([]Packet, error){NewArchiveReader(dir).Range, writer.HistoricalReader().Range, reader.IndexedSnapshot()} {
					if read == nil {
						t.Fatal("missing index after recovery")
					}
					if rows, err := read(at, at); err != nil || len(rows) != want || rows[len(rows)-1].Summary != "recovered" {
						t.Errorf("after restoration: %v, %v", rows, err)
					}
				}
			}}}.Build()
			run(t)
		})
	}
}

// checkUnrelatedArchive verifies retention left the other writer's segment readable by its original name.
func checkUnrelatedArchive(t *testing.T, dir string, at time.Time, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Errorf("unrelated segment removed: %v", err)
	}
	rows, err := NewArchiveReader(dir).Range(at, at)
	if err != nil || len(rows) != 1 || rows[0].Summary != "unrelated" {
		t.Errorf("unrelated history changed: %v, %v", rows, err)
	}
}

// TestRetentionParentSwap switches two directories only between enumeration and metadata lookup.
func TestRetentionParentSwap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		replacement string
	}{
		{"larger", "unrelated oversized file"},
		{"smaller", "x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const segment = "tcpview-repeated.tv1"
			const original = "retained"
			parent := t.TempDir()
			dir := filepath.Join(parent, "active")
			other := filepath.Join(parent, "other")
			moved := filepath.Join(parent, "moved")
			fixtures := []struct{ path, data string }{{dir, original}, {other, tc.replacement}}
			for _, fixture := range fixtures {
				path, data := fixture.path, fixture.data
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
				root, err := os.OpenRoot(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := errors.Join(root.WriteFile(segment, []byte(data), 0o600), root.Close()); err != nil {
					t.Fatal(err)
				}
			}
			a, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			root, err := a.writerRoot()
			if err != nil {
				t.Fatal(err)
			}
			scan, err := openDirectoryScan(dir, root)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, scan.close)
			names, err := a.listing.names(scan.cursor)
			if err != nil || len(names) != 1 || names[0] != segment {
				t.Fatalf("names %v: %v", names, err)
			}
			rename := func(from, to string) {
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			verify := func(t *testing.T) {
				t.Helper()
				files, err := scan.inspectRetention(names, a.retention)
				if err != nil || len(files) != 1 || files[0].name != segment || files[0].size != int64(len(original)) {
					t.Errorf("wrong parent supplied retention metadata: %+v, %v", files, err)
				}
				files, err = scan.inspectRootEntries(names, nil)
				if err != nil || len(files) != 1 || files[0].info == nil || files[0].info.Size() != int64(len(original)) {
					t.Errorf("wrong parent supplied snapshot metadata: %+v, %v", files, err)
				}
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject:    func() { rename(dir, moved); rename(other, dir) },
				Remediate: func() { rename(dir, other); rename(moved, dir) },
			}}, During: []func(*testing.T){verify, func(t *testing.T) {
				if files, err := a.listFilesLocked(a.retention); !errors.Is(err, os.ErrInvalid) || files != nil {
					t.Errorf("listed a replacement parent: %v, %v", files, err)
				}
			}}, After: []func(*testing.T){verify, func(t *testing.T) {
				if err := a.verifyWriter(); err != nil {
					t.Fatalf("restored writer failed its final identity check: %v", err)
				}
				for _, fixture := range fixtures {
					path, want := fixture.path, fixture.data
					root, err := os.OpenRoot(path)
					if err != nil {
						t.Fatal(err)
					}
					got, err := root.ReadFile(segment)
					if err := errors.Join(err, root.Close()); err != nil || string(got) != want {
						t.Errorf("unexpected file change: %q, %v", got, err)
					}
				}
			}}}.Build()
			run(t)
		})
	}
}
