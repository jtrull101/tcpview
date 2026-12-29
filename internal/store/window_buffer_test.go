package store

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestWindowStorage limits growth when an inclusive selection cuts through both edge groups.
func TestWindowStorage(t *testing.T) {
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
			const total = 3 * recordsPerGroup
			base := time.Unix(1700000000, 0).UTC()
			input := make([]Packet, total)
			for i := range input {
				input[i] = archivePacket(base.Add(time.Duration(i)*time.Microsecond), "edge")
			}
			failed, writeErr := writer.WriteBatch(input)
			if err := writer.Close(); err != nil || writeErr != nil || failed != 0 {
				t.Fatalf("failed %d, write %v, close %v", failed, writeErr, err)
			}
			read := session.Reader(dir).Snapshot()
			want := input[1 : total-1]
			got, err := read(want[0].Time, want[len(want)-1].Time)
			if err != nil || len(got) != len(want) {
				t.Fatalf("read %d frames, want %d: %v", len(got), len(want), err)
			}
			for i, p := range got {
				if !p.Time.Equal(want[i].Time) || !bytes.Equal(p.Raw, want[i].Raw) {
					t.Fatalf("bad frame at %d", i)
				}
			}
			if cap(got) > total {
				t.Fatalf("reader retained %d slots for %d indexed records", cap(got), total)
			}
		})
	}
}

// TestSessionBuffer checks scan and output bounds even when time jumps across files.
func TestSessionBuffer(t *testing.T) {
	t.Parallel()
	at := time.Unix(1700000000, 0).UTC()
	before, after := at.Add(-time.Second), at.Add(time.Second)
	exact := recordGroup{first: at, last: at, count: recordsPerGroup}
	early := recordGroup{first: before, last: before, count: recordsPerGroup}
	late := recordGroup{first: after, last: after, count: recordsPerGroup}
	left := recordGroup{first: before, last: at, count: recordsPerGroup}
	right := recordGroup{first: at, last: after, count: recordsPerGroup}
	jump := recordGroup{first: before, last: after, count: 1}
	one := recordGroup{first: at, last: at, count: 1}
	almost := slices.Repeat([]recordGroup{exact}, windowReaders-1)
	almost = append(almost, recordGroup{first: at, last: at, count: recordsPerGroup - 1})
	prefix := slices.Repeat([]recordGroup{early}, parallelJSONRecords-1)
	for _, tc := range []struct {
		name          string
		first, second []recordGroup
		want          int
	}{
		{"unindexed later file", []recordGroup{exact}, nil, 0},
		{"before and after", []recordGroup{early, late}, []recordGroup{one}, 1},
		{"two edges", []recordGroup{left, exact}, []recordGroup{right}, recordsPerGroup * 3},
		{"one extra uncertain record", []recordGroup{left, exact}, []recordGroup{right, jump}, 0},
		{"below parallel threshold", almost, []recordGroup{late}, parallelJSONRecords - 1},
		{"parallel threshold", almost, []recordGroup{one}, 0},
		{"maximum planning work", prefix, []recordGroup{one}, 1},
		{"excess planning work", prefix, []recordGroup{early, one}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := []archiveFileInfo{{groups: tc.first}, {groups: tc.second}}
			got := sessionBuffer(files, at, at)
			if len(got) != 0 || cap(got) != tc.want {
				t.Fatalf("reserved length %d capacity %d, want empty with %d slots", len(got), cap(got), tc.want)
			}
		})
	}
}

// TestWindowSpill exercises a stale record count on the first read and after an intact prefix.
func TestWindowSpill(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		binary   bool
		segments int
	}{
		{"JSONL first", false, 1}, {"binary first", true, 1},
		{"JSONL prefix", false, 3}, {"binary prefix", true, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			const perFile = 2
			segments := tc.segments
			at := time.Unix(1700000000, 0).UTC()
			for i := range segments * perFile {
				p := archivePacket(at, "tie")
				p.Raw = []byte{byte(i)}
				if err := writer.Write(p); err != nil {
					t.Fatal(err)
				}
				if i+1 == perFile {
					writer.opts.MaxFileBytes = writer.curBytes
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			reader := session.Reader(dir)
			files, err := reader.listCommitted()
			if err != nil || len(files) != segments {
				t.Fatalf("listed %d files: %v", len(files), err)
			}
			if err := session.index.snapshot(files); err != nil {
				t.Fatal(err)
			}
			orderRotations(files)
			last := &files[segments-1]
			last.groups = slices.Clone(last.groups)
			group := &last.groups[0]
			if group.count != perFile {
				t.Fatal(group)
			}
			check := func(t *testing.T) {
				t.Helper()
				rows, err := reader.readWindow(files, at, at)
				if err != nil || len(rows) != segments*perFile {
					t.Fatalf("got %d rows: %v", len(rows), err)
				}
				for i, p := range rows {
					if !bytes.Equal(p.Raw, []byte{byte(i)}) {
						t.Fatalf("frame %d has payload %x", i, p.Raw)
					}
				}
			}
			run := chaos.Builder{Name: "short index", Faults: []chaos.Fault{{
				Inject: func() { group.count-- }, Remediate: func() { group.count++ },
			}}, During: []func(*testing.T){check}, After: []func(*testing.T){check}}.Build()
			run(t)
		})
	}
}
