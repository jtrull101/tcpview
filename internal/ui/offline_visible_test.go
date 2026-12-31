package ui

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// pageFixture writes distinct timestamps, filter labels and payloads for the visible rows.
func pageFixture(t testing.TB, frames int) (string, []store.Packet) {
	t.Helper()
	packets := make([]store.Packet, frames)
	for i := range packets {
		packets[i] = store.Packet{Time: time.Unix(int64(i), 0).UTC(), Iface: []string{"even", "odd"}[i%2], Raw: bytes.Repeat([]byte{1}, i+1)}
	}
	path := filepath.Join(t.TempDir(), "visible.pcapng")
	if _, err := export.WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	return path, packets
}

// openPageFixture reopens the read-only index and keeps it alive for all parallel subtests.
func openPageFixture(t testing.TB, path string) *capture.Offline {
	t.Helper()
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, file.Close) })
	return file
}

// TestOfflineVisibleSelection checks the visible cells and original bytes after moving between pages.
func TestOfflineVisibleSelection(t *testing.T) {
	t.Parallel()
	const frames = offlinePageSize*2 + 31
	path, packets := pageFixture(t, frames)
	file := openPageFixture(t, path)
	for _, tc := range []struct {
		name   string
		keys   []string
		filter bool
		resize int
		want   int
	}{
		{"initial", nil, false, 0, 0},
		{"down through viewport", []string{"down", "down", "down", "down", "down"}, false, 0, 5},
		{"seek past viewport", []string{"right"}, false, 0, 10},
		{"seek back", []string{"right", "left"}, false, 0, 0},
		{"last partial page", []string{"end"}, false, 0, frames - 1},
		{"up across boundary", []string{"pgdown", "up"}, false, 0, offlinePageSize - 1},
		{"filtered end", []string{"end"}, true, 0, frames - 2},
		{"first after end", []string{"end", "home"}, false, 0, 0},
		{"shrink above cursor", []string{"down", "down", "down", "down"}, false, 11, 4},
		{"single row at end", []string{"end"}, false, 9, frames - 1},
		{"single row after seek", []string{"right"}, false, 8, 10},
		{"expand at last", []string{"end"}, false, 60, frames - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := update(t, NewOfflineModel("fixture", file), tea.WindowSizeMsg{Width: 100, Height: 14})
			if tc.filter {
				flowPress(&m, "/")
				m.filterBar.input.SetValue("iface=odd")
				flowPress(&m, "enter")
			}
			if len(tc.keys) == 0 {
				prior := m.table.Model
				flowPress(&m, "home", "up", "left")
				if prior != m.table.Model {
					t.Fatal("stationary selection redrew the table")
				}
			}
			flowPress(&m, tc.keys...)
			if tc.resize != 0 {
				m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: tc.resize})
			}
			stamp := file.Metadata(tc.want).Time.Format("15:04:05.000")
			const nonPacketLines = 9
			if tc.resize != 0 && m.table.Height() != max(1, tc.resize-nonPacketLines) {
				t.Fatalf("viewport height %d after resize to %d", m.table.Height(), tc.resize)
			}
			if m.offline.matches[m.offline.position] != tc.want || m.table.Cursor() != m.offline.position%offlinePageSize || strings.Count(m.table.View(), stamp) != 1 || !strings.Contains(m.View(), stamp) {
				t.Fatalf("frame %d at %s not visible at %d, cursor %d\n%s", tc.want, stamp, m.offline.position, m.table.Cursor(), m.table.View())
			}
			flowPress(&m, "enter")
			if m.state != viewDetail || !m.selected.Time.Equal(packets[tc.want].Time) || !bytes.Equal(m.selected.Raw, packets[tc.want].Raw) {
				t.Fatalf("opened a different frame at %d", tc.want)
			}
		})
	}
}

