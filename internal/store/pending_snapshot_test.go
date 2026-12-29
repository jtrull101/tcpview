package store

import (
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestPendingSnapshot freezes the committed prefix even when pending bytes reach disk.
func TestPendingSnapshot(t *testing.T) {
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
			at := time.Unix(1, 0)
			if err := writer.Write(archivePacket(at, "committed")); err != nil {
				t.Fatal(err)
			}
			buffer := []Packet{archivePacket(at, "pending"), archivePacket(at, "extra")}
			batch := buffer[:1]
			idx := session.index
			idx.beginBatch(writer.curPath, batch)
			reader := session.Reader(dir)
			if reader.PendingSnapshot(batch) == nil {
				t.Fatal("exact prefix unavailable")
			}
			for _, other := range [][]Packet{nil, {batch[0]}, buffer} {
				if reader.PendingSnapshot(other) != nil {
					t.Fatal("unrelated buffer accepted")
				}
			}
			if NewArchiveReader(dir).PendingSnapshot(batch) != nil || session.Reader(writer.curPath).PendingSnapshot(batch) != nil {
				t.Fatal("unverified reader accepted")
			}
			files, err := reader.listCommitted()
			if err != nil || len(files) != 1 {
				t.Fatal(files, err)
			}
			unknown := files[0]
			unknown.path += ".replaced"
			if idx.freezePrefix(append(files, unknown), batch) {
				t.Fatal("unowned segment accepted")
			}
			files[0].size--
			if idx.freezePrefix(files, batch) || idx.freezePrefix(nil, batch) {
				t.Fatal("truncated or missing prefix accepted")
			}

			if err := writer.appendLocked(&batch[0]); err != nil {
				t.Fatal(err)
			}
			if err := writer.curBuf.Flush(); err != nil {
				t.Fatal(err)
			}
			read := reader.PendingSnapshot(batch)
			if read == nil {
				t.Fatal("missing prefix")
			}
			if err := writer.rotateLocked(at); err != nil {
				t.Fatal(err)
			}
			if reader.PendingSnapshot(batch) != nil {
				t.Fatal("rotated batch accepted")
			}
			idx.endBatch()
			if reader.PendingSnapshot(batch) != nil {
				t.Fatal("stale batch accepted")
			}
			rows, err := read(at, at)
			if err != nil || len(rows) != 1 || rows[0].Summary != "committed" {
				t.Fatalf("committed prefix returned %d rows: %v", len(rows), err)
			}
		})
	}
}
