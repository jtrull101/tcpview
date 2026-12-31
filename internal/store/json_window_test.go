package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestJSONWindowPolicy keeps unindexed and small reads on their original paths.
func TestJSONWindowPolicy(t *testing.T) {
	t.Parallel()
	const limit = 2048
	for _, tc := range []struct {
		name, path string
		window     *packetWindow
		want       bool
	}{
		{"unindexed", "x.jsonl", nil, false},
		{"below", "x.jsonl", &packetWindow{reserved: limit - 1}, false},
		{"minimum", "x.jsonl", &packetWindow{reserved: limit}, true},
		{"binary", "x.tv1", &packetWindow{reserved: limit}, false},
		{"binary below", "x.tv1", &packetWindow{reserved: 8191}, false},
		{"binary minimum", "x.tv1", &packetWindow{reserved: 8192}, true},
		{"other", "x.tmp", &packetWindow{reserved: 8192}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.window.parallelWindow(tc.path) != tc.want {
				t.Fatal("wrong decoder")
			}
		})
	}
}

// TestJSONParts checks uneven partitions and a clock jump inside the selected span.
func TestJSONParts(t *testing.T) {
	t.Parallel()
	at := time.Unix(123, 0)
	w := packetWindow{from: at, to: at}
	for i := range 13 {
		stamp := at
		if i == 5 {
			stamp = at.Add(time.Second)
		}
		w.groups = append(w.groups, recordGroup{start: int64(i * 10), end: int64(i*10 + 10), first: stamp, last: stamp, count: recordsPerGroup})
	}
	parts, _ := w.windowParts(10, 120)
	bounds := []int64{10, 20, 30, 50, 60, 70, 90, 100, 120}
	for i, p := range parts {
		want := int(bounds[i+1]-bounds[i]) / 10 * recordsPerGroup
		if i == 3 {
			want = 0
		}
		if p.start != bounds[i] || p.end != bounds[i+1] || p.window.reserved != want {
			t.Fatalf("part %d covers %d..%d reserves %d", i, p.start, p.end, p.window.reserved)
		}
	}
}

// TestJSONWindowRecovery compares parallel reads with the original stream across damage and restoration.
func TestJSONWindowRecovery(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"delimiter", "records", "payload", "truncated boundary", "truncated last record"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session})
			if err != nil {
				t.Fatal(err)
			}
			at := time.Unix(1700000000, 0).UTC()
			frames := make([]Packet, 10*recordsPerGroup)
			for i := range frames {
				stamp := at
				if i < recordsPerGroup || i >= 9*recordsPerGroup {
					stamp = at.Add(-time.Second)
				}
				frames[i] = archivePacket(stamp, fmt.Sprint(i))
				if fault == "payload" {
					const size = 1024
					payload := make([]byte, size)
					copy(payload, frames[i].Raw)
					frames[i].Raw, frames[i].Length = payload, size
				}
			}
			if failed, err := a.WriteBatch(frames); err != nil || failed != 0 {
				t.Fatalf("write %d %v", failed, err)
			}
			path := a.cur.Name()
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			read := session.Reader(dir).Snapshot()
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(data, []byte{'\n'})
			offset := func(row int) int { return len(bytes.Join(lines[:row], nil)) }
			damaged := bytes.Clone(data)
			var missing []int
			var corruptCount int
			switch fault {
			case "delimiter":
				boundary := 2 * recordsPerGroup
				damaged[offset(boundary)-1] = ' '
				missing = []int{boundary - 1, boundary}
				corruptCount = 1
			case "records":
				missing = []int{recordsPerGroup + 1, 5 * recordsPerGroup, 9*recordsPerGroup - 1}
				corruptCount = len(missing)
				for _, row := range missing {
					damaged[offset(row)] = '!'
				}
			case "payload":
				const marker = `,"Raw":"`
				missing = []int{recordsPerGroup, 9*recordsPerGroup - 1}
				corruptCount = len(missing)
				for _, row := range missing {
					field := bytes.Index(lines[row], []byte(marker))
					if field < 0 {
						t.Fatal("missing payload")
					}
					damaged[offset(row)+field+len(marker)] = '!'
				}
			case "truncated boundary":
				damaged = damaged[:offset(recordsPerGroup)]
			case "truncated last record":
				damaged = damaged[:offset(9*recordsPerGroup-1)]
			}
			replace := func(body []byte) func() {
				return func() {
					if err := os.WriteFile(path, body, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			check := func(t *testing.T, rows []Packet, omit []int) {
				t.Helper()
				for i := recordsPerGroup; i < 9*recordsPerGroup; i++ {
					if len(omit) > 0 && i == omit[0] {
						omit = omit[1:]
						continue
					}
					if len(rows) == 0 || !bytes.Equal(rows[0].Raw, frames[i].Raw) {
						t.Fatalf("wrong row at %d", i)
					}
					rows = rows[1:]
				}
				if len(rows) != 0 {
					t.Fatal("extra rows")
				}
			}
			run := chaos.Builder{Name: fault, Faults: []chaos.Fault{{Inject: replace(damaged), Remediate: replace(data)}},
				During: []func(*testing.T){func(t *testing.T) {
					rows, err := read(at, at)
					if len(missing) == 0 {
						if !errors.Is(err, io.ErrUnexpectedEOF) || rows != nil {
							t.Fatalf("short read returned %d: %v", len(rows), err)
						}
						return
					}
					var corrupt *CorruptLinesError
					if !errors.As(err, &corrupt) || corrupt.Lines != corruptCount {
						t.Fatalf("corrupt count: %v", err)
					}
					check(t, rows, missing)
				}},
				After: []func(*testing.T){func(t *testing.T) {
					rows, err := read(at, at)
					if err != nil {
						t.Fatal(err)
					}
					check(t, rows, nil)
				}},
			}.Build()
			run(t)
		})
	}
}

