package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestJoinedWindow limits the final backing array to a single reservation across many small segments.
func TestJoinedWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
		cold   bool
	}{
		{"JSONL", false, false}, {"binary", true, false},
		{"cold JSONL", false, true}, {"cold binary", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary, MaxFileBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := writer.Close(); err != nil {
					t.Error(err)
				}
			})
			const segments = 17
			stamp := time.Unix(1700000000, 0).UTC()
			for i := range segments {
				p := archivePacket(stamp, "tie")
				p.Raw = []byte{byte(i)}
				if err := writer.Write(p); err != nil {
					t.Fatal(err)
				}
			}
			reader := session.Reader(dir)
			if tc.cold {
				reader = NewArchiveReader(dir)
			}
			files, err := reader.listCommitted()
			if err != nil || len(files) != segments {
				t.Fatalf("expected %d segments, got %d: %v", segments, len(files), err)
			}
			rows, err := reader.Range(stamp, stamp)
			if err != nil || len(rows) != segments {
				t.Fatalf("got %d packets: %v", len(rows), err)
			}
			for i, p := range rows {
				if !bytes.Equal(p.Raw, []byte{byte(i)}) {
					t.Fatalf("capture order lost at %d", i)
				}
			}
			if !tc.cold && cap(rows) != segments {
				t.Fatalf("live window retained %d slots for %d segments", cap(rows), segments)
			}
			if limit := cap(slices.Grow([]Packet(nil), len(rows))); cap(rows) > limit {
				t.Fatalf("window retained %d slots, one reservation needs %d", cap(rows), limit)
			}
		})
	}
}

// TestSessionClockJumps verifies inclusive windows across nonmonotonic segment rotations.
func TestSessionClockJumps(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			at := time.Unix(1700000000, 0).UTC()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			for i, second := range []int{10, 0, 40, 20, 30} {
				p := archivePacket(at.Add(time.Duration(second)*time.Second), "frame")
				p.Length = i + 1
				if i == 3 {
					writer.opts.MaxFileBytes = 1
				}
				if err := writer.Write(p); err != nil {
					t.Fatal(err)
				}
			}
			reader := session.Reader(dir)
			for i, second := range []int{10, 0, 40, 20, 30} {
				when := at.Add(time.Duration(second) * time.Second)
				got, err := reader.Range(when, when)
				if err != nil || len(got) != 1 || got[0].Length != i+1 {
					t.Errorf("second %d: got %d frames: %v", second, len(got), err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			// An earlier legacy filename cannot bound a session's first timestamp.
			writeArchiveFile(t, dir, at.Add(5*time.Second), "corrupt legacy line")
			historical := NewArchiveReader(dir)
			for _, row := range []struct{ second, length int }{{0, 2}, {40, 3}} {
				when := at.Add(time.Duration(row.second) * time.Second)
				got, err := historical.Range(when, when)
				var corrupt *CorruptLinesError
				if row.second == 40 {
					if !errors.As(err, &corrupt) || corrupt.Lines != 1 {
						t.Errorf("expected legacy corruption warning, got %v", err)
					}
				} else if err != nil {
					t.Error(err)
				}
				if len(got) != 1 || got[0].Length != row.length {
					t.Errorf("after restart at %d: got %d frames: %v", row.second, len(got), err)
				}
			}
		})
	}
}

// indexedFile assigns a real file identity to a synthetic range without changing its byte bounds.
func indexedFile(t *testing.T, idx *sessionIndex, path string, size int64) archiveFileInfo {
	t.Helper()
	info := idx.owners[path].info
	if info == nil {
		f, err := os.CreateTemp(t.TempDir(), "owner")
		if err != nil {
			t.Fatal(err)
		}
		defer testsupport.Cleanup(t, f.Close)
		info, err = f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		idx.owners[path] = segmentOwner{info: info}
	}
	return archiveFileInfo{path: path, size: size, info: info}
}

