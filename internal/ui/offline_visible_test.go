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
)

// TestOfflineVisibleSelection checks the visible cells and original bytes after moving between pages.
func TestOfflineVisibleSelection(t *testing.T) {
	t.Parallel()
	const frames = offlinePageSize*2 + 31
	packets := make([]store.Packet, frames)
	for i := range packets {
		packets[i] = store.Packet{Time: time.Unix(int64(i), 0).UTC(), Iface: []string{"even", "odd"}[i%2], Raw: bytes.Repeat([]byte{1}, i+1)}
	}
	path := filepath.Join(t.TempDir(), "visible.pcapng")
	if _, err := export.WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, file.Close) })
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