// boundedWindowReader models storage that rejects reads spanning multiple groups.
type boundedWindowReader struct {
	*bytes.Reader
	limit int
}

// ReadAt rejects oversized requests so serial fallback is observable.
func (r boundedWindowReader) ReadAt(p []byte, off int64) (int, error) {
	if len(p) > r.limit {
		return 0, io.ErrShortBuffer
	}
	return r.Reader.ReadAt(p, off)
}

// TestJSONWindowReads requires independent reads when all indexed delimiters are intact.
func TestJSONWindowReads(t *testing.T) {
	t.Parallel()
	const line = "{}\n"
	data := bytes.Repeat([]byte(line), windowReaders)
	var w packetWindow
	for i := range windowReaders {
		start := int64(i * len(line))
		w.groups = append(w.groups, recordGroup{start: start, end: start + int64(len(line)), count: 1})
	}
	for _, tc := range []struct {
		name  string
		limit int
		want  error
	}{
		{"one group per request", len(line), nil},
		{"delimiter unavailable", 0, io.ErrShortBuffer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := boundedWindowReader{bytes.NewReader(data), tc.limit}
			if _, _, err := readIndexedWindow(r, "x.jsonl", 0, int64(len(data)), &w); !errors.Is(err, tc.want) {
				t.Fatalf("read error %v, want %v", err, tc.want)
			}
		})
	}
}

// TestIndexedBinaryReads requires independent bounded reads without probing JSON delimiters.
func TestIndexedBinaryReads(t *testing.T) {
	t.Parallel()
	at := time.Unix(123, 0).UTC()
	w := packetWindow{from: at, to: at}
	var data []byte
	for i := range windowReaders {
		inputFrame := archivePacket(at, fmt.Sprint(i))
		frame, err := encodeBinary(nil, &inputFrame, false)
		if err != nil {
			t.Fatal(err)
		}
		start := len(data)
		data = append(data, frame...)
		w.groups = append(w.groups, recordGroup{first: at, last: at, start: int64(start), end: int64(len(data)), count: 1})
	}
	for _, tc := range []struct {
		name  string
		limit int
		want  error
	}{
		{"one group", len(data) / windowReaders, nil},
		{"storage error", 0, io.ErrShortBuffer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := boundedWindowReader{bytes.NewReader(data), tc.limit}
			rows, skipped, err := readIndexedWindow(r, "x.tv1", 0, int64(len(data)), &w)
			if !errors.Is(err, tc.want) || skipped != 0 {
				t.Fatalf("read %v, skipped %d", err, skipped)
			}
			if tc.want != nil {
				return
			}
			if len(rows) != windowReaders {
				t.Fatalf("read %d rows", len(rows))
			}
			for i, p := range rows {
				if !bytes.Equal(p.Raw, archivePacket(at, fmt.Sprint(i)).Raw) {
					t.Fatalf("wrong packet %d", i)
				}
			}
		})
	}
}

