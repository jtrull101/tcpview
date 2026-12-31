package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestOfflineSparseSelection checks a narrow result, including all matches in a single worker.
func TestOfflineSparseSelection(t *testing.T) {
	t.Parallel()
	const count = 200003
	const limit = count / strconv.IntSize
	source := make([]int, count)
	for i := range source {
		source[i] = 2*i + 1
	}
	before := slices.Clone(source)
	for _, tc := range []struct {
		name                             string
		first, stride, matches, capacity int
	}{
		{"empty", 0, 1, 0, 0},
		{"single late match", count - 1, 1, 1, 1},
		{"borrowed prefix", 0, 1, limit, limit},
		{"single worker after gap", 1, 1, limit, limit},
		{"distributed", 1, strconv.IntSize, limit, limit},
		{"one beyond sparse limit", 1, 1, limit + 1, count},
		{"dense", 0, 2, count / 2, count},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			want := make([]int, tc.matches)
			for j := range want {
				want[j] = before[tc.first+j*tc.stride]
			}
			got := scanOffsets(count, source, func(_, start, end int, out *offsetPart) {
				for i := start; i < end; i++ {
					delta := i - tc.first
					if delta >= 0 && delta%tc.stride == 0 && delta/tc.stride < tc.matches {
						out.add(source[i])
					}
				}
			})
			if !slices.Equal(want, got) || !slices.Equal(source, before) {
				t.Fatalf("selection order or original rows changed, got %d matches", len(got))
			}
			if cap(got) != tc.capacity {
				t.Fatalf("reserved %d slots for %d selected, want %d", cap(got), len(got), tc.capacity)
			}
		})
	}
}

// TestOfflineSparseWorker checks the first gap and spill boundary, including a borrowed prefix.
func TestOfflineSparseWorker(t *testing.T) {
	t.Parallel()
	const limit = 4
	const count = limit * strconv.IntSize
	for _, tc := range []struct {
		name   string
		prefix int
	}{
		{"gap first", 0},
		{"last spare slot", limit - 1},
		{"full borrowed prefix", limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			original := make([]int, count)
			for i := range original {
				original[i] = i
			}
			want := slices.Concat(original[:tc.prefix], original[tc.prefix+1:limit+2])
			var reservations int
			got := scanOffsets(count, original, func(_, _, _ int, out *offsetPart) {
				allocate := out.allocate
				out.allocate = func() []int {
					reservations++
					return allocate()
				}
				for i, index := range want {
					out.add(index)
					if i >= tc.prefix && i < limit && (reservations != 0 || cap(out.matched) != limit) {
						t.Errorf("sparse gap reserved %d slots after accepting %d", cap(out.matched), i+1)
					}
				}
			})
			if reservations != 1 || !slices.Equal(got, want) || original[tc.prefix] != tc.prefix {
				t.Fatalf("spill reserved full storage %d times, got %v want %v", reservations, got, want)
			}
		})
	}
}

// TestOfflineSparseExport verifies a pending narrow selection across a filter change and a source failure.
func TestOfflineSparseExport(t *testing.T) {
	t.Parallel()
	const count = 257
	packets := make([]store.Packet, count)
	want := []int{1, count / 2, count - 1}
	for i := range packets {
		label := "common"
		if slices.Contains(want, i) {
			label = "rare"
		}
		packets[i] = store.Packet{Time: time.Unix(1, int64(i)), Iface: label, Raw: []byte{0, 0, byte(i >> 8), byte(i)}}
	}
	path := filepath.Join(t.TempDir(), "selection.pcapng")
	if _, err := export.WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	model := NewOfflineModel("selection", file)
	dir := t.TempDir()
	model.SetExportDir(dir)
	setTime := func(at time.Time) {
		t.Helper()
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	writeRare := func() {
		t.Helper()
		model.filterBar.active = filter.Filter{Iface: "rare"}
		model.indexMatches()
		if rows := model.offline.matches; !slices.Equal(rows, want) || cap(rows) != len(want) {
			t.Fatalf("sparse rows %v with capacity %d", rows, cap(rows))
		}
		next, write := update(t, model, keyMsg("e"))
		if write == nil {
			t.Fatal("missing export command")
		}
		next.filterBar.active = filter.Filter{Iface: "common"}
		next.indexMatches()
		model, _ = update(t, next, write())
		if len(model.offline.matches) != count-len(want) {
			t.Fatal("export reverted the filter")
		}
	}
	run := chaos.Builder{
		Name: "changed file during sparse export",
		Faults: []chaos.Fault{{
			Inject:    func() { setTime(info.ModTime().Add(time.Hour)) },
			Remediate: func() { setTime(info.ModTime()) },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			writeRare()
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 || !strings.Contains(model.View(), "capture changed") {
				t.Fatalf("unexpected publication %v %v %s", files, err, model.View())
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			writeRare()
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 || model.err != nil {
				t.Fatalf("recovery %v %v %s", files, err, model.View())
			}
			reopened, err := capture.OpenOffline(filepath.Join(dir, files[0].Name()))
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, reopened.Close)
			if reopened.Len() != len(want) {
				t.Fatal(reopened.Len())
			}
			for i, index := range want {
				got, err := reopened.Packet(i)
				frame := packets[index]
				if err != nil || !got.Time.Equal(frame.Time) || got.Iface != frame.Iface || !bytes.Equal(got.Raw, frame.Raw) {
					t.Fatalf("wrong frame %d after recovery %v", i, err)
				}
			}
		}},
	}.Build()
	run(t)
}
