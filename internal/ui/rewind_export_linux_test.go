//go:build integration && performance

package ui

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

const rewindExportCount = int(2*rewindWindow/time.Second) * targetRate
const rewindFrameStep = time.Second / targetRate

// rewindFixture selects complete older windows and optional interleaved interface records.
type rewindFixture struct {
	olderWindows   int
	alternateEvery int
}

// TestRewindExportResponse measures the key after a full ten-second snapshot is ready.
func TestRewindExportResponse(t *testing.T) {
	t.Parallel()
	base := time.Unix(1700000000, 0)
	raw, err := tcpFrames(t, false)(0)
	if err != nil {
		t.Fatal(err)
	}
	source := newFakeSource()
	m := NewModelWithSource("eth0", source)
	dir := t.TempDir()
	m.SetExportDir(dir)
	loadRewindHistory(t, &m, base, raw, rewindFixture{})
	initial := fmt.Sprintf("tcpview - rewound: eth0  (%d packets shown)", rewindExportCount)
	controller, reader, done := startTerminalAt(t, m, offlineExportBudget, initial)
	key := exportKeyTimer(t, controller, reader)
	feedback := key("e", fmt.Sprintf("exporting %d packet(s) to ", rewindExportCount))
	// Cross the window boundary in both directions while the export owns its selection.
	older := key("\x1b[D", "REWOUND to "+base.Add(rewindWindow-rewindStep).Format("15:04:05"))
	newer := key("\x1b[C", "REWOUND to "+base.Add(rewindWindow).Format("15:04:05"))
	t.Logf("earlier window feedback %v later window feedback %v", older, newer)
	if older >= renderInterval || newer >= renderInterval {
		t.Error("rewind export blocked scrubbing")
	}
	// Returning to live can release the displayed snapshot before the write finishes.
	source.packets <- samplePacket(1)
	back := key("L", liveMarker)
	t.Logf("export feedback %v return to live %v", feedback, back)
	if feedback >= renderInterval || back >= renderInterval {
		t.Error("rewind export blocked the event loop")
	}
	const trials = 20
	var help, live [trials]time.Duration
	for i := range trials {
		help[i] = key("?", helpMarker)
		live[i] = key("q", liveMarker)
	}
	open95, back95 := historyP95(help[:]), historyP95(live[:])
	t.Logf("help p95 %v live p95 %v", open95, back95)
	if open95 >= renderInterval || back95 >= renderInterval {
		t.Error("rewind export blocked navigation")
	}
	closing := key("q", exportExitMarker)
	t.Logf("quit feedback %v", closing)
	if closing >= renderInterval {
		t.Error("rewind export blocked quit feedback")
	}
	if err := controller.SetReadDeadline(time.Now().Add(offlineExportBudget)); err != nil {
		t.Fatal(err)
	}
	result := finishCaptureTerminal(controller, done)
	if n := m.archive.Acknowledged(); result.err != nil || !source.closed || n != uint64(rewindExportCount)+1 {
		t.Fatalf("lost live input during export: %d acknowledged, closed %t: %v", n, source.closed, result.err)
	}
	checkTerminalExport(t, dir, base, raw, rewindExportCount)
}

// loadRewindHistory loads the newest ten seconds of an indexed capture that starts its last window at base.
func loadRewindHistory(t *testing.T, m *Model, base time.Time, raw []byte, fixture rewindFixture) {
	t.Helper()
	dir := t.TempDir()
	device, err := archiveDevice(dir, *requireRotational)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("archive device %s rotational=%t", filepath.Base(device.dir), device.rotational)
	session := store.NewArchiveSession()
	// One GiB per window plus a GiB for headers, link bytes and the concurrent queue.
	capBytes := int64(2+fixture.olderWindows) << 30
	writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: session, Binary: true, HDD: true, MaxTotalBytes: capBytes})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	})
	m.EnableArchive(writer, session.Reader(dir))
	m.EnableArchiveBuffering()
	m.startPipeline()
	frame := gopacket.NewPacket(raw, layers.LayerTypeEthernet, gopacket.Default)
	packet, err := capture.Decode(frame, "eth0")
	if err != nil {
		t.Fatal(err)
	}
	packet.LinkType, packet.HasLinkType = uint16(layers.LinkTypeEthernet), true
	var batch [batchFrames]store.Packet
	for first := -fixture.olderWindows * rewindExportCount; first < rewindExportCount; first += len(batch) {
		part := batch[:min(len(batch), rewindExportCount-first)]
		for i := range part {
			packet.Time = base.Add(time.Duration(first+i) * rewindFrameStep)
			part[i] = packet
			if fixture.alternateEvery != 0 && (first+i)%fixture.alternateEvery == 0 {
				part[i].Iface = "eth1"
			}
			part[i].Summary = part[i].String()
		}
		if failed, err := writer.WriteBatch(part); err != nil || failed != 0 {
			t.Fatalf("seed history: %d failures: %v", failed, err)
		}
	}
	m.timeline = timelineState{active: true, at: base.Add(rewindWindow)}
	if fixture.olderWindows != 0 {
		// Put the inclusive window boundaries between two consecutive frames.
		m.timeline.at = m.timeline.at.Add(-rewindFrameStep / 2)
	}
	loadAfterRewindBurst(t, m)
	if !m.snapshot || m.displayed.count() != rewindExportCount || m.exportBlockReason() != "" {
		t.Fatalf("expected complete history, got %d frames with %q", m.displayed.count(), m.exportBlockReason())
	}
}

// loadAfterRewindBurst dispatches obsolete commands in reverse order before accepting the final full window.
func loadAfterRewindBurst(t *testing.T, m *Model) {
	t.Helper()
	const moves = 100
	var delayed [moves]tea.Cmd
	var latencies [moves]time.Duration
	for i := range delayed {
		key := tea.KeyLeft
		if i%2 == 1 {
			key = tea.KeyRight
		}
		begin := time.Now()
		*m, delayed[i] = update(t, *m, tea.KeyMsg{Type: key})
		_ = m.View()
		latencies[i] = time.Since(begin)
		if delayed[i] == nil || m.exportBlockReason() == "" {
			t.Fatalf("move %d did not start loading", i)
		}
	}
	// The final reload revisits the same timestamp as the last abandoned command.
	newest := m.rewindMoved()
	if newest == nil {
		t.Fatal("missing final archive request")
	}
	for i := len(delayed) - 1; i >= 0; i-- {
		if msg := delayed[i](); msg != nil {
			t.Fatalf("obsolete move %d returned %T", i, msg)
		}
	}
	p95 := historyP95(latencies[:])
	t.Logf("%d canceled moves, key through View p95 %v", moves, p95)
	if p95 >= renderInterval {
		t.Error("abandoned archive commands blocked scrubbing")
	}
	*m, _ = update(t, *m, newest())
}
