package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestOfflineNavigation verifies file-wide filtering, seeking and lazy export beyond the live ring.
func TestOfflineNavigation(t *testing.T) {
	t.Parallel()
	const count = ringCapacity*2 + 1
	packets := make([]store.Packet, count)
	for i := range packets {
		packets[i] = store.Packet{Time: time.Unix(int64(i), 1), Iface: []string{"a", "b"}[i%2], Raw: bytes.Repeat([]byte{byte(i % 256)}, 1024)}
	}
	path := filepath.Join(t.TempDir(), "input")
	if _, err := export.WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	m := NewOfflineModel("test", file)
	if m.Init() != nil || m.displayed.count() != offlinePageSize || m.displayed.at(0).Raw != nil {
		t.Fatal("expected bounded metadata page")
	}
	moved, _ := update(t, m, keyMsg("down"))
	if moved.table.Cursor() != 1 || m.table.Cursor() != 0 {
		t.Fatal("offline navigation moved both cursors")
	}
	press := func(key string) { flowPress(&m, key) }
	press("f")
	if m.offline.flow != nil || !strings.Contains(m.View(), "Flow requires") {
		t.Fatal("unsupported frame entered flow mode")
	}
	for _, step := range []struct {
		key  string
		want int
	}{
		{"up", 0}, {"j", 1}, {"k", 0}, {"right", 10}, {"left", 0}, {"left", 0}, {"pgdown", 256}, {"pgdown", 512}, {"left", 502}, {"right", 512}, {"pgup", 256}, {"up", 255}, {"down", 256}, {"pgup", 0}, {"end", count - 1}, {"down", count - 1}, {"right", count - 1}, {"home", 0}, {"G", count - 1}, {"g", 0}, {"tab", 0}, {"i", 0},
	} {
		previous := m.displayed.at(0)
		samePage := step.want/offlinePageSize == m.offline.position/offlinePageSize
		press(step.key)
		if samePage != (m.displayed.at(0) == previous) || !m.displayed.at(m.table.Cursor()).Time.Equal(packets[step.want].Time) {
			t.Fatalf("page mismatch at %s %d", step.key, step.want)
		}
		if m.offline.position != step.want || m.table.Cursor() != step.want%offlinePageSize || m.state != viewLiveTail {
			t.Fatalf("%s got %d cursor %d want %d", step.key, m.offline.position, m.table.Cursor(), step.want)
		}
	}
	press("?")
	if m.View() != offlineHelp {
		t.Fatal(m.View())
	}
	press("x")
	press("/")
	m.filterBar.input.SetValue("iface=a")
	press("enter")
	press("right")
	if m.offline.position != 5 {
		t.Fatal(m.offline.position)
	}
	press("end")
	press("left")
	if m.offline.position != count/2-5 {
		t.Fatalf("reverse seek skipped filtered timestamps at %d", m.offline.position)
	}
	press("end")
	press("enter")
	if m.state != viewDetail || !bytes.Equal(m.selected.Raw, packets[count-1].Raw) || !m.selected.Time.Equal(packets[count-1].Time) {
		t.Fatal("wrong selected frame")
	}
	press("x")
	dir := t.TempDir()
	m.SetExportDir(dir)
	completeOfflineExport(t, &m)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || m.err != nil {
		t.Fatalf("export: %v %v", err, m.err)
	}
	out, err := capture.OpenOffline(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, out.Close)
	if out.Len() != count/2+1 {
		t.Fatal(out.Len())
	}
	for i := range out.Len() {
		p, err := out.Packet(i)
		if err != nil || p.Iface != "a" || !bytes.Equal(p.Raw, packets[2*i].Raw) || !p.Time.Equal(packets[2*i].Time) {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	press("enter")
	if m.state != viewLiveTail || !strings.Contains(m.View(), "capture changed") {
		t.Fatal(m.View())
	}
	completeOfflineExport(t, &m)
	if !strings.Contains(m.View(), "export: read frame") || strings.Contains(m.View(), "exported ") {
		t.Fatal(m.View())
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("partial export left behind: %v %v", entries, err)
	}
	press("/")
	m.filterBar.input.SetValue("iface=missing")
	press("enter")
	press("enter")
	if !strings.Contains(m.View(), "0 of 0 matches") || m.displayed.count() != 0 {
		t.Fatal(m.View())
	}
	// Clearing uses the metadata index even when a payload is no longer readable.
	press("/")
	m.filterBar.input.SetValue("")
	press("enter")
	if len(m.offline.matches) != count || m.offline.position != 0 {
		t.Fatalf("cleared filter has %d matches at %d", len(m.offline.matches), m.offline.position)
	}
	for i, index := range m.offline.matches {
		if index != i {
			t.Fatalf("restored index %d at position %d", index, i)
		}
	}
	press("enter")
	if m.state != viewLiveTail || !strings.Contains(m.View(), "capture changed") {
		t.Fatal("clearing a filter bypassed payload verification")
	}
}

// TestOfflineUntimed distinguishes missing timestamps from midnight and skips them in both directions.
func TestOfflineUntimed(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	times := []time.Time{{}, base, {}, base.Add(5 * time.Second), {}, base.Add(rewindStep), {}, base.Add(15 * time.Second), {}}
	path := filepath.Join(t.TempDir(), "mixed.pcapng")
	packets := make([]store.Packet, len(times))
	for i, at := range times {
		packets[i] = store.Packet{Time: at, Iface: "test", Raw: []byte{1, 2, 3, 4}}
	}
	if _, err := export.WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		from int
		key  string
		want int
	}{
		{"exact forward", 1, "right", 5}, {"exact backward", 5, "left", 1},
		{"first timed ahead", 2, "right", 3}, {"first timed behind", 4, "left", 3},
		{"trailing untimed", 7, "right", 7}, {"leading untimed", 1, "left", 1},
		{"short forward", 5, "right", 7}, {"short backward", 3, "left", 1},
		{"reverse interior boundary", 7, "left", 3}, {"detail", 0, "enter", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file, err := capture.OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			m := NewOfflineModel("mixed", file)
			for range tc.from {
				flowPress(&m, "j")
			}
			flowPress(&m, tc.key)
			if m.offline.position != tc.want || m.table.Cursor() != tc.want {
				t.Errorf("%s from %d moved to %d want %d", tc.key, tc.from, m.offline.position, tc.want)
			}
			if tc.key == "enter" {
				if row := m.table.Rows()[0][0]; row != "untimed" || !strings.Contains(m.View(), "Time:     untimed") {
					t.Fatalf("row %q detail %s", row, m.View())
				}
				if m.table.Rows()[1][0] != file.Metadata(1).Time.Format("15:04:05.000") {
					t.Fatal("midnight lost")
				}
			}
		})
	}
}

