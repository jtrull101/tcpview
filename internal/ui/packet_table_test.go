package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestSnapshotVisibleRows checks every visible position through line, page and resize transitions.
func TestSnapshotVisibleRows(t *testing.T) {
	t.Parallel()
	const count = 24
	frames := make([]store.Packet, count)
	for i := range frames {
		frames[i] = samplePacket(i)
		frames[i].Time = time.Unix(int64(i), 0)
	}
	for _, tc := range []struct {
		name                  string
		keys                  []string
		resize, first, cursor int
	}{
		{"top", []string{"up"}, 0, 0, 0},
		{"first page", []string{"f"}, 0, 1, 5},
		{"page then line", []string{"f", "down"}, 0, 2, 6},
		{"reverse page", []string{"f", "f", "b"}, 0, 5, 5},
		{"last page", []string{"G", "down"}, 0, 19, 23},
		{"last page grows", []string{"G"}, 17, 16, 23},
		{"last page shrinks", []string{"G"}, 12, 21, 23},
		{"home", []string{"G", "g"}, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const width = 100
			m, _ := update(t, NewModelWithSource("eth0", nil), tea.WindowSizeMsg{Width: width, Height: 14})
			m.timeline = timelineState{active: true, at: frames[0].Time}
			m.snapshot, m.rewindArchiveAt = true, m.timeline.at
			m.setRows(frames)
			for _, key := range tc.keys {
				m, _ = update(t, m, keyMsg(key))
			}
			if tc.resize != 0 {
				m, _ = update(t, m, tea.WindowSizeMsg{Width: width, Height: tc.resize})
			}
			lines := strings.Split(m.table.View(), "\n")
			if m.table.Cursor() != tc.cursor || len(lines) != m.table.Height()+1 {
				t.Fatalf("cursor %d, lines %d", m.table.Cursor(), len(lines))
			}
			for i, row := range lines[1:] {
				want := fmt.Sprintf("10.0.0.1:%d", frames[tc.first+i].SrcPort)
				if !strings.Contains(row, want) {
					t.Fatalf("visible row %d lacks %s: %q", i, want, row)
				}
			}
			detail, _ := update(t, m, keyMsg("enter"))
			if detail.selected.SrcPort != frames[tc.cursor].SrcPort {
				t.Fatal("detail lost the visible selection")
			}
		})
	}
}

// TestSnapshotPaint checks cursor highlighting, reuse and release without relying on terminal color support.
func TestSnapshotPaint(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		cursor int
	}{
		{"first", 0}, {"middle", 1}, {"scrolled", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const count = 6
			tab := newTable()
			tab.SetHeight(4)
			tab.beginSnapshot(count)
			tab.SetColumns([]table.Column{{Title: "Frame", Width: 8}})
			tab.SetCursor(tc.cursor)
			for i := range tab.Rows() {
				tab.Rows()[i] = table.Row{fmt.Sprintf("line %d", i)}
			}
			styles := table.DefaultStyles()
			calls := 0
			styles.Selected = styles.Selected.Transform(func(text string) string {
				calls++
				return "[" + strings.TrimSpace(text) + "]"
			})
			tab.renderSnapshot(styles)
			want := fmt.Sprintf("[line %d]", tc.cursor)
			for range 10 {
				if page := tab.View(); !strings.Contains(page, want) || strings.Count(page, "[line") != 1 || calls != 1 {
					t.Fatalf("wrong selected row or repeated styling: %q, %d calls", page, calls)
				}
			}
			for _, row := range tab.Model.Rows() {
				if row != nil {
					t.Fatal("navigation re-renders cached rows")
				}
			}
			tab.SetRows([]table.Row{{"live"}})
			if tab.fixed != nil || tab.rendered != "" || !strings.Contains(tab.View(), "live") {
				t.Fatal("live view retained a fixed page")
			}
		})
	}
}

// TestSnapshotPagePadding checks which prepared rows already fit without clipping.
func TestSnapshotPagePadding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		width, height int
		rows          []table.Row
		padding       string
		ready         bool
	}{
		{"unmeasured", 0, 1, []table.Row{{"ABC"}}, "", true},
		{"exact", 5, 1, []table.Row{{"ABC"}}, "", true},
		{"trailing spaces", 7, 2, []table.Row{{"ABC"}, {"123"}}, "  ", true},
		{"clipping", 4, 1, []table.Row{{"ABC"}}, "", false},
		{"incomplete", 6, 2, []table.Row{{"ABC"}}, "", false},
		{"no body", 5, 0, nil, "", false},
		{"wide second row", 5, 2, []table.Row{{"ABC"}, {"界 "}}, "", false},
		{"shorter", 6, 1, []table.Row{{"AB"}}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tab := newTable()
			tab.SetColumns([]table.Column{{Title: "ABC", Width: 3}})
			tab.SetWidth(tc.width)
			tab.SetHeight(tc.height + 1)
			if pad, ok := tab.pagePadding(tc.rows); pad != tc.padding || ok != tc.ready {
				t.Fatalf("padding %q, ready %t, want %q and %t", pad, ok, tc.padding, tc.ready)
			}
		})
	}
}