// TestIndexSnapshotIsolation models rotation after the directory scan and before copying bounds.
func TestIndexSnapshotIsolation(t *testing.T) {
	t.Parallel()
	idx := NewArchiveSession().index
	at := time.Unix(1700000000, 0)
	idx.add("first", at, 0, 10)
	files := []archiveFileInfo{indexedFile(t, idx, "first", 10)}
	idx.add("second", at, 0, 20)
	if err := idx.snapshot(files); err != nil {
		t.Fatal(err)
	}
	idx.add("first", at.Add(time.Second), 10, 30)
	if len(files[0].groups) != 1 || files[0].groups[0].end != 10 {
		t.Fatal("deferred query followed append")
	}
	later := []archiveFileInfo{indexedFile(t, idx, "second", 20)}
	if err := idx.snapshot(later); err != nil {
		t.Fatal(err)
	}
	if len(later[0].groups) != 1 {
		t.Fatal("stale snapshot discarded the subsequent rotation")
	}
}

// TestIndexBounds checks exact group cuts and a conservative fallback on size mismatch.
func TestIndexBounds(t *testing.T) {
	t.Parallel()
	const groups = 3
	idx := NewArchiveSession().index
	at := time.Unix(1700000000, 0)
	timeFor := func(i int) time.Time { return at.Add(time.Duration(i) * time.Second) }
	for i := range recordsPerGroup * groups {
		idx.add("segment", timeFor(i), int64(i), int64(i+1))
	}
	files := []archiveFileInfo{indexedFile(t, idx, "segment", recordsPerGroup*groups), indexedFile(t, idx, "segment", 1), indexedFile(t, idx, "unknown", 1)}
	if err := idx.snapshot(files); err != nil {
		t.Fatal(err)
	}
	if len(files[0].groups) != groups || len(files[1].groups) != 0 || len(files[2].groups) != 0 {
		t.Fatal("unexpected index coverage")
	}
	for _, tc := range []struct {
		name       string
		from, to   int
		start, end int64
		found      bool
	}{
		{"before", -1, -1, 0, 0, false}, {"first", 0, 0, 0, 256, true}, {"last", 767, 767, 512, 768, true},
		{"boundary", 255, 256, 0, 512, true}, {"middle", 256, 511, 256, 512, true}, {"all", 0, 767, 0, 768, true}, {"after", 768, 770, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			start, end, ok := files[0].span(timeFor(tc.from), timeFor(tc.to))
			if start != tc.start || end != tc.end || ok != tc.found {
				t.Fatalf("got %d..%d %t", start, end, ok)
			}
		})
	}
	idx.add("segment", at, 0, 5)
	idx.add("expired", at, 0, 3)
	idx.add("retired", at, 0, 8)
	idx.prune([]archiveFileInfo{{path: "segment"}, {path: "foreign"}})
	if len(idx.files) != 1 || len(idx.files["segment"]) != 1 || idx.files["segment"][0].end != 5 {
		t.Fatal("stale segment bounds")
	}
	idx.forget("segment")
	if len(idx.files) != 0 {
		t.Fatal("retired index retained")
	}
}

// TestIndexReplacement catches another writer evicting one segment and creating one of its own.
func TestIndexReplacement(t *testing.T) {
	t.Parallel()
	idx := NewArchiveSession().index
	at := time.Unix(1700000000, 0)
	idx.add("expired", at, 0, 10)
	idx.add("current", at, 0, 20)
	idx.prune([]archiveFileInfo{{path: "current"}, {path: "foreign"}})
	if len(idx.files) != 1 || len(idx.files["current"]) != 1 {
		t.Fatal("equal directory counts concealed an eviction")
	}
}

// TestIndexedShortRead rejects a truncated file even when the requested section is entirely gone.
func TestIndexedShortRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	session := NewArchiveSession()
	a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000000, 0)
	if err := a.Write(archivePacket(at, "retained")); err != nil {
		t.Fatal(err)
	}
	path := a.cur.Name()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	read := session.Reader(dir).Snapshot()
	historical := NewArchiveReader(dir).Snapshot()
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := read(at, at); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("silent loss after snapshot: %v", err)
	}
	if _, err := historical(at, at); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("silent historical loss: %v", err)
	}
}