// TestOfflineUntimedLoad crosses many pages without treating an excluded time as a seek target.
func TestOfflineUntimedLoad(t *testing.T) {
	t.Parallel()
	const (
		count  = 4096
		cycles = 100
		budget = 10 * time.Second
	)
	packets := make([]store.Packet, count)
	for i := range packets {
		packets[i] = store.Packet{Iface: "untimed", Raw: []byte{1}}
	}
	packets[count/2].Iface = "clock"
	packets[count/2].Time = time.Unix(1, 0)
	path := filepath.Join(t.TempDir(), "mixed.pcapng")
	if _, err := export.WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	m := NewOfflineModel("mixed", file)
	flowPress(&m, "right")
	if m.offline.position != count/2 {
		t.Fatal(m.offline.position)
	}
	flowPress(&m, "/")
	m.filterBar.input.SetValue("iface=untimed")
	flowPress(&m, "enter")
	if len(m.offline.matches) != count-1 {
		t.Fatal("clock was not excluded")
	}
	start := time.Now()
	for range cycles {
		flowPress(&m, "right")
		if m.offline.position != 0 {
			t.Fatal("forward seek moved without timestamps")
		}
		flowPress(&m, "end", "left")
		if m.offline.position != count-2 {
			t.Fatal("reverse seek moved without timestamps")
		}
		flowPress(&m, "home")
	}
	if time.Since(start) > budget {
		t.Fatal("untimed navigation exceeded load budget")
	}
}

