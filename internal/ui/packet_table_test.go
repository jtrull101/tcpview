package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/table"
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
