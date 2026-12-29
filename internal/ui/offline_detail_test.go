package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// detailFixture creates distinct first and last rows and an isolated export directory.
func detailFixture(t *testing.T) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "detail.pcapng")
	packets := []store.Packet{
		{Time: time.Unix(1, 0), Length: 1, Raw: []byte{1}},
		{Time: time.Unix(2, 0), Length: 2, Raw: []byte{2, 2}},
	}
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
	m := NewOfflineModel("detail", file)
	m.SetExportDir(t.TempDir())
	return m, path
}

// beginOfflineRead requires immediate feedback without reading or changing the previous model.
func beginOfflineRead(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	before := m.View()
	next, read := update(t, m, keyMsg("enter"))
	if read == nil || next.state != viewLiveTail || !strings.Contains(next.View(), "Loading packet") {
		t.Fatal("enter did not defer packet detail")
	}
	if m.View() != before || next.err != nil {
		t.Fatal("detail request changed the previous model or retained an error")
	}
	return next, read
}

// TestOfflineDetailDispatch verifies the original file in the command, including a change since Enter.
func TestOfflineDetailDispatch(t *testing.T) {
	t.Parallel()
	m, path := detailFixture(t)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	m, read := beginOfflineRead(t, m)
	touch := func(at time.Time) func() {
		return func() {
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	var failed tea.Msg
	test := chaos.Builder{
		Name:   "source changed before detail dispatch",
		Faults: []chaos.Fault{{Inject: touch(info.ModTime().Add(time.Hour)), Remediate: touch(info.ModTime())}},
		During: []func(*testing.T){func(t *testing.T) {
			failed = read()
			next, cmd := update(t, m, failed)
			if cmd != nil || next.state != viewLiveTail || !strings.Contains(next.View(), "capture changed") || strings.Contains(next.View(), "Loading packet") {
				t.Fatal("unverified frame opened or failed read still pending")
			}
			m = next
		}},
		After: []func(*testing.T){func(t *testing.T) {
			next, fresh := beginOfflineRead(t, m)
			repeated, cmd := update(t, next, failed)
			if cmd != nil || repeated.View() != next.View() {
				t.Fatal("old failure superseded a fresh detail read")
			}
			ready, cmd := update(t, repeated, fresh())
			if cmd != nil || ready.state != viewDetail || ready.err != nil || !bytes.Equal(ready.selected.Raw, []byte{1}) {
				t.Fatal("repaired detail did not open")
			}
		}},
	}
	test.Build()(t)
}

// TestOfflineDetailExit rejects a delayed command after direct shutdown, keyboard quit or export drain.
func TestOfflineDetailExit(t *testing.T) {
	t.Parallel()
	for _, exit := range []string{"shutdown", "ctrl+c", "cancel then quit", "finish export"} {
		t.Run(exit, func(t *testing.T) {
			t.Parallel()
			m, _ := detailFixture(t)
			next, read := beginOfflineRead(t, m)
			var quit tea.Cmd
			switch exit {
			case "shutdown":
				next.Shutdown()
			case "ctrl+c":
				next, quit = update(t, next, keyMsg("ctrl+c"))
			case "cancel then quit":
				next, _ = update(t, next, keyMsg("q"))
				next, quit = update(t, next, keyMsg("q"))
			case "finish export":
				writing, write := update(t, next, keyMsg("e"))
				if write == nil || writing.pendingExport == nil || strings.Contains(writing.View(), "Loading packet") {
					t.Fatal("export did not supersede detail")
				}
				path := writing.pendingExport.path
				closing, cmd := update(t, writing, keyMsg("q"))
				if cmd != nil || closing.state != viewFinishingExport {
					t.Fatal("quit did not wait for export")
				}
				next, quit = update(t, closing, write())
				f, err := capture.OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := f.Close(); err != nil || f.Len() != 2 {
					t.Fatalf("unfinished export: %d packets, %v", f.Len(), err)
				}
			}
			if !next.closed || next.ShutdownError() != nil || exit != "shutdown" && quit == nil {
				t.Fatal("detail blocked exit")
			}
			after, cmd := update(t, next, read())
			if cmd != nil || after.state == viewDetail || after.selected.Raw != nil || after.err != nil || !after.closed || strings.Contains(after.View(), "Loading packet") {
				t.Fatal("late detail changed the closed model")
			}
		})
	}
}

// TestOfflineDetailIdle ignores unsolicited replies and keeps empty searches free of disk reads.
func TestOfflineDetailIdle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		event tea.Msg
	}{
		{"empty selection", keyMsg("enter")},
		{"missing request", detailResultMsg{err: os.ErrClosed}},
		{"unrelated reply", detailResultMsg{request: &detailRequest{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewOfflineModel("empty", &capture.Offline{})
			before := m.View()
			after, cmd := update(t, m, tc.event)
			if cmd != nil || after.View() != before || after.err != nil {
				t.Fatal("idle detail changed the selection")
			}
		})
	}
}

// TestOfflineDetailCancel preserves navigation and overlays when the previous request returns late.
func TestOfflineDetailCancel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, key string
		state     viewState
		position  int
	}{
		{"escape", "esc", viewLiveTail, 0}, {"enter", "enter", viewLiveTail, 0}, {"back", "q", viewLiveTail, 0},
		{"next row", "down", viewLiveTail, 1}, {"help", "?", viewHelp, 0}, {"dashboard", "d", viewDashboard, 0},
		{"filter", "/", viewLiveTail, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := detailFixture(t)
			next, read := beginOfflineRead(t, m)
			sized, cmd := update(t, next, tea.WindowSizeMsg{Width: 120, Height: 30})
			if cmd != nil || !strings.Contains(sized.View(), "Loading packet") {
				t.Fatal("resize lost detail request")
			}
			moved, cmd := update(t, sized, keyMsg(tc.key))
			if cmd != nil && tc.key != "/" {
				t.Fatal("cancel launched another command")
			}
			if moved.state != tc.state || moved.closed || moved.offline.position != tc.position || moved.filterBar.editing != (tc.key == "/") || strings.Contains(moved.View(), "Loading packet") {
				t.Fatal("cancel lost navigation or kept the loading notice")
			}
			before := moved.View()
			after, cmd := update(t, moved, read())
			if cmd != nil || after.View() != before || after.state != tc.state || after.err != nil || after.selected.Raw != nil {
				t.Fatal("canceled packet displaced the current view")
			}
		})
	}
}

