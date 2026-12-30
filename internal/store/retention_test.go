package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// retentionDirectory creates interleaved formats in reverse order to exercise chronological enumeration.
func retentionDirectory(t testing.TB, count int) string {
	t.Helper()
	dir := t.TempDir()
	for i := count; i > 0; i-- {
		suffix := archiveSuffix
		if i%2 == 0 {
			suffix = binarySuffix
		}
		name := fmt.Sprintf("%s%06d%s", archivePrefix, i, suffix)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("record"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// BenchmarkRetentionDirectory measures one directory scan independently of encoding and writes.
func BenchmarkRetentionDirectory(b *testing.B) {
	for _, count := range []int{32, 1024} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			dir := retentionDirectory(b, count)
			b.ReportAllocs()
			for b.Loop() {
				files, err := listArchiveFiles(dir)
				if err != nil || len(files) != count {
					b.Fatalf("got %d entries: %v", len(files), err)
				}
			}
		})
	}
}

// TestRetentionDirectory verifies ordering, sizes and file paths across both formats.
func TestRetentionDirectory(t *testing.T) {
	t.Parallel()
	const count = 1024
	dir := retentionDirectory(t, count)
	if err := os.Mkdir(filepath.Join(dir, "tcpview-directory.jsonl"), 0700); err != nil {
		t.Fatal(err)
	}
	files, err := listArchiveFiles(dir)
	if err != nil || len(files) != count {
		t.Fatalf("got %d entries: %v", len(files), err)
	}
	for i, file := range files {
		if file.path != filepath.Join(dir, file.name) || file.size != int64(len("record")) || i > 0 && files[i-1].name >= file.name {
			t.Fatalf("unexpected entry %d: %+v", i, file)
		}
	}
}

// mixedRetentionDirectory interleaves session files with other outputs that share a prefix or suffix.
func mixedRetentionDirectory(t testing.TB, count int) string {
	t.Helper()
	dir := retentionDirectory(t, count)
	const unrelated = 4096
	formats := [...]string{"tcpview-%06d.pcapng", "other-%06d.jsonl", "other-%06d.tv1", "tcpview-%06d.jsonl.tmp"}
	for i := range unrelated {
		name := fmt.Sprintf(formats[i%len(formats)], i)
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestRetentionCandidates limits metadata allocation to names eligible for inspection.
func TestRetentionCandidates(t *testing.T) {
	t.Parallel()
	const count = 32
	dir := mixedRetentionDirectory(t, count)
	files, err := listArchiveFiles(dir)
	if err != nil || len(files) != count || cap(files) != count {
		t.Fatalf("length %d capacity %d want %d: %v", len(files), cap(files), count, err)
	}
	names, err := archiveNames(dir)
	if err != nil || len(names) != count {
		t.Fatalf("sorted %d names want %d: %v", len(names), count, err)
	}
	for i, file := range files {
		if file.name != names[i] || file.size != int64(len("record")) {
			t.Fatalf("unexpected candidate %d: %s", i, file.name)
		}
	}
}

// BenchmarkRetentionMixed measures repeated scans when the directory also holds unrelated outputs.
func BenchmarkRetentionMixed(b *testing.B) {
	const count = 32
	dir := mixedRetentionDirectory(b, count)
	b.ReportAllocs()
	for b.Loop() {
		files, err := listArchiveFiles(dir)
		if err != nil || len(files) != count {
			b.Fatalf("got %d files: %v", len(files), err)
		}
	}
}

// BenchmarkRetentionWriter measures the scan on each batch after the first write.
func BenchmarkRetentionWriter(b *testing.B) {
	for _, count := range []int{32, 273, 1024} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			dir := retentionDirectory(b, count-1)
			writer, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				b.Fatal(err)
			}
			defer testsupport.Cleanup(b, writer.Close)
			if err := writer.Write(archivePacket(time.Unix(1, 0), "active")); err != nil {
				b.Fatal(err)
			}
			writer.mu.Lock()
			defer writer.mu.Unlock()
			for b.Loop() {
				if err := writer.enforceTotalCapLocked(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestRetentionStorage bounds reuse to the writer's storage and refreshes sizes even on a path hit.
func TestRetentionStorage(t *testing.T) {
	t.Parallel()
	const slots = 2
	for _, tc := range []struct {
		name  string
		count int
		reuse bool
	}{
		{"spare", slots - 1, true}, {"exact", slots, true}, {"overflow", slots + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, tc.count)
			names, err := archiveNames(dir)
			if err != nil {
				t.Fatal(err)
			}
			var scratch [slots]archiveFileInfo
			for i := range scratch {
				scratch[i] = archiveFileInfo{name: "stale", path: filepath.Join(dir, "stale")}
			}
			for _, size := range []int64{7, 100, 0} {
				path := filepath.Join(dir, names[0])
				if err := os.Truncate(path, size); err != nil {
					t.Fatal(err)
				}
				files, err := inspectArchiveEntries(dir, names, scratch[:])
				if err != nil || len(files) != tc.count {
					t.Fatalf("got %d entries: %v", len(files), err)
				}
				if (&files[0] == &scratch[0]) != tc.reuse || files[0].path != path || files[0].size != size || files[0].info.Size() != size {
					t.Fatalf("unexpected retention entry %+v", files[0])
				}
			}
		})
	}
}

// TestRetentionSnapshotStorage keeps a committed reader's metadata stable across later batches.
func TestRetentionSnapshotStorage(t *testing.T) {
	t.Parallel()
	writer, err := NewArchive(ArchiveOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	packet := archivePacket(time.Unix(1, 0), "first")
	if err := writer.Write(packet); err != nil {
		t.Fatal(err)
	}
	snapshot, err := writer.HistoricalReader().listCommitted()
	if err != nil || len(snapshot) != 1 {
		t.Fatalf("snapshot: %v, %d files", err, len(snapshot))
	}
	before := snapshot[0].size
	if err := writer.Write(packet); err != nil {
		t.Fatal(err)
	}
	if snapshot[0].size != before || writer.retention[0].size <= before {
		t.Fatalf("before %d, snapshot %d, current %d", before, snapshot[0].size, writer.retention[0].size)
	}
}

// TestRetentionGrowth checks repeated scans beyond the default retention window.
func TestRetentionGrowth(t *testing.T) {
	t.Parallel()
	const limit = 512
	for _, count := range []int{34, 273, limit, limit + 1} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			t.Parallel()
			dir := retentionDirectory(t, count-1)
			writer, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			if err := writer.Write(archivePacket(time.Unix(1, 0), "active")); err != nil {
				t.Fatal(err)
			}
			writer.mu.Lock()
			defer writer.mu.Unlock()
			if count > limit {
				if cap(writer.retention) > limit {
					t.Fatalf("retained excessive scratch %d", cap(writer.retention))
				}
				files, err := writer.listFilesLocked(writer.retention)
				if err != nil || len(files) != count {
					t.Fatalf("oversized list: got %d files: %v", len(files), err)
				}
				return
			}
			if len(writer.retention) < count {
				t.Fatalf("missing retention storage for %d files", count)
			}
			first := &writer.retention[0]
			const changed = 91
			if err := os.Truncate(first.path, changed); err != nil {
				t.Fatal(err)
			}
			if err := writer.enforceTotalCapLocked(); err != nil {
				t.Fatal(err)
			}
			if first != &writer.retention[0] || first.size != changed {
				t.Fatalf("stale or replaced retention storage: %d", first.size)
			}
		})
	}
}