// TestIndexedRecovery proves narrow reads avoid unrelated damage and full reads reveal it.
func TestIndexedRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			a, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary, Session: session})
			if err != nil {
				t.Fatal(err)
			}
			const count = recordsPerGroup * 3
			base := time.Unix(1700000000, 0)
			frames := make([]Packet, count)
			for i := range frames {
				frames[i] = archivePacket(base.Add(time.Duration(i)*time.Millisecond), "payload")
			}
			if failed, err := a.WriteBatch(frames); err != nil || failed != 0 {
				t.Fatalf("write %d: %v", failed, err)
			}
			path := a.cur.Name()
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			damaged := bytes.Clone(data)
			damaged[0] ^= 1
			damaged[len(damaged)-2] ^= 1
			read := session.Reader(dir).Snapshot()
			historical := NewArchiveReader(dir).Snapshot()
			committed := a.HistoricalReader().Snapshot()
			replace := func(body []byte) func() {
				return func() {
					if err := os.WriteFile(path, body, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			run := chaos.Builder{Name: "corrupt outer groups", Faults: []chaos.Fault{{Inject: replace(damaged), Remediate: replace(data)}},
				During: []func(*testing.T){func(t *testing.T) {
					at := frames[recordsPerGroup].Time
					got, err := read(at, at)
					if err != nil || len(got) != 1 || !got[0].Time.Equal(at) {
						t.Fatalf("narrow read decoded outside its group: %d, %v", len(got), err)
					}
					var corrupt *CorruptLinesError
					if _, err := read(base, frames[count-1].Time); !errors.As(err, &corrupt) {
						t.Fatalf("missing corruption warning: %v", err)
					}
					if _, err := historical(base, frames[count-1].Time); !errors.As(err, &corrupt) {
						t.Fatalf("missing historical corruption warning: %v", err)
					}
					if _, err := committed(base, frames[count-1].Time); !errors.As(err, &corrupt) {
						t.Fatalf("missing committed corruption warning: %v", err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					got, err := read(base, frames[count-1].Time)
					if err != nil || len(got) != count {
						t.Fatalf("restored %d: %v", len(got), err)
					}
					if got, err := historical(base, frames[count-1].Time); err != nil || len(got) != count {
						t.Fatalf("historical recovery %d: %v", len(got), err)
					}
					if got, err := committed(base, frames[count-1].Time); err != nil || len(got) != count {
						t.Fatalf("committed recovery %d: %v", len(got), err)
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// TestIndexLiveLoad exercises concurrent deferred queries and rotation with 1 KiB frames.
func TestIndexLiveLoad(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	session := NewArchiveSession()
	a, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true, Session: session, MaxFileBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	const batches = 64
	const count = 1024
	const deadline = 10 * time.Second
	base := time.Unix(1700000000, 0)
	raw := make([]byte, 1024)
	reader := session.Reader(dir)
	start := time.Now()
	writeLoadPrefix(t, a, base)
	var previous <-chan error
	for batch := range batches {
		frames := make([]Packet, count)
		for i := range frames {
			frames[i] = Packet{Time: base.Add(time.Duration(batch*count+i) * time.Microsecond), Raw: raw, Length: len(raw)}
		}
		if failed, err := a.WriteBatch(frames); err != nil || failed != 0 {
			t.Fatalf("write %d: %v", failed, err)
		}
		if previous != nil {
			if err := <-previous; err != nil {
				t.Fatal(err)
			}
		}
		read := reader.Snapshot()
		result := make(chan error, 1)
		previous = result
		go func() {
			got, err := read(frames[0].Time, frames[count-1].Time)
			if err == nil && len(got) != count {
				err = errors.New("incomplete indexed window")
			}
			result <- err
		}()
	}
	if err := <-previous; err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	t.Logf("%d indexed writes and reads in %s", count*batches, elapsed)
	if elapsed > deadline {
		t.Fatalf("load exceeded %s", deadline)
	}
}

// TestHistoricalLoad checks complete recovery across many rotated segments without a live index.
func TestHistoricalLoad(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		session ArchiveSession
	}{
		{"numbered", ArchiveSession{}},
		{"session", NewArchiveSession()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkHistoricalLoad(t, tc.session)
		})
	}
}

// checkHistoricalLoad verifies cold readback and concurrent indexed lookups within the same budget.
func checkHistoricalLoad(t *testing.T, session ArchiveSession) {
	t.Helper()
	dir := t.TempDir()
	const count = 32768
	const deadline = 10 * time.Second
	writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true, MaxFileBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	defer testsupport.Cleanup(t, writer.Close)
	writeLoadPrefix(t, writer, base)
	raw := make([]byte, 1024)
	frames := make([]Packet, count)
	for i := range frames {
		frames[i] = Packet{Time: base.Add(time.Duration(count-i) * time.Microsecond), Raw: raw, Length: len(raw)}
	}
	if failed, err := writer.WriteBatch(frames); err != nil || failed != 0 {
		t.Fatalf("write %d: %v", failed, err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	reader := NewArchiveReader(dir)
	got, err := reader.Range(base, frames[0].Time)
	if err != nil || len(got) != count {
		t.Fatalf("historical load %d: %v", len(got), err)
	}
	for i, p := range got {
		if !p.Time.Equal(frames[count-1-i].Time) || !bytes.Equal(p.Raw, raw) {
			t.Fatalf("wrong frame %d", i)
		}
	}
	cold := time.Since(start)
	const queries = 64
	results := make(chan error, queries)
	for i := range queries {
		at := frames[i*(count/queries)].Time
		go func() {
			got, err := reader.Range(at, at)
			if err == nil && (len(got) != 1 || !got[0].Time.Equal(at)) {
				err = errors.New("wrong historical window")
			}
			results <- err
		}()
	}
	for range queries {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	t.Logf("cold scan %v, %d concurrent windows %v", cold, queries, time.Since(start)-cold)
	if elapsed := time.Since(start); elapsed > deadline {
		t.Fatalf("historical read took %s", elapsed)
	}
}

// TestRebuiltGroups compares reconstructed offsets with the original writer across both formats.
func TestRebuiltGroups(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Session: session, Dir: dir, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			base := time.Unix(1700000000, 0).UTC()
			frames := make([]Packet, recordsPerGroup*3)
			for i := range frames {
				frames[i] = archivePacket(base.Add(time.Duration(i)*time.Millisecond), "test")
			}
			if failed, err := writer.WriteBatch(frames); failed != 0 || err != nil {
				t.Fatalf("write %d: %v", failed, err)
			}
			path := writer.cur.Name()
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			reader := NewArchiveReader(dir)
			at := frames[recordsPerGroup].Time
			for range 2 {
				got, err := reader.Range(at, at)
				if err != nil || len(got) != 1 || !got[0].Time.Equal(at) {
					t.Fatalf("window got %d: %v", len(got), err)
				}
			}
			groups := reader.history[path].bounds()
			want := session.index.files[path]
			if len(groups) != 3 {
				t.Fatalf("got %d groups", len(groups))
			}
			for i, g := range groups {
				w := want[i]
				if g.start != w.start || g.end != w.end || g.count != w.count || !g.first.Equal(w.first) || !g.last.Equal(w.last) {
					t.Fatalf("group %d got %+v want %+v", i, g, w)
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if got, err := reader.Range(at, at); err != nil || len(got) != 0 || len(reader.history) != 0 {
				t.Fatalf("retained expired segment: %v", err)
			}
		})
	}
}

// TestHistoryGeneration checks a deferred query cannot publish another generation's bounds.
func TestHistoryGeneration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := time.Unix(1700000000, 0).UTC()
	later := at.Add(time.Hour)
	path := filepath.Join(dir, archivePrefix+at.Format(archiveTimeLayout)+NewArchiveSession().suffix+archiveSuffix)
	write := func(when, mtime time.Time) {
		data := []byte(packetLine(t, when, "packet") + "\r\n")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	write(at, at)
	r := NewArchiveReader(dir)
	read := r.Snapshot()
	check := func(want time.Time) {
		got, err := read(want, want)
		if err != nil || len(got) != 1 || !got[0].Time.Equal(want) {
			t.Fatalf("expected %v got %d: %v", want, len(got), err)
		}
	}
	check(at)
	original := r.history[path]
	write(later, later)
	check(later)
	write(at, at)
	check(at)
	write(later, later)
	read = r.Snapshot()
	check(later)
	if r.history[path] == original {
		t.Fatal("retained rewritten bounds")
	}
	replacement := filepath.Join(dir, "replacement")
	if err := os.Rename(path, replacement); err != nil {
		t.Fatal(err)
	}
	write(at, later)
	check(at)
	previous := r.history[path]
	read = r.Snapshot()
	check(at)
	if r.history[path] == previous {
		t.Fatal("retained replaced file")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got, err := read(at, at); err != nil || len(got) != 0 {
		t.Fatalf("eviction: %d %v", len(got), err)
	}
}

// TestHistoryPartialScan keeps damage visible on repeated queries outside the valid records.
func TestHistoryPartialScan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := time.Unix(1700000000, 0).UTC()
	path := filepath.Join(dir, archivePrefix+base.Format(archiveTimeLayout)+NewArchiveSession().suffix+archiveSuffix)
	line := packetLine(t, base, "packet")
	if err := os.WriteFile(path, []byte(line+"\r\ndamaged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reader := NewArchiveReader(dir)
	for _, at := range []time.Time{base, base.Add(time.Second)} {
		_, err := reader.Range(at, at)
		var damaged *CorruptLinesError
		if !errors.As(err, &damaged) || damaged.Lines != 1 {
			t.Fatalf("lost corruption warning: %v", err)
		}
	}
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := reader.Range(base, base); err != nil || len(got) != 1 {
		t.Fatalf("repair got %d: %v", len(got), err)
	}
	bounds := reader.history[path].bounds()
	if len(bounds) != 1 || bounds[0].end != int64(len(line)) {
		t.Fatalf("unterminated final line: %v", bounds)
	}
}

// TestCommittedHistory checks that a deferred directory snapshot stops at the writer's batch boundary.
func TestCommittedHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			at := time.Unix(1700000000, 0)
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: NewArchiveSession(), Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			writeArchiveFile(t, dir, at, packetLine(t, at, "legacy"))
			reader := writer.HistoricalReader()
			for i := range 2 {
				if err := writer.Write(archivePacket(at.Add(time.Second), "current")); err != nil {
					t.Fatal(err)
				}
				read := reader.Snapshot()
				if err := writer.Write(archivePacket(at.Add(time.Second), "later")); err != nil {
					t.Fatal(err)
				}
				got, err := read(at, at.Add(time.Second))
				if err != nil || len(got) != 2*i+2 || got[0].Summary != "legacy" || got[len(got)-1].Summary != "current" {
					t.Fatalf("batch %d: %d records: %v", i, len(got), err)
				}
			}
			// Simulate a directory listing lagging behind the writer's acknowledged length.
			writer.curBytes++
			if _, err := reader.Range(at, at.Add(time.Second)); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("expected short read, got %v", err)
			}
		})
	}
}

// TestCommittedRetention overlaps reads with the next batch and checks eviction without Linux capture privileges.
func TestCommittedRetention(t *testing.T) {
	t.Parallel()
	const (
		batches      = 32
		count        = 512
		segmentBytes = 256 << 10
		capBytes     = 4 << 20
		deadline     = 10 * time.Second
	)
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			writer, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Session: NewArchiveSession(), Binary: tc.binary, MaxFileBytes: segmentBytes, MaxTotalBytes: capBytes})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			reader := writer.HistoricalReader()
			base := time.Unix(1700000000, 0).UTC()
			raw := make([]byte, 1024)
			start := time.Now()
			var previous <-chan error
			for batch := range batches {
				frames := make([]Packet, count)
				for i := range frames {
					frames[i] = Packet{Time: base.Add(time.Duration(batch*count+i) * time.Microsecond), Raw: raw, Length: len(raw)}
				}
				if failed, err := writer.WriteBatch(frames); failed != 0 || err != nil {
					t.Fatalf("write %d: %v", failed, err)
				}
				if previous != nil {
					if err := <-previous; err != nil {
						t.Fatal(err)
					}
				}
				read := reader.Snapshot()
				result := make(chan error, 1)
				previous = result
				go func() {
					got, err := read(frames[0].Time, frames[count-1].Time)
					if err == nil && len(got) != count {
						err = errors.New("incomplete historical batch")
					}
					if err == nil {
						for i, p := range got {
							if !p.Time.Equal(frames[i].Time) || !bytes.Equal(p.Raw, raw) {
								err = errors.New("historical batch mismatch")
								break
							}
						}
					}
					result <- err
				}()
			}
			if err := <-previous; err != nil {
				t.Fatal(err)
			}
			if got, err := reader.Range(base, base); err != nil || len(got) != 0 {
				t.Fatalf("first packet survived retention: %d %v", len(got), err)
			}
			if size, err := writer.TotalBytes(); err != nil || size > capBytes {
				t.Fatalf("retained %d: %v", size, err)
			}
			if elapsed := time.Since(start); elapsed > deadline {
				t.Fatalf("retention workload took %v", elapsed)
			}
		})
	}
}

// TestSessionPreSnapshotReplacement keeps a substituted file out of exports even before range pruning.
func TestSessionPreSnapshotReplacement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			at := time.Unix(1700000000, 0).UTC()
			later := at.Add(time.Minute)
			write := func(s ArchiveSession, when time.Time, summary string) string {
				a, err := NewArchive(ArchiveOptions{Dir: dir, Session: s, Binary: tc.binary})
				if err != nil {
					t.Fatal(err)
				}
				if err := a.Write(archivePacket(when, summary)); err != nil {
					t.Fatal(err)
				}
				path := a.curPath
				if err := a.Close(); err != nil {
					t.Fatal(err)
				}
				return path
			}
			path := write(session, at, "old")
			foreign := write(NewArchiveSession(), later, "new")
			saved := filepath.Join(dir, "saved")
			move := func(src, dst string) {
				if err := os.Rename(src, dst); err != nil {
					t.Fatal(err)
				}
			}
			reader := session.Reader(dir)
			run := chaos.Builder{Name: "substituted segment", Faults: []chaos.Fault{{
				Inject:    func() { move(path, saved); move(foreign, path) },
				Remediate: func() { move(path, foreign); move(saved, path) },
			}}, During: []func(*testing.T){func(t *testing.T) {
				for _, start := range []time.Time{at, later} {
					if got, err := reader.Range(start, later); err == nil || got != nil {
						t.Errorf("substitution returned %d packets and %v", len(got), err)
					}
				}
				if got, err := NewArchiveReader(dir).Range(at, later); err != nil || len(got) != 1 || got[0].Summary != "new" {
					t.Fatalf("directory read %v %v", got, err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if got, err := reader.Range(at, later); err != nil || len(got) != 1 || got[0].Summary != "old" {
					t.Fatalf("restored read %v %v", got, err)
				}
			}}}.Build()
			run(t)
		})
	}
}

