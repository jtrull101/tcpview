package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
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
	defer file.Close()
	m := NewOfflineModel("test", file)
	if m.Init() != nil || len(m.displayed) != offlinePageSize || m.displayed[0].Raw != nil {
		t.Fatal("expected bounded metadata page")
	}
	press := func(key string) {
		next, _ := m.Update(keyMsg(key))
		m = next.(Model)
	}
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
		previous := &m.displayed[0]
		samePage := step.want/offlinePageSize == m.offline.position/offlinePageSize
		press(step.key)
		if samePage != (&m.displayed[0] == previous) || !m.displayed[m.table.Cursor()].Time.Equal(packets[step.want].Time) {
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
	press("enter")
	if m.state != viewDetail || !bytes.Equal(m.selected.Raw, packets[count-1].Raw) || !m.selected.Time.Equal(packets[count-1].Time) {
		t.Fatal("wrong selected frame")
	}
	press("x")
	dir := t.TempDir()
	m.SetExportDir(dir)
	press("e")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || m.err != nil {
		t.Fatalf("export: %v %v", err, m.err)
	}
	out, err := capture.OpenOffline(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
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
	press("e")
	if !strings.Contains(m.View(), "export: read frame") {
		t.Fatal(m.View())
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("partial export left behind: %v %v", entries, err)
	}
	press("/")
	m.filterBar.input.SetValue("iface=missing")
	press("enter")
	press("enter")
	if !strings.Contains(m.View(), "0 of 0 matches") || len(m.displayed) != 0 {
		t.Fatal(m.View())
	}
}