// TestRetentionScanMetadata keeps output names independent of the directory supplying sizes and identities.
func TestRetentionScanMetadata(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		suffix string
	}{
		{"plain", ""},
		{"trailing separator", string(filepath.Separator)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, replaced := retentionDirectory(t, 1), retentionDirectory(t, 1)
			names, err := archiveNames(dir)
			if err != nil || len(names) != 1 {
				t.Fatalf("names %v: %v", names, err)
			}
			original, err := os.Lstat(filepath.Join(dir, names[0]))
			if err != nil {
				t.Fatal(err)
			}
			display := replaced + tc.suffix
			path := filepath.Join(replaced, names[0])
			if err := os.Truncate(path, 0); err != nil {
				t.Fatal(err)
			}
			root, err := OpenCaptureRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			// A directory name can point elsewhere even when the open directory is still valid.
			scan, err := openDirectoryScan(display, root)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, scan.close)
			if scan.path != display {
				t.Errorf("configured path %q changed to %q", display, scan.path)
			}
			files, err := scan.inspectRetention(names, nil)
			if err != nil || len(files) != 1 || files[0].path != path || files[0].size != original.Size() {
				t.Errorf("wrong parent supplied retention metadata: %+v, %v", files, err)
			}
			files, err = scan.inspectRootEntries(names, nil)
			if err != nil || len(files) != 1 || files[0].path != path || files[0].size != original.Size() || files[0].info == nil || !os.SameFile(original, files[0].info) {
				t.Errorf("wrong parent supplied snapshot metadata: %+v, %v", files, err)
			}
		})
	}
}

// TestRetentionScanClose exercises both open and close failures without leaking the parent.
func TestRetentionScanClose(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		closeParent bool
	}{
		{"closed root", true},
		{"closed cursor", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			root, err := OpenCaptureRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.closeParent {
				if err := root.Close(); err != nil {
					t.Fatal(err)
				}
			}
			scan, err := openDirectoryScan(dir, root)
			if tc.closeParent {
				if !errors.Is(err, os.ErrClosed) || scan.root != nil || scan.cursor != nil {
					t.Fatalf("accepted closed parent: %+v, %v", scan, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := scan.cursor.Close(); err != nil {
				t.Fatal(errors.Join(err, scan.close()))
			}
			if err := scan.close(); !errors.Is(err, os.ErrClosed) {
				t.Errorf("lost cursor close error: %v", err)
			}
			if _, err := root.Stat("."); !errors.Is(err, os.ErrClosed) {
				t.Errorf("leaked parent after cursor failure: %v", err)
			}
		})
	}
}