// TestSessionOwners checks failed registration, external eviction and local retirement.
func TestSessionOwners(t *testing.T) {
	t.Parallel()
	idx := NewArchiveSession().index
	f, err := os.CreateTemp(t.TempDir(), "segment")
	if err != nil {
		t.Fatal(err)
	}
	if err := idx.bind(f); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := idx.bind(f); err == nil {
		t.Fatal("accepted closed handle")
	}
	idx.prune([]archiveFileInfo{{path: f.Name()}})
	if len(idx.owners) != 1 {
		t.Fatal("lost owner before first append")
	}
	idx.add(f.Name(), time.Now(), 0, 1)
	idx.prune(nil)
	if len(idx.owners) != 0 {
		t.Fatal("owner outlived external eviction")
	}
	other, err := os.CreateTemp(t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, other.Close)
	if err := idx.bind(other); err != nil {
		t.Fatal(err)
	}
	idx.forget(other.Name())
	if len(idx.owners) != 0 {
		t.Fatal("owner outlived local eviction")
	}
}

// TestSessionForeignName rejects a file that copies the session suffix without a writer handle.
func TestSessionForeignName(t *testing.T) {
	t.Parallel()
	session := NewArchiveSession()
	dir := t.TempDir()
	at := time.Unix(1700000000, 0).UTC()
	path := filepath.Join(dir, archivePrefix+at.Format(archiveTimeLayout)+session.suffix+archiveSuffix)
	if err := os.WriteFile(path, []byte(packetLine(t, at, "foreign")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := session.Reader(dir).Range(at, at); err == nil || got != nil {
		t.Fatalf("foreign record accepted: %v, %v", got, err)
	}
}

// TestSegmentWindow limits cold and indexed materialization without losing offsets or raw bytes.
func TestSegmentWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"binary", true}, {"JSONL", false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary, Session: NewArchiveSession()})
			if err != nil {
				t.Fatal(err)
			}
			base := time.Unix(1700000000, 0)
			packets := []Packet{archivePacket(base, "before"), archivePacket(base.Add(time.Second), "first"), archivePacket(base.Add(2*time.Second), "second"), archivePacket(base.Add(3*time.Second), "after")}
			if failed, err := writer.WriteBatch(packets); err != nil || failed != 0 {
				t.Fatal(failed, err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			files, err := listArchiveFiles(dir)
			if err != nil || len(files) != 1 {
				t.Fatal(files, err)
			}
			NewArchiveReader(dir).attachHistory(files)
			for pass := range 2 {
				got, skipped, err := files[0].readRange(t.Context(), packets[1].Time, packets[2].Time, nil)
				if err != nil || skipped != 0 || len(got) != 2 || !bytes.Equal(got[0].Raw, packets[1].Raw) || !bytes.Equal(got[1].Raw, packets[2].Raw) {
					t.Fatalf("pass %d materialized %d records, skipped %d: %v", pass, len(got), skipped, err)
				}
			}
			bounds := files[0].history.bounds()
			if len(bounds) != 1 || bounds[0].count != len(packets) {
				t.Fatal("incomplete bounds", bounds)
			}
		})
	}
}

