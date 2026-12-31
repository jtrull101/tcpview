package store

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestArchiveCanceledSnapshot checks independent cancellation after freezing every rewind boundary.
func TestArchiveCanceledSnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{
		{"JSONL", false}, {"binary", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			w, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, w.Close)
			at := time.Unix(1, 0)
			p := archivePacket(at, "committed")
			if err := w.Write(p); err != nil {
				t.Fatal(err)
			}
			committed := session.Reader(dir)
			history := NewArchiveReader(dir)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			query := committed.WithContext(ctx)
			historical := history.WithContext(ctx)
			writerView, count := w.HistoricalReader().WithContext(ctx).SnapshotWithCount()
			if count != 1 {
				t.Fatal(count)
			}
			pending := []Packet{archivePacket(at, "pending")}
			session.index.beginBatch(w.curPath, pending)
			reads := []struct {
				name string
				read func(time.Time, time.Time) ([]Packet, error)
			}{
				{"session", query.Snapshot()},
				{"indexed", query.IndexedSnapshot()},
				{"pending", query.PendingSnapshot(pending)},
				{"history", historical.Snapshot()},
				{"writer", writerView},
				{"empty", NewArchiveReader(t.TempDir()).WithContext(ctx).Snapshot()},
			}
			session.index.endBatch()
			unaffected := committed.Snapshot()
			cancel()
			for _, read := range reads {
				if read.read == nil {
					t.Fatalf("missing %s snapshot", read.name)
				}
				if frames, err := read.read(at, at); !errors.Is(err, context.Canceled) || frames != nil {
					t.Fatalf("%s produced %d packets after cancellation: %v", read.name, len(frames), err)
				}
			}
			if frames, err := unaffected(at, at); err != nil || len(frames) != 1 || frames[0].Summary != p.Summary {
				t.Fatalf("sibling read returned %v, %v", frames, err)
			}
			h := history.history[w.curPath]
			if h == nil || h.groups.Load() != nil {
				t.Fatal("lost the shared cache or published canceled history")
			}
			if frames, err := history.Range(at, at); err != nil || len(frames) != 1 || len(h.bounds()) != 1 {
				t.Fatalf("uncanceled history could not warm the cache: %v %v", frames, err)
			}
		})
	}
}

// TestCanceledIndexedRange exercises the parallel and historical file paths independently of UI admission.
func TestCanceledIndexedRange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
		rows   int
	}{
		{"JSONL", false, parallelJSONRecords}, {"binary", true, parallelBinaryRecords},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			w, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, w.Close)
			at := time.Unix(1, 0)
			frames := make([]Packet, tc.rows)
			for i := range frames {
				frames[i] = archivePacket(at, "record")
			}
			if n, err := w.WriteBatch(frames); n != 0 || err != nil {
				t.Fatal(n, err)
			}
			reader := session.Reader(dir)
			files, err := reader.listCommitted()
			if err != nil || len(files) != 1 {
				t.Fatal(len(files), err)
			}
			if err := session.index.snapshot(files); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, skipped, err := files[0].readRange(ctx, at, at, nil); !errors.Is(err, context.Canceled) || got != nil || skipped != 0 {
				t.Fatalf("canceled indexed range yielded %d records, %d skipped: %v", len(got), skipped, err)
			}
			h := &historicalFile{path: files[0].path, info: files[0].info}
			if got, skipped, err := h.readHistorical(ctx, &packetWindow{from: at, to: at}); !errors.Is(err, context.Canceled) || got != nil || skipped != 0 || h.groups.Load() != nil {
				t.Fatalf("canceled historical range yielded %d records, %d skipped: %v", len(got), skipped, err)
			}
			if got, err := reader.Range(at, at); len(got) != tc.rows || err != nil {
				t.Fatalf("after cancellation read %d records: %v", len(got), err)
			}
		})
	}
}

// stalledSegment stops a sequential decoder inside its first physical read.
type stalledSegment struct {
	file             io.ReaderAt
	entered, release chan struct{}
	calls            int
}

// ReadAt lets a test cancel after entry but before the decoder requests the next buffer.
func (s *stalledSegment) ReadAt(p []byte, off int64) (int, error) {
	s.calls++
	if s.calls == 1 {
		close(s.entered)
		<-s.release
	}
	return s.file.ReadAt(p, off)
}

// TestArchiveCancelDuringRead allows a blocked system call to finish without reading another buffer.
func TestArchiveCancelDuringRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, w.Close)
			at := time.Unix(1, 0)
			p := archivePacket(at, "large")
			const frameSize = 256 << 10
			p.Raw = make([]byte, frameSize)
			if failed, err := w.WriteBatch([]Packet{archivePacket(at, "prefix"), p}); err != nil || failed != 0 {
				t.Fatal(failed, err)
			}
			f, err := os.Open(w.curPath)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, f.Close)
			stalled := &stalledSegment{file: f, entered: make(chan struct{}), release: make(chan struct{})}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan struct{})
			var got []Packet
			var skipped int
			var readErr error
			check := func(t *testing.T) {
				t.Helper()
				frames, err := w.HistoricalReader().Range(at, at)
				if err != nil || len(frames) != 2 || len(frames[1].Raw) != frameSize {
					t.Fatalf("independent read: %d %v", len(frames), err)
				}
			}
			scenario := chaos.Builder{Name: "stalled physical read", Faults: []chaos.Fault{{
				Inject: func() {
					go func() {
						defer close(done)
						got, skipped, readErr = decodeRange(archiveInput{ctx: ctx, file: stalled}, w.curPath, 0, w.curBytes, nil, nil)
					}()
					select {
					case <-stalled.entered:
						cancel()
					case <-done:
						t.Fatalf("read finished before the stall: %v", readErr)
					}
				},
				Remediate: func() { close(stalled.release); <-done },
			}}, During: []func(*testing.T){check}, After: []func(*testing.T){func(t *testing.T) {
				if !errors.Is(readErr, context.Canceled) || got != nil || skipped != 0 || stalled.calls != 1 {
					t.Fatalf("canceled decode returned %d records, %d skipped, %d reads: %v", len(got), skipped, stalled.calls, readErr)
				}
				check(t)
			}}}
			scenario.Build()(t)
		})
	}
}
