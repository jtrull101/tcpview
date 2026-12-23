package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestJSONWindowPolicy keeps unindexed, small and binary reads on their original paths.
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.window.parallelJSON(tc.path) != tc.want {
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
	parts := w.jsonParts(10, 120)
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
	for _, fault := range []string{"delimiter", "records", "truncated boundary", "truncated last record"} {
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

// boundedJSONReader models storage that rejects reads spanning multiple groups.
type boundedJSONReader struct {
	*bytes.Reader
	limit int
}

// ReadAt rejects oversized requests so serial fallback is observable.
func (r boundedJSONReader) ReadAt(p []byte, off int64) (int, error) {
	if len(p) > r.limit {
		return 0, io.ErrShortBuffer
	}
	return r.Reader.ReadAt(p, off)
}

// TestJSONWindowReads requires independent reads when all indexed delimiters are intact.
func TestJSONWindowReads(t *testing.T) {
	t.Parallel()
	const line = "{}\n"
	data := bytes.Repeat([]byte(line), jsonReaders)
	var w packetWindow
	for i := range jsonReaders {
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
			r := boundedJSONReader{bytes.NewReader(data), tc.limit}
			if _, _, err := readIndexedJSON(r, "x.jsonl", 0, int64(len(data)), &w); !errors.Is(err, tc.want) {
				t.Fatalf("read error %v, want %v", err, tc.want)
			}
		})
	}
}
