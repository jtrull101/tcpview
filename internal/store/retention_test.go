package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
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
