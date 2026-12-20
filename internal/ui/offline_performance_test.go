//go:build performance

package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
)

// TestOfflineResponse times a key through View after the file has been indexed.
func TestOfflineResponse(t *testing.T) {
	t.Parallel()
	const count = targetRate * 30
	const trials = 20
	const rank = (trials*95 - 1) / 100
	raw, err := tcpFrames(t, false)(0)
	if err != nil {
		t.Fatal(err)
	}
	frames := make([]store.Packet, count)
	start := time.Unix(1700000000, 0)
	for i := range frames {
		frames[i] = store.Packet{Time: start.Add(time.Duration(i) * (time.Second / targetRate)), Raw: raw, Length: len(raw), Iface: "eth0"}
	}
	path := filepath.Join(t.TempDir(), "history.pcapng")
	if _, err := export.WritePcapNG(path, frames); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	m := NewOfflineModel("history", file)
	for _, tc := range []struct {
		key, query        string
		matches, position int
	}{
		{"enter", "dport=443", count, 1},
		{"enter", "dport=80", 0, 0},
		{"enter", "", count, 1},
		{"right", "", count, targetRate*10 + 1},
	} {
		var samples [trials]time.Duration
		want := fmt.Sprintf("tcpview offline history • %d of %d matches • %d total\n", tc.position, tc.matches, count)
		for i := range samples {
			if tc.key == "enter" {
				m, _ = update(t, m, keyMsg("/"))
				m.filterBar.input.SetValue(tc.query)
			} else {
				m, _ = update(t, m, keyMsg("home"))
			}
			begin := time.Now()
			m, _ = update(t, m, keyMsg(tc.key))
			view := m.View()
			samples[i] = time.Since(begin)
			if !strings.HasPrefix(view, want) || file.Len() != count {
				t.Fatalf("%s %q: expected %s, got %s", tc.key, tc.query, want, view)
			}
		}
		slices.Sort(samples[:])
		t.Logf("%s %q p95 %v", tc.key, tc.query, samples[rank])
		if samples[rank] >= renderInterval {
			t.Errorf("%s %q exceeded %v", tc.key, tc.query, renderInterval)
		}
	}
}
