//go:build performance

package ui

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestOfflineDiskDetail exercises distant packet reads after PCAPNG indexing.
func TestOfflineDiskDetail(t *testing.T) {
	t.Parallel()
	measureDiskDetail(t, "history.pcapng", writeNGHistory)
}

// TestClassicOfflineDiskDetail applies the same detail budget to classic PCAP.
func TestClassicOfflineDiskDetail(t *testing.T) {
	t.Parallel()
	measureDiskDetail(t, "history.pcap", writeClassicHistory)
}

// measureDiskDetail marks distant frames so even a neighboring payload fails the check.
func measureDiskDetail(t *testing.T, name string, write func(*testing.T, string, []store.Packet)) {
	t.Helper()
	const trials = 20
	const rank = (trials*95 - 1) / 100
	// Coprime with trials so all positions are visited in nonsequential order.
	const step = 7
	var targets [trials]int
	var expected [trials]store.Packet
	file, path := openOfflineHistory(t, name, time.Second/targetRate, func(t *testing.T, path string, frames []store.Packet) {
		t.Helper()
		generate := tcpFrames(t, true)
		for i := range trials {
			pos := (i * step % trials) * (len(frames) - 1) / (trials - 1)
			raw, err := generate(testsupport.Count(pos))
			if err != nil {
				t.Fatal(err)
			}
			frames[pos].Raw = bytes.Clone(raw)
			targets[i], expected[i] = pos, frames[pos]
		}
		write(t, path, frames)
	})
	m := NewOfflineModel("history", file)
	adviseOfflineCache(t, path)
	var samples [trials]time.Duration
	for i, pos := range targets {
		m.offline.position = pos
		m.loadPage()
		begin := time.Now()
		pending, read := update(t, m, keyMsg("enter"))
		if read == nil || !strings.Contains(pending.View(), "Loading packet") {
			t.Fatalf("missing read for frame %d", pos)
		}
		// Charge both renders and the full read to the original Enter deadline.
		m, _ = update(t, pending, read())
		view := m.View()
		samples[i] = time.Since(begin)
		if m.err != nil || m.state != viewDetail || !strings.Contains(view, "Protocol: TCP") || !m.selected.Time.Equal(expected[i].Time) || !bytes.Equal(m.selected.Raw, expected[i].Raw) {
			t.Fatalf("incorrect detail at %d: %v", pos, m.err)
		}
		m, _ = update(t, m, keyMsg("x"))
	}
	slices.Sort(samples[:])
	t.Logf("%d indexed frames, detail p95 %v, maximum %v", file.Len(), samples[rank], samples[trials-1])
	if file.Len() != offlineHistoryCount || samples[rank] >= renderInterval {
		t.Fatal("offline detail workload missed its target")
	}
}

// adviseOfflineCache requests eviction of only the test fixture after flushing its dirty pages.
func adviseOfflineCache(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED); err != nil {
		t.Fatal(err)
	}
}