// TestFullSnapshotPage compares every cursor position against Bubbles' full viewport.
func TestFullSnapshotPage(t *testing.T) {
	t.Parallel()
	const firstWidth = 82
	for _, tc := range []struct {
		name  string
		width int
		proto store.Proto
	}{
		{"before resize", 0, "TCP"}, {"one short", firstWidth - 1, "UDP"},
		{"exact", firstWidth, "TCP"}, {"one spare", firstWidth + 1, "UDP"},
		{"wider than columns", 140, "TCP"}, {"wide characters", 140, "界"},
		{"combining characters", 83, "e\u0301"}, {"clipped", 13, "界"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const count = 24
			frames := make([]store.Packet, count)
			for i := range frames {
				frames[i] = samplePacket(i)
				frames[i].Proto = tc.proto
			}
			m := NewModelWithSource("fixture", nil)
			if tc.width != 0 {
				m, _ = update(t, m, tea.WindowSizeMsg{Width: tc.width, Height: 14})
			}
			m.snapshot, m.timeline.active = true, true
			m.setRows(frames)
			styles := table.DefaultStyles()
			for pos := range frames {
				if pos > 0 {
					m, _ = update(t, m, keyMsg("down"))
				}
				tab := m.table
				first := max(0, pos-tab.Height()+1)
				lines := make([]string, tab.Height())
				for i := range lines {
					line := " " + tab.Rows()[first+i][0] + " "
					if first+i == pos {
						line = styles.Selected.Render(line)
					}
					lines[i] = line
				}
				vp := viewport.New(tab.Width(), tab.Height())
				vp.SetContent(strings.Join(lines, "\n"))
				want := styles.Header.Render(tab.Columns()[0].Title) + "\n" + vp.View()
				if tab.Cursor() != pos || tab.View() != want {
					t.Fatalf("cursor %d: got %q want %q", pos, tab.View(), want)
				}
			}
		})
	}
}

// TestSnapshotClipping compares narrow, empty and partially visible pages to a live table.
func TestSnapshotClipping(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		w, h, n int
	}{
		{"empty", 82, 24, 0}, {"no body", 82, 9, 2}, {"one line", 82, 10, 2},
		{"tiny", 11, 15, 2}, {"wide character", 19, 17, 2}, {"long", 200, 21, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frames := []store.Packet{samplePacket(1), samplePacket(2)}
			frames[0].Proto = "界"
			size := tea.WindowSizeMsg{Width: tc.w, Height: tc.h}
			live, _ := update(t, NewModelWithSource("fixture", nil), size)
			live.setRows(frames[:tc.n])
			m, _ := update(t, NewModelWithSource("fixture", nil), size)
			m.snapshot, m.timeline.active = true, true
			m.setRows(frames[:tc.n])
			if got, want := m.table.View(), live.table.View(); got != want {
				t.Fatalf("clipped snapshot %q want %q", got, want)
			}
		})
	}
}

// TestCompactPacketTable keeps a selected row visible when the header alone fills the table budget.
func TestCompactPacketTable(t *testing.T) {
	t.Parallel()
	const width = 100
	frames := []store.Packet{samplePacket(1), samplePacket(2), samplePacket(3)}
	for _, tc := range []struct {
		name     string
		snapshot bool
	}{
		{"live", false}, {"rewind", true},
	} {
		for _, height := range []int{8, 9, 10, 11} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, height), func(t *testing.T) {
				t.Parallel()
				m, _ := update(t, NewModelWithSource("eth0", nil), tea.WindowSizeMsg{Width: width, Height: 14})
				if tc.snapshot {
					m.timeline = timelineState{active: true, at: frames[0].Time}
					m.snapshot, m.rewindArchiveAt = true, m.timeline.at
				}
				m.setRows(frames)
				m, _ = update(t, m, keyMsg("G"))
				oldView := m.table.View()
				small, _ := update(t, m, tea.WindowSizeMsg{Width: width, Height: height})
				const nonPacketLines = 9
				last := frames[len(frames)-1]
				want := fmt.Sprintf("10.0.0.1:%d", last.SrcPort)
				if small.table.Height() != max(1, height-nonPacketLines) || !strings.Contains(small.table.View(), want) || m.table.View() != oldView {
					t.Fatalf("compact viewport has %d rows, want %s visible\n%s", small.table.Height(), want, small.table.View())
				}
				detail, _ := update(t, small, keyMsg("enter"))
				if detail.selected.SrcPort != last.SrcPort {
					t.Fatal("detail lost the compact selection")
				}
			})
		}
	}
}