// TestOfflinePageReturn distinguishes a reusable page from a different selection, viewport or older page.
func TestOfflinePageReturn(t *testing.T) {
	t.Parallel()
	const frames = offlinePageSize*2 + 31
	path, packets := pageFixture(t, frames)
	file := openPageFixture(t, path)
	for _, tc := range []struct {
		name     string
		away     []string
		back     string
		position int
		reuse    bool
		resize   bool
	}{
		{"first after last", []string{"end"}, "home", 0, true, false},
		{"same column", []string{"pgdown"}, "pgup", 0, true, false},
		{"one row over edge", []string{"pgdown"}, "up", offlinePageSize - 1, true, false},
		{"third page displaces first", []string{"pgdown", "end"}, "home", 0, false, false},
		{"resize discards old layout", []string{"end"}, "home", 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const width, height = 100, 14
			m, _ := update(t, NewOfflineModel("return", file), tea.WindowSizeMsg{Width: width, Height: height})
			first := m
			line := m.table.View()
			flowPress(&m, tc.away...)
			if tc.resize {
				m, _ = update(t, m, tea.WindowSizeMsg{Width: width + 20, Height: height + 2})
			}
			w, h := m.table.Width(), m.table.Height()
			flowPress(&m, tc.back)
			if m.table.Width() != w || m.table.Height() != h {
				t.Fatal("stale page dimensions")
			}
			if m.table.Cursor() != tc.position || m.offline.position != tc.position || !m.displayed.at(tc.position).Time.Equal(packets[tc.position].Time) {
				t.Fatal("wrong cursor or page metadata")
			}
			if first.table.Cursor() != 0 || first.table.View() != line {
				t.Fatal("earlier model changed")
			}
			sameCells := &first.table.Rows()[0] == &m.table.Rows()[0]
			sameMetadata := first.displayed.at(0) == m.displayed.at(0)
			if sameCells != tc.reuse || sameMetadata != tc.reuse {
				t.Fatalf("wrong page reuse: cells %t metadata %t, want %t", sameCells, sameMetadata, tc.reuse)
			}
			if tc.reuse && tc.position == 0 && m.table.Model != first.table.Model {
				t.Fatal("redrew unchanged page")
			}
			flowPress(&m, "enter")
			if m.state != viewDetail || !bytes.Equal(m.selected.Raw, packets[tc.position].Raw) {
				t.Fatal("opened wrong detail on return")
			}
		})
	}
}

// TestOfflineNewPageSelection changes matches while the former second page is still recent.
func TestOfflineNewPageSelection(t *testing.T) {
	t.Parallel()
	const frames = 2*offlinePageSize + 31
	path, packets := pageFixture(t, frames)
	m := NewOfflineModel("filter", openPageFixture(t, path))
	flowPress(&m, "pgdown", "home", "/")
	m.filterBar.input.SetValue("iface=odd")
	flowPress(&m, "enter", "end")
	last := packets[frames-2]
	if m.displayed.count() != len(m.offline.matches)-offlinePageSize || !m.displayed.at(m.table.Cursor()).Time.Equal(last.Time) || !strings.Contains(m.table.View(), last.Time.Format("15:04:05.000")) {
		t.Fatal("stale rows after filter")
	}
	flowPress(&m, "enter")
	if m.state != viewDetail || !bytes.Equal(m.selected.Raw, last.Raw) {
		t.Fatal("wrong filtered detail")
	}
}

// TestOfflinePageReadRecovery requires fresh file bytes for detail even on a repeated page.
func TestOfflinePageReadRecovery(t *testing.T) {
	t.Parallel()
	path, packets := pageFixture(t, offlinePageSize+1)
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	m := NewOfflineModel("verify", file)
	flowPress(&m, "end", "home")
	run := chaos.Builder{Name: "source closed after page return", Faults: []chaos.Fault{{
		Inject:    func() { testsupport.Cleanup(t, file.Close) },
		Remediate: func() { m = NewOfflineModel("reopened", openPageFixture(t, path)) },
	}}, During: []func(*testing.T){func(t *testing.T) {
		if len(m.displayed.at(0).Raw) != 0 {
			t.Fatal("page retained payload bytes")
		}
		flowPress(&m, "enter")
		if m.err == nil || m.state == viewDetail {
			t.Fatal("stale detail from a closed file")
		}
	}}, After: []func(*testing.T){func(t *testing.T) {
		flowPress(&m, "end", "home", "enter")
		if m.err != nil || m.state != viewDetail || !bytes.Equal(m.selected.Raw, packets[0].Raw) {
			t.Fatalf("reopened detail: %v", m.err)
		}
	}}}.Build()
	run(t)
}

// BenchmarkOfflinePageReturn measures cross-page navigation including rendering a partial page.
func BenchmarkOfflinePageReturn(b *testing.B) {
	const frames = offlinePageSize*2 + 31
	path, _ := pageFixture(b, frames)
	m := NewOfflineModel("pages", openPageFixture(b, path))
	b.ReportAllocs()
	for b.Loop() {
		flowPress(&m, "end")
		_ = m.View()
		flowPress(&m, "home")
		_ = m.View()
	}
}
