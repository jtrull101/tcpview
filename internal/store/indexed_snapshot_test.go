package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
	defer writer.Close()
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