// BenchmarkColdHistory measures one exact lookup that rebuilds a 4 MiB binary index.
func BenchmarkColdHistory(b *testing.B) {
	dir := b.TempDir()
	writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true, Session: NewArchiveSession()})
	if err != nil {
		b.Fatal(err)
	}
	const count = 3500
	frames := make([]Packet, count)
	base := time.Unix(1700000000, 0)
	for i := range frames {
		frames[i] = archivePacket(base.Add(time.Duration(i)), "payload")
		frames[i].Raw = make([]byte, 1024)
	}
	if n, err := writer.WriteBatch(frames); err != nil || n != 0 {
		b.Fatal(n, err)
	}
	if err := writer.Close(); err != nil {
		b.Fatal(err)
	}
	at := frames[count/2].Time
	for b.Loop() {
		got, err := NewArchiveReader(dir).Range(at, at)
		if err != nil || len(got) != 1 || !got[0].Time.Equal(at) {
			b.Fatal(len(got), err)
		}
	}
}

// BenchmarkIndexAppend measures per-record indexing including group growth and segment reuse.
func BenchmarkIndexAppend(b *testing.B) {
	const segmentRecords = 80 * recordsPerGroup
	const recordBytes = 1725
	path := filepath.Join(b.TempDir(), "tcpview-20261221T120000.000000000Z-00000000000000000001-writer-example.jsonl")
	idx := NewArchiveSession().index
	base := time.Unix(1700000000, 0)
	var start int64
	const segmentSize = segmentRecords * recordBytes
	for b.Loop() {
		idx.add(path, base.Add(time.Duration(start)), start, start+recordBytes)
		start = (start + recordBytes) % segmentSize
	}
}