// TestOfflineDetailQueue holds delivery across repeated movements and requires just the last selection.
func TestOfflineDetailQueue(t *testing.T) {
	t.Parallel()
	m, _ := detailFixture(t)
	m, first := beginOfflineRead(t, m)
	var late tea.Msg
	var latest tea.Cmd
	test := chaos.Builder{
		Name: "detail result stalled while the selection changes",
		Faults: []chaos.Fault{{
			Inject:    func() { late = first() },
			Remediate: func() { m, latest = update(t, m, late) },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			const moves = 4095 // An odd count ends on the other row.
			const rank = (moves*95 - 1) / 100
			var samples [moves]time.Duration
			for i := range moves {
				begin := time.Now()
				key := [2]string{"j", "k"}[i%2]
				moved, nav := update(t, m, keyMsg(key))
				next, read := update(t, moved, keyMsg("enter"))
				view := next.View()
				samples[i] = time.Since(begin)
				if nav != nil || read != nil || next.offline.position != 1-i%2 || !strings.Contains(view, "Loading packet") {
					t.Fatalf("overlapping read or lost movement at %d", i)
				}
				m = next
			}
			slices.Sort(samples[:])
			t.Logf("%d selections during a stalled detail read, p95 %v", moves, samples[rank])
			if samples[rank] >= renderInterval {
				t.Fatal("slow keyboard response while awaiting detail")
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if latest == nil || m.state != viewLiveTail || m.err != nil || !strings.Contains(m.View(), "Loading packet") {
				t.Fatal("latest detail request not dispatched")
			}
			duplicate, cmd := update(t, m, late)
			if cmd != nil || duplicate.View() != m.View() {
				t.Fatal("duplicate result displaced a running read")
			}
			done := latest()
			ready, cmd := update(t, duplicate, done)
			if cmd != nil || ready.state != viewDetail || ready.err != nil || !bytes.Equal(ready.selected.Raw, []byte{2, 2}) {
				t.Fatal("wrong detail after navigation")
			}
			back, _ := update(t, ready, keyMsg("q"))
			again, cmd := update(t, back, done)
			if cmd != nil || again.state != viewLiveTail || again.offline.position != 1 || strings.Contains(again.View(), "Loading packet") {
				t.Fatal("completed read reopened after dismissal")
			}
		}},
	}
	test.Build()(t)
}

// TestOfflineDetailHints checks the advertised q action and keeps the active expression visible.
func TestOfflineDetailHints(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, expression string
	}{{"all rows", ""}, {"filtered rows", "iface=interface-0"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := detailFixture(t)
			edit, _ := update(t, m, keyMsg("/"))
			if view := edit.View(); strings.Contains(view, "q quit") || !strings.Contains(view, "esc cancel") {
				t.Error("quit advertised during filter editing")
			}
			edit.filterBar.input.SetValue(tc.expression)
			m, _ = update(t, edit, keyMsg("enter"))
			if m.filterBar.err != nil || len(m.offline.matches) == 0 {
				t.Fatalf("filter %q: %v", tc.expression, m.filterBar.err)
			}
			loading, read := beginOfflineRead(t, m)
			if view := loading.View(); !strings.Contains(view, "q cancel") || strings.Contains(view, "q quit") || !strings.Contains(view, tc.expression) {
				t.Error("wrong key hints while loading detail")
			}
			m, _ = update(t, loading, keyMsg("q"))
			m, _ = update(t, m, read())
			if view := m.View(); m.closed || m.state != viewLiveTail || strings.Contains(view, "q cancel") || strings.Count(view, "q quit") != 1 {
				t.Error("cancel did not restore the table shortcuts")
			}
		})
	}
}
