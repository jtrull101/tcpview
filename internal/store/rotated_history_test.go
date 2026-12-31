package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestRotatedHistory verifies cold lookups use only finalized writer generations.
func TestRotatedHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: NewArchiveSession(), Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			base := time.Unix(1700000000, 0).UTC()
			frames := make([]Packet, recordsPerGroup+1)
			for i := range frames {
				frames[i] = archivePacket(base.Add(time.Duration(i)*time.Second), "rotated")
			}
			if failed, err := writer.WriteBatch(frames); err != nil || failed != 0 {
				t.Fatal(failed, err)
			}
			path := writer.curPath
			writer.opts.MaxFileBytes = 1
			if err := writer.Write(archivePacket(base, "active")); err != nil {
				t.Fatal(err)
			}
			reader := writer.HistoricalReader()
			read := reader.Snapshot()
			if reader.history[writer.curPath].groups.Load() != nil {
				t.Fatal("active offsets published")
			}
			if groups := reader.history[path].bounds(); len(groups) != 2 || groups[1].count != 1 {
				t.Fatalf("cold groups: %v", groups)
			}
			at := frames[recordsPerGroup].Time
			got, err := read(at, at)
			if err != nil || len(got) != 1 || got[0].Summary != "rotated" {
				t.Fatalf("cold lookup %v: %v", got, err)
			}
			checkFallback := func() {
				t.Helper()
				fresh := writer.HistoricalReader()
				fresh.Snapshot()
				if fresh.history[path].groups.Load() != nil {
					t.Fatal("reused stale writer offsets")
				}
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, base, base); err != nil {
				t.Fatal(err)
			}
			checkFallback()
			if reader.history[path].bounds() != nil {
				t.Fatal("deferred read kept stale bounds")
			}
			if err := os.Truncate(path, 0); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
				t.Fatal(err)
			}
			checkFallback()
			if err := os.Rename(path, filepath.Join(dir, "old")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, make([]byte, before.Size()), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
				t.Fatal(err)
			}
			checkFallback()
		})
	}
}

// TestRotatedHistoryFallback checks failed final stats, wrong handles and incomplete group coverage.
func TestRotatedHistoryFallback(t *testing.T) {
	t.Parallel()
	idx := NewArchiveSession().index
	dir := t.TempDir()
	file, err := os.CreateTemp(dir, "owned")
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	path := file.Name()
	if err := idx.bind(file); err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("ab"); err != nil {
		t.Fatal(err)
	}
	idx.add(path, time.Unix(1, 0), 0, 1)
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.CreateTemp(dir, "other")
	if err != nil {
		t.Fatal(err)
	}
	idx.seal(path, other)
	if !os.SameFile(idx.owners[path].info, info) {
		t.Fatal("owner changed")
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	idx.seal(path, other)
	if !os.SameFile(idx.owners[path].info, info) {
		t.Fatal("lost owner after failed stat")
	}
	idx.seal(path, file)
	entry := &historicalFile{path: path, info: info}
	idx.seedHistory(entry)
	if entry.groups.Load() != nil {
		t.Fatal("published incomplete groups")
	}
	idx.forget(path)
	idx.seedHistory(entry)
	if entry.groups.Load() != nil {
		t.Fatal("published evicted groups")
	}
}

// BenchmarkRotatedHistory compares fresh readers over the same two on-disk generations.
func BenchmarkRotatedHistory(b *testing.B) {
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		b.Run(tc.name, func(b *testing.B) {
			dir := b.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: NewArchiveSession(), Binary: tc.binary})
			if err != nil {
				b.Fatal(err)
			}
			defer testsupport.Cleanup(b, writer.Close)
			const count = 16 * recordsPerGroup
			base := time.Unix(1700000000, 0).UTC()
			frames := make([]Packet, count)
			raw := make([]byte, 1024)
			for i := range frames {
				frames[i] = Packet{Time: base.Add(time.Duration(i) * time.Microsecond), Raw: raw, Length: len(raw)}
			}
			if failed, err := writer.WriteBatch(frames); err != nil || failed != 0 {
				b.Fatal(failed, err)
			}
			writer.opts.MaxFileBytes = 1
			if err := writer.Write(archivePacket(base, "active")); err != nil {
				b.Fatal(err)
			}
			at := frames[count/2].Time
			for _, reader := range []struct {
				name string
				open func() *ArchiveReader
			}{
				{"directory", func() *ArchiveReader { return NewArchiveReader(dir) }},
				{"committed", writer.HistoricalReader},
			} {
				b.Run(reader.name, func(b *testing.B) {
					for b.Loop() {
						got, err := reader.open().Range(at, at)
						if err != nil || len(got) != 1 || !got[0].Time.Equal(at) {
							b.Fatal(len(got), err)
						}
					}
				})
			}
		})
	}
}

// BenchmarkActivePoint compares one-frame lookups in the same unsealed segment.
func BenchmarkActivePoint(b *testing.B) {
	const segmentLimit = 129 << 20
	const frameBytes = 1066
	dir := b.TempDir()
	session := NewArchiveSession()
	writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true, MaxFileBytes: segmentLimit})
	if err != nil {
		b.Fatal(err)
	}
	defer testsupport.Cleanup(b, writer.Close)
	const count = 100000
	packets := make([]Packet, count)
	base := time.Unix(1700000000, 0)
	raw := make([]byte, frameBytes)
	for i := range packets {
		packets[i] = Packet{Time: base.Add(time.Duration(i) * time.Microsecond), Raw: raw, Length: len(raw)}
	}
	if failed, err := writer.WriteBatch(packets); failed != 0 || err != nil {
		b.Fatal(failed, err)
	}
	at := packets[count/2].Time
	for _, tc := range []struct {
		name   string
		reader func() *ArchiveReader
	}{
		{"all", writer.HistoricalReader}, {"session", func() *ArchiveReader { return session.Reader(dir) }},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				got, err := tc.reader().Range(at, at)
				if err != nil || len(got) != 1 || !got[0].Time.Equal(at) {
					b.Fatal(len(got), err)
				}
			}
		})
	}
}
