package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestIndexedSnapshot rejects unreadable, unowned and incompletely indexed generations.
func TestIndexedSnapshot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	session := NewArchiveSession()
	writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	at := time.Unix(1, 0)
	if err := writer.Write(archivePacket(at, "committed")); err != nil {
		t.Fatal(err)
	}
	reader := session.Reader(dir)
	if reader.IndexedSnapshot() == nil {
		t.Fatal("missing committed snapshot")
	}
	if session.Reader(writer.curPath).IndexedSnapshot() != nil {
		t.Fatal("accepted regular file as directory")
	}
	if NewArchiveReader(dir).IndexedSnapshot() != nil {
		t.Fatal("accepted directory reader")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := listArchiveFiles(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	path := files[0].path
	if err := os.Truncate(path, files[0].size-1); err != nil {
		t.Fatal(err)
	}
	if reader.IndexedSnapshot() != nil {
		t.Fatal("accepted partial record")
	}
	if err := os.Rename(path, filepath.Join(dir, "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, files[0].size), 0600); err != nil {
		t.Fatal(err)
	}
	if reader.IndexedSnapshot() != nil {
		t.Fatal("accepted replacement")
	}
}

// TestSealedSnapshot shares rotated bounds but keeps the next append out of deferred reads.
func TestSealedSnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			stamp := time.Unix(1, 0).UTC()
			const groups = 3
			frames := make([]Packet, (groups-1)*recordsPerGroup+1)
			for i := range frames {
				frames[i] = archivePacket(stamp, "rotated")
			}
			if failed, err := writer.WriteBatch(frames); err != nil || failed != 0 {
				t.Fatal(failed, err)
			}
			sealed := writer.curPath
			idx := session.index
			// Give the index spare capacity independently of the runtime's growth policy.
			idx.files[sealed] = slices.Grow(idx.files[sealed], 1)
			limit := writer.opts.MaxFileBytes
			writer.opts.MaxFileBytes = 1
			if err := writer.Write(archivePacket(stamp, "active")); err != nil {
				t.Fatal(err)
			}
			writer.opts.MaxFileBytes = limit
			reader := session.Reader(dir)
			files, err := reader.listCommitted()
			if err != nil || len(files) != 2 {
				t.Fatal(files, err)
			}
			orderRotations(files)
			if err := idx.snapshot(files); err != nil {
				t.Fatal(err)
			}
			old, live := files[0].groups, files[1].groups
			if len(old) != groups || &old[0] != &idx.files[sealed][0] {
				t.Fatal("copied sealed index")
			}
			if cap(old) != len(old) {
				t.Fatal("exposed spare index capacity")
			}
			if len(live) != 1 || &live[0] == &idx.files[writer.curPath][0] {
				t.Fatal("shared active index")
			}
			if err := writer.Write(archivePacket(stamp, "later")); err != nil {
				t.Fatal(err)
			}
			if writer.curPath != files[1].path || idx.files[writer.curPath][0].count != 2 {
				t.Fatal("append missed the active group")
			}
			idx.forget(sealed)
			if live[0].count != 1 || old[groups-1].count != 1 {
				t.Fatal("changed frozen groups")
			}
			got, err := reader.readWindow(files, stamp, stamp)
			if err != nil || len(got) != len(frames)+1 || got[len(frames)].Summary != "active" {
				t.Fatalf("deferred window returned %d packets: %v", len(got), err)
			}
		})
	}
}

// TestSnapshotSealRecovery requires explicit finalization even when the initial size matches.
func TestSnapshotSealRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		closed bool
	}{{"wrong owner", false}, {"closed handle", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			f, err := os.CreateTemp(dir, "owner")
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, f.Close)
			if _, err := f.WriteString("a"); err != nil {
				t.Fatal(err)
			}
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			path := f.Name()
			idx := NewArchiveSession().index
			if err := idx.bind(f); err != nil {
				t.Fatal(err)
			}
			idx.add(path, time.Unix(1, 0), 0, 1)
			other, err := os.CreateTemp(dir, "wrong")
			if err != nil {
				t.Fatal(err)
			}
			if tc.closed {
				if err := other.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				defer testsupport.Cleanup(t, other.Close)
			}
			check := func(sealed bool) func(*testing.T) {
				return func(t *testing.T) {
					files := []archiveFileInfo{{path: path, info: info, size: info.Size()}}
					idx.prune(files)
					if err := idx.snapshot(files); err != nil {
						t.Fatal(err)
					}
					if groups := files[0].groups; len(groups) != 1 || (&groups[0] == &idx.files[path][0]) != sealed {
						t.Errorf("wrong snapshot storage for sealed=%v", sealed)
					}
					entry := historicalFile{path: path, info: info}
					idx.seedHistory(&entry)
					if (entry.groups.Load() != nil) != sealed {
						t.Errorf("wrong history storage for sealed=%v", sealed)
					}
				}
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() { idx.seal(path, other) }, Remediate: func() { idx.seal(path, f) },
			}}, During: []func(*testing.T){check(false)}, After: []func(*testing.T){check(true)}}.Build()
			run(t)
		})
	}
}

// BenchmarkIndexSnapshot isolates the time holding the writer's index lock.
// One byte per synthetic record preserves the real group count and file identities.
func BenchmarkIndexSnapshot(b *testing.B) {
	const framesPerSecond, averageRecordBytes = 100_000, 1145
	opts := ArchiveOptions{HDD: true}.withDefaults()
	perFile := int(opts.MaxFileBytes / averageRecordBytes)
	for _, tc := range []struct {
		name   string
		frames int
	}{
		{"active", framesPerSecond},
		{"minute", 60 * framesPerSecond},
		{"soak", 300 * framesPerSecond},
	} {
		b.Run(tc.name, func(b *testing.B) {
			dir := b.TempDir()
			idx := NewArchiveSession().index
			var files []archiveFileInfo
			for remaining := tc.frames; remaining > 0; remaining -= perFile {
				f, err := os.CreateTemp(dir, "segment")
				if err != nil {
					b.Fatal(err)
				}
				if err := idx.bind(f); err != nil {
					b.Fatal(err)
				}
				count := min(remaining, perFile)
				if err := f.Truncate(int64(count)); err != nil {
					b.Fatal(err)
				}
				path := f.Name()
				for start := 0; start < count; start += recordsPerGroup {
					end := min(start+recordsPerGroup, count)
					idx.files[path] = append(idx.files[path], recordGroup{
						start: int64(start), end: int64(end), count: end - start,
					})
				}
				if remaining > perFile {
					idx.seal(path, f)
				}
				info, err := f.Stat()
				if err != nil {
					b.Fatal(err)
				}
				if err := f.Close(); err != nil {
					b.Fatal(err)
				}
				files = append(files, archiveFileInfo{path: path, info: info, size: info.Size()})
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := idx.snapshot(files); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