// TestBinaryWindowRecovery checks serial damage semantics on both sides of worker boundaries.
func TestBinaryWindowRecovery(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"checksum", "header", "short"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			at := time.Unix(123, 0).UTC()
			frames := make([]Packet, 8192)
			for i := range frames {
				frames[i] = archivePacket(at, fmt.Sprintf("%04d", i))
			}
			if failed, err := a.WriteBatch(frames); err != nil || failed != 0 {
				t.Fatalf("failed %d: %v", failed, err)
			}
			path := a.cur.Name()
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			read := session.Reader(dir).Snapshot()
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			damaged := bytes.Clone(data)
			const boundary = 4096
			start := len(data) / 2
			switch fault {
			case "checksum":
				damaged[start+checksumOffset] ^= 1
			case "header":
				damaged[start+versionOffset] ^= 1
			case "short":
				damaged = damaged[:start]
			}
			write := func(body []byte) func() {
				return func() {
					if err := os.WriteFile(path, body, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			check := func(t *testing.T, active bool) {
				rows, err := read(at, at)
				if active && fault == "short" {
					if !errors.Is(err, io.ErrUnexpectedEOF) || rows != nil {
						t.Fatalf("short: %d %v", len(rows), err)
					}
					return
				}
				want := len(frames)
				if active {
					var bad *CorruptLinesError
					if !errors.As(err, &bad) || bad.Lines != 1 {
						t.Fatalf("damage: %v", err)
					}
					want--
					if fault == "header" {
						want = boundary
					}
				} else if err != nil {
					t.Fatal(err)
				}
				if len(rows) != want {
					t.Fatalf("got %d want %d", len(rows), want)
				}
				for i, p := range rows {
					if active && i >= boundary {
						i++
					}
					if !bytes.Equal(p.Raw, frames[i].Raw) {
						t.Fatalf("wrong record %d", i)
					}
				}
			}
			run := chaos.Builder{Name: fault, Faults: []chaos.Fault{{Inject: write(damaged), Remediate: write(data)}}, During: []func(*testing.T){func(t *testing.T) { check(t, true) }}, After: []func(*testing.T){func(t *testing.T) { check(t, false) }}}
			run.Build()(t)
		})
	}
}

// TestBinaryWindowBoundary keeps later appends out of a damaged, nonzero-offset snapshot.
func TestBinaryWindowBoundary(t *testing.T) {
	t.Parallel()
	at := time.Unix(123, 0).UTC()
	inputFrame := archivePacket(at, "tied")
	frame, err := encodeBinary(nil, &inputFrame, false)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len(frame))
	const neighbors = 2
	data := bytes.Repeat(frame, windowReaders+neighbors)
	w := packetWindow{from: at, to: at}
	for i := range windowReaders {
		start := int64(i+1) * size
		w.groups = append(w.groups, recordGroup{start: start, end: start + size, first: at, last: at, count: 1})
	}
	data[size+checksumOffset] ^= 1
	end := size * (windowReaders + 1)
	rows, skipped, err := readIndexedWindow(bytes.NewReader(data), "x.tv1", size, end, &w)
	var corrupt *CorruptLinesError
	if !errors.As(err, &corrupt) || skipped != 1 || len(rows) != windowReaders-1 {
		t.Fatalf("got %d records, %d skipped: %v", len(rows), skipped, err)
	}
}

