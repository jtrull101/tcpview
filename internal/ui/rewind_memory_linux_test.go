//go:build integration && performance

package ui

import (
	"bytes"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestRewindMemory holds a complete export across four completed scrubs and a full live archive queue.
func TestRewindMemory(t *testing.T) {
	t.Parallel()
	base := time.Unix(1700000000, 0)
	raw, err := tcpFrames(t, false)(0)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	m := NewModelWithSource("eth0", newFakeSource())
	m.SetExportDir(dir)
	defer func() { m.Shutdown() }()
	const older = 2
	loadRewindHistory(t, &m, base, raw, rewindFixture{olderWindows: older})
	verifyRewindWindow(t, &m, base, raw)

	// Delaying dispatch keeps the original bytes live even if every other view changes.
	m, export := update(t, m, keyMsg("e"))
	if export == nil || m.pendingExport == nil || m.pendingExport.count != rewindExportCount {
		t.Fatal("missing original selection")
	}
	original := m.pendingExport
	const pendingBytes = 128 << 20
	pending := pendingBytes / len(raw)
	stall := blockRewindWriter(&m, base.Add(2*rewindStep), raw, pending)
	scenario := chaos.Builder{
		Name:   "replace complete history while both writers are waiting",
		Faults: []chaos.Fault{stall},
		During: []func(*testing.T){func(t *testing.T) {
			at := base
			for i, key := range []tea.KeyType{tea.KeyLeft, tea.KeyLeft, tea.KeyRight, tea.KeyRight} {
				if key == tea.KeyLeft {
					at = at.Add(-rewindStep)
				} else {
					at = at.Add(rewindStep)
				}
				moveRewindWindow(t, &m, key, at, raw)
				if m.pendingExport != original {
					t.Fatalf("move %d replaced the original export", i)
				}
			}
			if stats := m.pipeline.Progress(); stats.Pending != pending || stats.PendingPayloadBytes != pending*len(raw) || stats.Loss() != nil {
				t.Fatalf("queue did not retain the live backlog: %+v", stats)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			stats := m.pipeline.Progress()
			if stats.Received != testsupport.Count(pending+1) || stats.Pending != 0 || stats.PendingPayloadBytes != 0 || stats.Loss() != nil {
				t.Fatalf("live queue failed to recover: %+v", stats)
			}
			t.Logf("drained %d live packets, peak %d frames and %d payload bytes", stats.Received, stats.PeakPending, stats.PeakPayloadBytes)
			m, _ = update(t, m, export())
			if m.err != nil || m.pendingExport != nil {
				t.Fatalf("original export failed: %v", m.err)
			}
			m.Shutdown()
			want := testsupport.Count((older+1)*rewindExportCount + pending + 1)
			if n := m.archive.Acknowledged(); m.ShutdownError() != nil || n != want {
				t.Fatalf("acknowledged %d of %d frames: %v", n, want, m.ShutdownError())
			}
			checkTerminalExport(t, dir, base, raw, rewindExportCount)
		}},
	}
	scenario.Build()(t)
}

// blockRewindWriter fills the buffered profile with independent payloads while the first write is blocked.
func blockRewindWriter(m *Model, start time.Time, raw []byte, pending int) chaos.Fault {
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	archive := m.archive
	first := true
	m.ring = store.NewRing(1, 0)
	pipeline := m.archiveGaps.Pipeline(m.ring, func(batch []store.Packet) (uint64, error) {
		if first {
			first = false
			close(entered)
			<-release
		}
		return archive.WriteBatch(batch)
	}, capture.BufferedQueue)
	m.pipeline = pipeline
	return chaos.Fault{
		Inject: func() {
			input := make(chan store.Packet)
			go func() { defer close(done); pipeline.Run(input) }()
			live := samplePacket(234)
			live.Length = len(raw)
			// The latest frame remains in the ring until shutdown.
			for i := range pending + 1 {
				live.Time = start.Add(time.Duration(i) * rewindFrameStep)
				live.Raw = make([]byte, len(raw))
				copy(live.Raw, raw)
				live.Summary = live.String()
				input <- live
				if i == 1 {
					<-entered
				}
			}
			close(input)
		},
		Remediate: func() { close(release); <-done },
	}
}

// moveRewindWindow measures the loading frame separately from the disk read that replaces it.
func moveRewindWindow(t *testing.T, m *Model, key tea.KeyType, at time.Time, raw []byte) {
	t.Helper()
	start := time.Now()
	next, read := update(t, *m, tea.KeyMsg{Type: key})
	*m = next
	_ = m.View()
	feedback := time.Since(start)
	if read == nil || m.exportBlockReason() == "" || m.rewindArchive != nil || feedback >= renderInterval {
		t.Fatalf("missing or slow loading view at %v after %v", at, feedback)
	}
	start = time.Now()
	*m, _ = update(t, *m, read())
	t.Logf("window %v, key through View %v, complete load %v", at, feedback, time.Since(start))
	verifyRewindWindow(t, m, at, raw)
}

// verifyRewindWindow checks complete chronological data and both boundary summaries after each read.
func verifyRewindWindow(t *testing.T, m *Model, start time.Time, raw []byte) {
	t.Helper()
	if m.err != nil || !m.showingSnapshot() || m.displayed.count() != rewindExportCount || m.exportBlockReason() != "" {
		t.Fatalf("incomplete selection of %d frames, %q: %v", m.displayed.count(), m.exportBlockReason(), m.err)
	}
	for i := range m.displayed.count() {
		packet := m.displayed.at(i)
		if !packet.Time.Equal(start.Add(time.Duration(i)*rewindFrameStep)) || !bytes.Equal(packet.Raw, raw) {
			t.Fatalf("incorrect timestamp or payload at frame %d", i)
		}
	}
	for _, i := range []int{0, rewindExportCount - 1} {
		packet := m.displayed.at(i)
		if packet.Summary != packet.String() {
			t.Fatalf("incorrect summary at frame %d", i)
		}
	}
}