// TestOfflinePartitionOrder compares concurrent selections with a serial scan across uneven ranges.
func TestOfflinePartitionOrder(t *testing.T) {
	t.Parallel()
	const count = 200003
	frames := make([]store.Packet, count)
	raw := []byte{1, 2, 3, 4}
	for i := range frames {
		label := "common"
		if i%97 == 0 || i == count-1 {
			label = "rare"
		}
		frames[i] = store.Packet{Time: time.Unix(1, int64(i)), Iface: label, Raw: raw}
	}
	path := filepath.Join(t.TempDir(), "uneven.pcapng")
	if _, err := export.WritePcapNG(path, frames); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	original := NewOfflineModel("uneven", file)
	complete := slices.Clone(original.offline.matches)
	for _, tc := range []struct {
		name   string
		active filter.Filter
	}{
		{"all", filter.Filter{}}, {"matching protocol", filter.Filter{Proto: store.ProtoOther}},
		{"dense", filter.Filter{Iface: "common"}}, {"sparse", filter.Filter{Iface: "rare"}}, {"empty", filter.Filter{Iface: "missing"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var want []int
			for i, frame := range frames {
				if tc.active.Iface == "" || tc.active.Iface == frame.Iface {
					want = append(want, i)
				}
			}
			got := matchingOffsets(file, tc.active, nil)
			if !slices.Equal(got, want) {
				t.Fatalf("selection differs from file order: got %d positions, want %d", len(got), len(want))
			}
			next := original
			next.filterBar.active = tc.active
			next.indexMatches()
			rows := next.offline.matches
			if !slices.Equal(rows, want) || !slices.Equal(original.offline.matches, complete) {
				t.Fatal("changed selection order or pending export rows")
			}
			switch len(rows) {
			case count:
				if &rows[0] != &original.offline.matches[0] {
					t.Fatal("copied the full selection")
				}
			case 0:
				if cap(rows) != 0 {
					t.Fatalf("empty result retained %d slots", cap(rows))
				}
				for _, active := range []filter.Filter{{}, {Proto: store.ProtoOther}} {
					restored := next
					restored.filterBar.active = active
					restored.indexMatches()
					if got := restored.offline.matches; !slices.Equal(got, complete) || &got[0] != &original.offline.matches[0] {
						t.Errorf("rebuilt complete file order after a miss for %v", active)
					}
				}
			default:
				next.filterBar.active = filter.Filter{}
				next.indexMatches()
				if !slices.Equal(next.offline.matches, complete) || !slices.Equal(rows, want) {
					t.Fatal("clearing filter changed the earlier selection")
				}
				if &next.offline.matches[0] != &original.offline.matches[0] {
					t.Fatal("rebuilt complete file order after a partial match")
				}
			}
		})
	}
}

// TestOffsetPart checks when a worker must leave the original selection and use its private range.
func TestOffsetPart(t *testing.T) {
	t.Parallel()
	const start, end = 2, 6
	for _, tc := range []struct {
		name             string
		previous, chosen []int
		wantStorage      int
	}{
		{"none", []int{4, 6, 8, 10}, nil, 0},
		{"matching prefix", []int{4, 6, 8, 10}, []int{4, 6}, 0},
		{"complete", []int{4, 6, 8, 10}, []int{4, 6, 8, 10}, 0},
		{"first position missing", []int{4, 6, 8, 10}, []int{6, 8, 10}, 1},
		{"gap after prefix", []int{4, 6, 8, 10}, []int{4, 6, 10}, 1},
		{"no previous selection", nil, []int{3, 5}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests int
			var storage [end + 1]int
			original := slices.Clone(tc.previous)
			p := offsetPart{start: start, end: end, original: original, allocate: func() []int {
				requests++
				return storage[:]
			}}
			for _, index := range tc.chosen {
				p.add(index)
			}
			if requests != tc.wantStorage || !slices.Equal(original, tc.previous) || !slices.Equal(p.matched, tc.chosen) {
				t.Fatalf("result %v, original %v, requested private storage %d times", p.matched, original, requests)
			}
			if requests != 0 && (&p.matched[0] != &storage[start] || cap(p.matched) != end-start) {
				t.Fatal("worker used storage outside its own range")
			}
		})
	}
}