// TestIndexGroupPublication checks partial groups, slice growth and reuse after resetting a segment.
func TestIndexGroupPublication(t *testing.T) {
	t.Parallel()
	const path = "segment"
	for _, tc := range []struct {
		name                string
		count, groups, last int
	}{
		{"first record", 1, 1, 1},
		{"full group", recordsPerGroup, 1, recordsPerGroup},
		{"new group", recordsPerGroup + 1, 2, 1},
		{"partial after growth", recordsPerGroup*2 + 3, 3, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			idx := NewArchiveSession().index
			base := time.Unix(1700000000, 0)
			for i := range tc.count {
				at := base.Add(-time.Duration(i) * time.Second)
				idx.add(path, at, int64(i), int64(i+1))
			}
			groups := idx.files[path]
			if len(groups) != tc.groups {
				t.Fatalf("published %d groups, want %d", len(groups), tc.groups)
			}
			last := groups[len(groups)-1]
			start := tc.count - tc.last
			if last.count != tc.last || last.start != int64(start) || last.end != int64(tc.count) || !last.first.Equal(base.Add(-time.Duration(tc.count-1)*time.Second)) || !last.last.Equal(base.Add(-time.Duration(start)*time.Second)) {
				t.Fatalf("unexpected last group %+v", last)
			}
			idx.add(path, base, 0, 1)
			if reset := idx.files[path]; len(reset) != 1 || reset[0].count != 1 || reset[0].end != 1 {
				t.Fatalf("stale groups after reset: %v", reset)
			}
		})
	}
}