// TestSnapshotBindings compares the absolute selection against the complete Bubbles table.
func TestSnapshotBindings(t *testing.T) {
	t.Parallel()
	const count = 4 * offlinePageSize
	const middle = count / 2
	home, end := tea.KeyMsg{Type: tea.KeyHome}, tea.KeyMsg{Type: tea.KeyEnd}
	for _, tc := range []struct {
		name  string
		key   tea.KeyMsg
		setup func(*table.Model)
	}{
		{"line up", keyMsg("up"), nil},
		{"line down", keyMsg("down"), nil},
		{"page up", keyMsg("b"), nil},
		{"page down", keyMsg("f"), nil},
		{"half page up", keyMsg("u"), nil},
		{"half page down", keyMsg("d"), nil},
		{"home", home, nil},
		{"end", end, nil},
		{"unbound", keyMsg("x"), nil},
		{"blurred home", home, (*table.Model).Blur},
		{"blurred end", end, (*table.Model).Blur},
		{"disabled home", home, func(tab *table.Model) { tab.KeyMap.GotoTop.SetEnabled(false) }},
		{"disabled end", end, func(tab *table.Model) { tab.KeyMap.GotoBottom.SetEnabled(false) }},
		{"line before home", home, func(tab *table.Model) { tab.KeyMap.LineDown.SetKeys(home.String()) }},
		{"page before end", end, func(tab *table.Model) { tab.KeyMap.PageUp.SetKeys(end.String()) }},
		{"custom end", keyMsg("x"), func(tab *table.Model) { tab.KeyMap.GotoBottom.SetKeys("x") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frames := make([]store.Packet, count)
			for i := range frames {
				frames[i] = samplePacket(i)
			}
			m := NewModelWithSource("eth0", nil)
			m.timeline.active, m.snapshot = true, true
			m.displayed = packetSelection{packets: frames}
			m.placeSnapshot(middle)
			m.formatSnapshot()
			if tc.setup != nil {
				tc.setup(m.table.Model)
			}
			reference := *m.table.Model
			reference.SetRows(make([]table.Row, count))
			reference.SetCursor(middle)
			reference, _ = reference.Update(tc.key)
			next, _ := update(t, m, tc.key)
			want := reference.Cursor()
			if got := next.snapshotStart + next.table.Cursor(); got != want {
				t.Fatalf("snapshot cursor %d, Bubbles selected %d", got, want)
			}
			if m.snapshotStart+m.table.Cursor() != middle {
				t.Fatal("key changed the prior snapshot selection")
			}
			// Check the actual destination before SetCursor can hide an out-of-range jump.
			target := m
			row := target.shiftSnapshot(tc.key)
			if position := target.snapshotStart + row; position != want {
				t.Fatalf("unclamped target %d, Bubbles selected %d", position, want)
			}
			detail, _ := update(t, next, keyMsg("enter"))
			if detail.state != viewDetail || detail.selected.SrcPort != frames[want].SrcPort {
				t.Fatal("detail did not open the selected packet")
			}
		})
	}
}

// TestSnapshotKeyReuse checks that an in-page key preserves the prepared table and prior view.
func TestSnapshotKeyReuse(t *testing.T) {
	t.Parallel()
	const count = 4 * offlinePageSize
	for _, tc := range []struct {
		name     string
		from, to int
		key      tea.KeyMsg
	}{
		{"first page home", 1, 0, tea.KeyMsg{Type: tea.KeyHome}},
		{"last page end", count - 2, count - 1, tea.KeyMsg{Type: tea.KeyEnd}},
		{"middle line", count / 2, count/2 + 1, keyMsg("down")},
		{"middle unbound", count / 2, count / 2, keyMsg("x")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("eth0", nil)
			m.timeline.active, m.snapshot = true, true
			m.displayed = packetSelection{packets: make([]store.Packet, count)}
			m.placeSnapshot(tc.from)
			m.formatSnapshot()
			prior := m.table.View()
			next, _ := update(t, m, tc.key)
			if next.table.Model != m.table.Model || &next.table.Rows()[0] != &m.table.Rows()[0] {
				t.Fatal("in-page key rebuilt the placeholder table")
			}
			if next.snapshotStart+next.table.Cursor() != tc.to || m.snapshotStart+m.table.Cursor() != tc.from || m.table.View() != prior {
				t.Fatal("wrong selection after reusing the snapshot")
			}
		})
	}
}

// TestSnapshotCursorHandoff preserves row bounds when switching between cached and ordinary rows.
func TestSnapshotCursorHandoff(t *testing.T) {
	t.Parallel()
	const count = 8
	for _, tc := range []struct {
		name                     string
		size, position, expected int
	}{
		{"empty", 0, 2, -1}, {"negative", count, -2, 0}, {"middle", count, 3, 3}, {"past end", count, count, count - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tab := newTable()
			tab.SetRows(make([]table.Row, count))
			tab.SetCursor(1)
			if tab.Cursor() != 1 || tab.Model.Cursor() != 1 {
				t.Fatal("ordinary table lost selection")
			}
			tab.beginSnapshot(count)
			if tab.Cursor() != 1 {
				t.Fatal("snapshot did not inherit the cursor")
			}
			tab.SetCursor(tc.position)
			tab.beginSnapshot(tc.size)
			if tab.Cursor() != tc.expected {
				t.Fatalf("snapshot selected %d, want %d", tab.Cursor(), tc.expected)
			}
			tab.SetRows(make([]table.Row, count))
			if tab.Cursor() != tc.expected || tab.Model.Cursor() != tc.expected {
				t.Fatalf("ordinary table received %d, want %d", tab.Cursor(), tc.expected)
			}
		})
	}
}
