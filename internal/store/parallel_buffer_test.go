package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestBinarySessionCapacity bounds a shared allocation to exact, multi-segment binary windows.
func TestBinarySessionCapacity(t *testing.T) {
	t.Parallel()
	at := time.Unix(1700000000, 0).UTC()
	full := recordGroup{first: at, last: at, count: recordsPerGroup}
	one := recordGroup{first: at, last: at, count: 1}
	prior := recordGroup{first: at.Add(-time.Second), last: at.Add(-time.Second), count: 1}
	partial := recordGroup{first: prior.first, last: at, count: 1}
	const limit = 65536
	exact := slices.Repeat([]recordGroup{full}, parallelJSONRecords/recordsPerGroup)
	maximum := slices.Repeat([]recordGroup{full}, limit/recordsPerGroup-1)
	for _, tc := range []struct {
		name, path    string
		first, second []recordGroup
		want          int
	}{
		{"first parallel window", "b.tv1", exact[1:], []recordGroup{full}, parallelJSONRecords},
		{"single contributing segment", "b.tv1", exact, []recordGroup{prior}, 0},
		{"two contributing segments", "b.tv1", exact, []recordGroup{one}, parallelJSONRecords + 1},
		{"mixed formats", "b.jsonl", exact, []recordGroup{one}, 0},
		{"partial second segment", "b.tv1", exact, []recordGroup{partial}, 0},
		{"partial first segment", "b.tv1", []recordGroup{partial}, exact, 0},
		{"missing index", "b.tv1", exact, nil, 0},
		{"at limit", "b.tv1", maximum, []recordGroup{full}, limit},
		{"one past limit", "b.tv1", maximum, []recordGroup{full, one}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := []archiveFileInfo{{path: "a.tv1", groups: tc.first}, {path: tc.path, groups: tc.second}}
			got := sessionBuffer(files, at, at)
			if len(got) != 0 || cap(got) != tc.want {
				t.Fatalf("shared binary result reserved %d/%d, want 0/%d", len(got), cap(got), tc.want)
			}
		})
	}
}

// TestParallelWindowStorage verifies exclusive capacity and spill behavior at the worker boundary.
func TestParallelWindowStorage(t *testing.T) {
	t.Parallel()
	at := time.Unix(123, 0)
	for _, tc := range []struct {
		name  string
		slots int
		reuse bool
	}{{"short", windowReaders - 1, false}, {"exact", windowReaders, true}, {"spare", windowReaders + 1, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dst := make([]Packet, tc.slots)
			w := packetWindow{from: at, to: at, buffer: dst[:0]}
			for i := range windowReaders {
				w.groups = append(w.groups, recordGroup{first: at, last: at, count: 1, start: int64(i), end: int64(i + 1)})
			}
			parts, merged := w.windowParts(0, windowReaders)
			if len(merged) != windowReaders || cap(merged) != windowReaders || (&merged[0] == &dst[0]) != tc.reuse {
				t.Fatalf("wrong parallel storage for %d slots, got %d/%d, expected reuse %t", tc.slots, len(merged), cap(merged), tc.reuse)
			}
			for i := range parts {
				owned := parts[i].window.buffer
				if len(owned) != 0 || cap(owned) != 1 || &owned[:1][0] != &merged[i] {
					t.Fatalf("worker %d crossed its slice", i)
				}
			}
		})
	}
}

// truncatedReplay models a segment truncated after parallel decoding detects corruption.
type truncatedReplay struct {
	*bytes.Reader
	prefix int64
}

// ReadAt ends the full replay after its first record while keeping worker ranges intact.
func (r truncatedReplay) ReadAt(p []byte, off int64) (int, error) {
	if off == 0 && int64(len(p)) > r.prefix {
		return io.NewSectionReader(r.Reader, 0, r.prefix).ReadAt(p, off)
	}
	return r.Reader.ReadAt(p, off)
}