// BenchmarkBinaryRewind compares the same indexed segment with and without parallel decoding.
func BenchmarkBinaryRewind(b *testing.B) {
	const frames = 25000
	at := time.Unix(123, 0).UTC()
	dir := b.TempDir()
	session := NewArchiveSession()
	a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true})
	if err != nil {
		b.Fatal(err)
	}
	packet := archivePacket(at, "rewind")
	packet.Raw = make([]byte, 1024)
	batch := make([]Packet, frames)
	for i := range batch {
		batch[i] = packet
	}
	if failed, err := a.WriteBatch(batch); err != nil || failed != 0 {
		b.Fatalf("failed %d: %v", failed, err)
	}
	path := a.cur.Name()
	if err := a.Close(); err != nil {
		b.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	groups := session.index.files[path]
	for _, mode := range []string{"serial", "parallel"} {
		b.Run(mode, func(b *testing.B) {
			w := packetWindow{from: at, to: at, groups: groups}
			w.reserve(groups)
			if !w.parallelWindow(path) {
				b.Fatal("missing indexed range")
			}
			f, err := os.Open(path)
			if err != nil {
				b.Fatal(err)
			}
			defer testsupport.Cleanup(b, f.Close)
			for b.Loop() {
				var rows []Packet
				var err error
				if mode == "serial" {
					rows, _, err = decodeRange(f, path, 0, info.Size(), nil, &w)
				} else {
					rows, _, err = readIndexedWindow(f, path, 0, info.Size(), &w)
				}
				if err != nil || len(rows) != frames {
					b.Fatalf("got %d: %v", len(rows), err)
				}
			}
		})
	}
}

// TestWindowWorkerCapacity requires isolated result slots even when one group has no guaranteed matches.
func TestWindowWorkerCapacity(t *testing.T) {
	t.Parallel()
	at := time.Unix(123, 0)
	w := packetWindow{from: at, to: at}
	for i := range windowReaders {
		g := recordGroup{start: int64(i), end: int64(i + 1), first: at, last: at, count: i + 1}
		if i == 1 {
			g.last = at.Add(time.Second)
		}
		w.groups = append(w.groups, g)
	}
	parts, merged := w.windowParts(0, windowReaders)
	offset := 0
	for i, part := range parts {
		if part.window.reserved > 0 && &part.window.buffer[:1][0] != &merged[offset] {
			t.Fatalf("worker %d does not own the next output range", i)
		}
		offset += part.window.reserved
		if len(part.window.buffer) != 0 || cap(part.window.buffer) != part.window.reserved {
			t.Fatalf("worker %d owns %d slots, want %d", i, cap(part.window.buffer), part.window.reserved)
		}
	}
}

// TestWindowPartialGroups preserves extra matches from groups straddling the query boundary.
func TestWindowPartialGroups(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		every int
	}{
		{"all partial", 1},
		{"alternating partial", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			at := time.Unix(123, 0).UTC()
			w := packetWindow{from: at, to: at}
			var data []byte
			var want []string
			for i := range windowReaders {
				start := len(data)
				last := at
				if i%tc.every == 0 {
					last = at.Add(time.Second)
				}
				for j, stamp := range []time.Time{at, last} {
					label := fmt.Sprintf("%d-%d", i, j)
					inputFrame := archivePacket(stamp, label)
					frame, err := encodeBinary(nil, &inputFrame, false)
					if err != nil {
						t.Fatal(err)
					}
					data = append(data, frame...)
					if stamp.Equal(at) {
						want = append(want, label)
					}
				}
				w.groups = append(w.groups, recordGroup{first: at, last: last, start: int64(start), end: int64(len(data)), count: 2})
			}
			rows, skipped, err := readIndexedWindow(bytes.NewReader(data), "x.tv1", 0, int64(len(data)), &w)
			if err != nil || skipped != 0 || len(rows) != len(want) {
				t.Fatalf("got %d records, %d skipped: %v", len(rows), skipped, err)
			}
			for i, p := range rows {
				if p.Summary != want[i] {
					t.Fatalf("packet %d: got %q want %q", i, p.Summary, want[i])
				}
			}
		})
	}
}