// TestSelectionPartitions combines a borrowed prefix, a private result, a gap and a complete range.
func TestSelectionPartitions(t *testing.T) {
	t.Parallel()
	const count = 200003
	input := make([]int, count)
	for i := range input {
		input[i] = 2*i + 1
	}
	before := slices.Clone(input)
	seen := make([]int, count)
	got := scanOffsets(count, input, func(worker, start, end int, out *offsetPart) {
		for i := start; i < end; i++ {
			seen[i]++
			switch worker {
			case 0:
				if i >= start+2 {
					continue
				}
			case 1:
				if i == start+1 {
					continue
				}
			case 2:
				continue
			}
			out.add(input[i])
		}
	})
	const second, third, last = count / 4, count / 2, 3 * count / 4
	want := slices.Concat(before[:2], before[second:second+1], before[second+2:third], before[last:])
	if !slices.Equal(before, input) || !slices.Equal(got, want) {
		t.Fatalf("selection order changed: got %d positions, want %d", len(got), len(want))
	}
	for i, visits := range seen {
		if visits != 1 {
			t.Fatalf("visited %d %d times", i, visits)
		}
	}
}

// TestOfflineFilterWorkers checks the CPU budget independently of selection correctness.
func TestOfflineFilterWorkers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		records, workers int
	}{
		{"empty", 0, 1},
		{"one page", 256, 1},
		{"below threshold", 65535, 1},
		{"second worker", 65536, 2},
		{"third worker", 131072, 3},
		{"fourth worker", 196608, 4},
		{"capped", 3000000, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := filterWorkers(tc.records); got != tc.workers {
				t.Fatalf("%d records: got %d workers, want %d", tc.records, got, tc.workers)
			}
		})
	}
}

// TestOfflineExplicitZero distinguishes timed year-one frames from adjacent simple blocks.
func TestOfflineExplicitZero(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "year-one.pcapng")
	raw := []byte{1, 2, 3, 4}
	frames := []store.Packet{{Raw: raw}, {Raw: raw, ExplicitTime: true}, {Raw: raw}, {Raw: raw, Time: time.Unix(0, 0)}}
	if _, err := export.WritePcapNG(path, frames); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	m := NewOfflineModel("year one", file)
	flowPress(&m, "right")
	if m.offline.position != 1 || m.table.Rows()[1][0] != "00:00:00.000" {
		t.Fatalf("year one selection %d: %v", m.offline.position, m.table.Rows())
	}
	flowPress(&m, "enter")
	if !strings.Contains(m.View(), "Time:     0001-01-01") {
		t.Fatal(m.View())
	}
	if view := dashboardView(file.Summary([]int{0, 1, 2, 3})); !strings.Contains(view, "2 without timestamps") || !strings.Contains(view, "Start 0001-01-01T00:00:00Z") {
		t.Fatal(view)
	}
}