// TestParallelWindowRecovery checks the caller's uncommitted tail after a damaged section or stale index.
func TestParallelWindowRecovery(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"header", "short", "replay", "overcount", "undercount"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			at := time.Unix(123, 0).UTC()
			var data []byte
			w := packetWindow{from: at, to: at}
			for i := range windowReaders {
				start := int64(len(data))
				p := archivePacket(at, fmt.Sprint(i))
				record, err := encodeBinary(nil, &p, false)
				if err != nil {
					t.Fatal(err)
				}
				data = append(data, record...)
				w.groups = append(w.groups, recordGroup{first: at, last: at, start: start, end: int64(len(data)), count: 1})
			}
			visible := data
			change := func(delta int) {
				switch fault {
				case "header", "replay":
					data[w.groups[1].start+versionOffset] ^= 1
				case "short":
					visible = data
					if delta > 0 {
						visible = data[:w.groups[windowReaders-1].start]
					}
				case "overcount":
					w.groups[0].count += delta
				case "undercount":
					w.groups[0].count -= delta
				}
			}
			check := func(t *testing.T, active bool) {
				t.Helper()
				const limit = windowReaders + 1
				slots := make([]Packet, limit+2)
				slots[0], slots[limit+1] = archivePacket(at, "before"), archivePacket(at, "after")
				w.buffer = slots[1 : 1 : limit+1]
				var input io.ReaderAt = bytes.NewReader(visible)
				if active && fault == "replay" {
					input = truncatedReplay{bytes.NewReader(visible), w.groups[0].end}
				}
				got, bad, err := readIndexedWindow(input, "span.tv1", 0, int64(len(data)), &w)
				want := windowReaders
				if active && (fault == "short" || fault == "replay") {
					if got != nil || !errors.Is(err, io.ErrUnexpectedEOF) || bad != 0 {
						t.Fatalf("short range returned %d records and %d corruptions: %v", len(got), bad, err)
					}
					want = 0
				} else if active && fault == "header" {
					var corruption *CorruptLinesError
					if !errors.As(err, &corruption) || corruption.Lines != 1 || bad != 1 {
						t.Fatalf("missing corruption: %d %v", bad, err)
					}
					want = 1
				} else if err != nil || bad != 0 {
					t.Fatalf("damaged %d: %v", bad, err)
				}
				if len(got) != want {
					t.Fatalf("got %d packets, want %d", len(got), want)
				}
				for i, p := range got {
					if p.Summary != fmt.Sprint(i) || !p.Time.Equal(at) {
						t.Fatalf("wrong record %d: %v", i, p)
					}
				}
				used := want
				if active && fault != "header" {
					used = 0
				}
				if len(got) != 0 && (&got[0] == &slots[1]) != (used != 0) {
					t.Fatal("unexpected destination after recovery")
				}
				if slots[0].Summary != "before" || slots[limit+1].Summary != "after" {
					t.Fatal("overwrote a neighboring result")
				}
				for _, p := range slots[1+used : limit+1] {
					if !reflect.DeepEqual(p, Packet{}) {
						t.Fatal("retained a packet outside the committed range")
					}
				}
			}
			run := chaos.Builder{Name: fault, Faults: []chaos.Fault{{Inject: func() { change(1) }, Remediate: func() { change(-1) }}},
				During: []func(*testing.T){func(t *testing.T) { check(t, true) }}, After: []func(*testing.T){func(t *testing.T) { check(t, false) }}}.Build()
			run(t)
		})
	}
}

// TestParallelWindowRotation verifies full reads across both segment and worker boundaries.
func TestParallelWindowRotation(t *testing.T) {
	t.Parallel()
	const perSegment = parallelBinaryRecords
	at := time.Unix(1700000000, 0).UTC()
	packets := make([]Packet, perSegment*2)
	for i := range packets {
		packets[i] = archivePacket(at, fmt.Sprintf("row %05d", i))
	}
	first, err := encodeBinary(nil, &packets[0], false)
	if err != nil {
		t.Fatal(err)
	}
	session := NewArchiveSession()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true, Session: session, MaxFileBytes: int64(len(first)) * perSegment})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	if failed, err := a.WriteBatch(packets); err != nil || failed != 0 {
		t.Fatalf("failed %d writes: %v", failed, err)
	}
	reader := session.Reader(dir)
	files, err := reader.listCommitted()
	if err != nil || len(files) != 2 {
		t.Fatalf("got %d segments: %v", len(files), err)
	}
	read := reader.Snapshot()
	later := archivePacket(at.Add(time.Second), "later")
	if err := a.Write(later); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T) {
		t.Helper()
		rows, err := read(at, later.Time)
		if err != nil || len(rows) != len(packets) || cap(rows) != len(rows) {
			t.Fatalf("window %d/%d: %v", len(rows), cap(rows), err)
		}
		for i, p := range rows {
			if !p.Time.Equal(at) || p.Summary != packets[i].Summary || !bytes.Equal(p.Raw, packets[i].Raw) {
				t.Fatalf("changed frame at %d", i)
			}
		}
		rows[0].Raw[0] ^= 1
		rows[perSegment].Summary = "private"
	}
	check(t)
	for _, name := range []string{"first concurrent read", "second concurrent read"} {
		t.Run(name, func(t *testing.T) { t.Parallel(); check(t) })
	}
}

// BenchmarkRotatedRewind measures repeated exact-window queries over more than one physical segment.
func BenchmarkRotatedRewind(b *testing.B) {
	const frames, payload = 50_000, 1 << 10
	for _, tc := range []struct {
		name string
		step time.Duration
	}{{"tied", 0}, {"advancing", 10 * time.Microsecond}} {
		b.Run(tc.name, func(b *testing.B) {
			dir := b.TempDir()
			session := NewArchiveSession()
			a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true})
			if err != nil {
				b.Fatal(err)
			}
			defer testsupport.Cleanup(b, a.Close)
			at := time.Unix(1700000000, 0).UTC()
			batch := make([]Packet, frames)
			for i := range batch {
				label := "rewind"
				if tc.step > 0 {
					label = fmt.Sprintf("frame %d", i)
				}
				p := archivePacket(at.Add(time.Duration(i)*tc.step), label)
				p.Raw = make([]byte, payload)
				binary.BigEndian.PutUint64(p.Raw, uint64(i))
				p.Length = len(p.Raw)
				batch[i] = p
			}
			if failed, err := a.WriteBatch(batch); err != nil || failed != 0 {
				b.Fatalf("failed %d: %v", failed, err)
			}
			reader := session.Reader(dir)
			if files, err := reader.listCommitted(); err != nil || len(files) != 2 {
				b.Fatalf("expected two segments, got %d: %v", len(files), err)
			}
			read := reader.Snapshot()
			end := batch[frames-1].Time
			label := batch[frames-1].Summary
			b.ReportAllocs()
			for b.Loop() {
				got, err := read(at, end)
				if err != nil || len(got) != frames || got[0].Time != at || got[frames-1].Time != end || got[frames-1].Summary != label ||
					binary.BigEndian.Uint64(got[0].Raw) != 0 || binary.BigEndian.Uint64(got[frames-1].Raw) != frames-1 {
					b.Fatalf("wrong rewind of %d records: %v", len(got), err)
				}
			}
		})
	}
}