// TestOfflineSeekOrder compares tie handling and fallback behavior on real indexed captures.
func TestOfflineSeekOrder(t *testing.T) {
	t.Parallel()
	base := time.Unix(1700000000, 0)
	boundary := base.Add(rewindStep)
	end := boundary.Add(rewindStep)
	ordered := []time.Time{base, base.Add(time.Nanosecond), boundary, boundary, boundary.Add(time.Nanosecond), end}
	for _, tc := range []struct {
		name          string
		stamps        []time.Time
		matches       []int
		from          int
		forward       bool
		want          int
		chronological bool
	}{
		{"first forward tie", ordered, nil, 0, true, 2, true},
		{"last reverse tie", ordered, nil, 5, false, 3, true},
		{"past fractional boundary", ordered, nil, 1, true, 4, true},
		{"reverse fractional boundary", ordered, nil, 4, false, 1, true},
		{"filtered forward", ordered, []int{0, 1, 3, 5}, 0, true, 2, true},
		{"filtered reverse", ordered, []int{0, 1, 2, 5}, 3, false, 2, true},
		{"short span forward", ordered, []int{0, 1}, 0, true, 1, true},
		{"short span reverse", ordered, []int{2, 3, 4}, 2, false, 0, true},
		{"clock jump forward", []time.Time{base, end, base, boundary}, nil, 0, true, 1, false},
		{"clock jump reverse", []time.Time{base, end, base, end}, nil, 3, false, 2, false},
		{"clock jump reverse to first", []time.Time{base, end, boundary}, nil, 2, false, 0, false},
		{"untimed first", []time.Time{{}, base, boundary, end}, nil, 0, true, 1, false},
		{"untimed middle", []time.Time{base, {}, boundary, end}, nil, 0, true, 2, false},
		{"untimed last", []time.Time{base, boundary, {}}, nil, 1, true, 1, false},
		{"year one", []time.Time{{}, base, boundary}, nil, 1, false, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			packets := make([]store.Packet, len(tc.stamps))
			for i, at := range tc.stamps {
				packets[i] = store.Packet{Time: at, ExplicitTime: tc.chronological, Raw: []byte{1, 2, 3, 4}}
			}
			path := filepath.Join(t.TempDir(), "seek.pcapng")
			if _, err := export.WritePcapNG(path, packets); err != nil {
				t.Fatal(err)
			}
			file, err := capture.OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			browser := NewOfflineModel("seek", file).offline
			if tc.matches != nil {
				browser.matches = tc.matches
			}
			browser.position = tc.from
			if got := browser.seek(tc.forward); got != tc.want {
				t.Fatalf("position %d want %d", got, tc.want)
			}
			if file.Chronological() != tc.chronological {
				t.Fatalf("chronological %v want %v", file.Chronological(), tc.chronological)
			}
		})
	}
}

// TestOfflineBlockSeek checks sparse matches across full blocks and a partially timed tail.
func TestOfflineBlockSeek(t *testing.T) {
	t.Parallel()
	const block = 32768
	base := time.Unix(1700000000, 0)
	packets := make([]store.Packet, 4*block+2)
	for i := range packets {
		packets[i] = store.Packet{Time: base, Raw: []byte{1}}
	}
	packets[1].Time = base.Add(-rewindStep)
	packets[block+2].Time = time.Time{}
	packets[block+3].Time = time.Time{}
	packets[2*block+1].Time = base.Add(rewindStep)
	for i := 3 * block; i < 4*block; i++ {
		packets[i].Time = time.Time{}
	}
	packets[4*block+1].Time = time.Time{}
	path := filepath.Join(t.TempDir(), "blocks.pcapng")
	if _, err := export.WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, tc := range []struct {
		name    string
		matches []int
		from    int
		forward bool
		want    int
	}{
		{"exact forward", []int{0, block, block + 1, 2 * block, 2*block + 1, 4 * block}, 0, true, 4},
		{"exact reverse", []int{0, 1, block, block + 1, 4 * block}, 4, false, 1},
		{"gap from untimed", []int{block + 2, 3 * block, 3*block + 2, 4 * block}, 0, true, 3},
		{"reverse gap from untimed", []int{block, 3 * block, 3*block + 2, 4*block + 1}, 3, false, 0},
		{"gap fallback", []int{0, block, 3 * block, 3*block + 2}, 0, true, 1},
		{"gap without destination", []int{3 * block, 3*block + 2, 4 * block}, 2, false, 2},
		{"gap before exact hit", []int{1, 3 * block, 3*block + 2, 4 * block}, 0, true, 3},
		{"gap before reverse hit", []int{1, 3 * block, 3*block + 2, 4 * block}, 3, false, 0},
		{"mixed forward", []int{0, block, block + 2, block + 3}, 0, true, 1},
		{"mixed reverse", []int{block + 2, block + 3, block + 4, 4 * block}, 3, false, 2},
		{"only untimed selected", []int{0, block + 2, block + 3}, 0, true, 0},
		{"forward fallback", []int{0, block, block + 1, 4*block + 1}, 0, true, 2},
		{"reverse fallback", []int{block, block + 1, 4 * block}, 2, false, 0},
		{"untimed origin", []int{1, block, block + 1, 4*block + 1}, 3, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			browser := offlineBrowser{file: file, matches: tc.matches, position: tc.from}
			if got := browser.seek(tc.forward); got != tc.want {
				t.Fatalf("position %d want %d", got, tc.want)
			}
		})
	}
}
