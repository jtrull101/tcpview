package ui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestSourceIngestion verifies a single command drains queued packets without per-frame UI work.
func TestSourceIngestion(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	src := m.source.(*fakeSource)
	const count = ringCapacity + 5
	src.packets = make(chan store.Packet, count)
	for i := range count {
		src.packets <- samplePacket(i)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	m, consume := update(t, m, waitForPacket(src)())
	m, _ = update(t, m, tickMsg(time.Now()))
	m, _ = update(t, m, consume())
	if !m.dirty {
		t.Fatal("completion did not mark new frames for redraw")
	}
	m, _ = update(t, m, tickMsg(time.Now()))
	if m.ring.Len() != ringCapacity || m.displayed.count() != ringCapacity {
		t.Errorf("ring=%d displayed=%d, want %d", m.ring.Len(), m.displayed.count(), ringCapacity)
	}
	m, _ = update(t, m, sourceErrMsg{err: errors.New("offline")})
	for _, want := range []string{"stopped", "received 1005 |", "source errors 1 | archive pending 0 dropped 0 failed 0"} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("missing %q in %s", want, m.View())
		}
	}
	m, _ = update(t, m, keyMsg("?"))
	want := fmt.Sprintf("Archive pending 0 frames, 0 payload bytes | peaks %d frames, %d payload bytes", m.progress.PeakPending, m.progress.PeakPayloadBytes)
	if m.progress.PeakPending == 0 || !strings.Contains(m.View(), want) {
		t.Fatalf("missing drained archive peaks %q", want)
	}
	m, _ = update(t, m, keyMsg("q"))
	m, _ = update(t, m, keyMsg("q"))
	got, err := m.archiveReader.Range(time.Time{}, time.Now())
	if err != nil || len(got) != count {
		t.Fatalf("archived %d: %v", len(got), err)
	}
}

// TestEmptyCaptureStopped verifies that EOF before the first frame is visible.
func TestEmptyCaptureStopped(t *testing.T) {
	t.Parallel()
	src := newFakeSource()
	m := NewModelWithSource("eth0", src)
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	m, _ = update(t, m, waitForPacket(src)())
	if !strings.Contains(m.View(), "stopped") {
		t.Fatal("closed source still labelled live")
	}
}

// TestPipelineScrub checks stale history is hidden between switching windows and loading the next snapshot.
func TestPipelineScrub(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	p := samplePacket(1)
	m, _ = update(t, m, packetMsg(p))
	m.timeline = timelineState{active: true, at: p.Time}
	m = loadRewindWindow(t, m)
	if m.displayed.count() != 1 {
		t.Fatal("missing resident frame")
	}
	m, _ = update(t, m, keyMsg("left"))
	if m.displayed.count() != 0 {
		t.Fatal("previous snapshot leaked into pending view")
	}
}

// TestQuitBeforeHandoff checks queued source frames survive shutdown before the UI receives its first frame.
func TestQuitBeforeHandoff(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	src := m.source.(*fakeSource)
	p := samplePacket(1)
	src.packets <- p
	m, _ = update(t, m, keyMsg("q"))
	got, err := m.archiveReader.Range(p.Time, p.Time)
	if err != nil || len(got) != 1 || got[0].SrcPort != p.SrcPort {
		t.Fatalf("before handoff saved %d of 1: %v", len(got), err)
	}
}

// TestQuitDuringHandoff checks an undelivered bootstrap message and later packets are retained in order.
func TestQuitDuringHandoff(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	src := m.source.(*fakeSource)
	first := samplePacket(1)
	second := samplePacket(2)
	second.Time = first.Time.Add(time.Second)
	src.packets <- first
	src.packets <- second
	batch := m.Init()().(tea.BatchMsg)
	pending := batch[0]()
	m, _ = update(t, m, keyMsg("ctrl+c"))
	m, _ = update(t, m, pending)
	got, err := m.archiveReader.Range(first.Time, second.Time)
	if err != nil || len(got) != 2 || got[0].SrcPort != first.SrcPort || got[1].SrcPort != second.SrcPort {
		t.Fatalf("shutdown saved %d of 2: %v", len(got), err)
	}
}

// TestInitialCaptureTickOwnership verifies an already running capture owns the only redraw chain.
func TestInitialCaptureTickOwnership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		hasSource bool
	}{
		{"no source leaves redraw unarmed", false}, {"live source arms redraw", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var source capture.Source
			if tc.hasSource {
				source = newFakeSource()
			}
			m := NewModelWithSource("eth0", source)
			if m.ticking != tc.hasSource || (m.Init() != nil) != tc.hasSource {
				t.Fatalf("source present %v, ticking %v", tc.hasSource, m.ticking)
			}
			m, cmd := update(t, m, sourceOpenedMsg{source: newFakeSource()})
			batch := cmd().(tea.BatchMsg)
			const readers = 2
			want := readers
			if !tc.hasSource {
				want++
			}
			if !m.ticking || len(batch) != want {
				t.Fatalf("got %d commands, want %d", len(batch), want)
			}
		})
	}
}

// TestQuitPendingSwitch verifies ownership before, during and after the asynchronous open.
func TestQuitPendingSwitch(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"before", "during", "after"} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			m, _ := liveOn(t, 2)
			started, release := make(chan struct{}), make(chan struct{})
			src := newFakeSource()
			m.open = func(string) (capture.Source, error) { close(started); <-release; return src, nil }
			m, open := update(t, m, keyMsg("tab"))
			switch phase {
			case "before":
				m, _ = update(t, m, keyMsg("q"))
				close(release)
				if open() != nil {
					t.Error("opened after exit")
				}
				select {
				case <-started:
					t.Error("opener ran after exit")
				default:
				}
				return
			case "during":
				done := make(chan struct{})
				go func() { defer close(done); open() }()
				<-started
				m, _ = update(t, m, keyMsg("ctrl+c"))
				close(release)
				<-done
			case "after":
				close(release)
				msg := open()
				m, _ = update(t, m, keyMsg("q"))
				m, _ = update(t, m, msg)
			}
			if !src.closed || m.source != nil {
				t.Fatal("abandoned capture still open")
			}
		})
	}
}

// TestSwitchDrainFailure keeps the next source usable and reports prior retention loss at exit.
func TestSwitchDrainFailure(t *testing.T) {
	t.Parallel()
	m, r := liveOn(t, 2)
	loss := errors.New("archive queue overflow")
	m.finishSwitch = func() error { return loss }
	m = press(t, m, "tab")
	if len(r.names) != 2 || m.source == nil {
		t.Error("failed drain prevented new capture")
	}
	if !strings.Contains(m.View(), loss.Error()) {
		t.Error("missing loss warning")
	}
	m, _ = update(t, m, keyMsg("q"))
	if !errors.Is(m.ShutdownError(), loss) {
		t.Fatal("lost shutdown failure")
	}
}

// TestRepeatedPickerSubmit ensures a newer result cannot overtake a deferred drain.
func TestRepeatedPickerSubmit(t *testing.T) {
	t.Parallel()
	m, r := pickOn(t, 3)
	old := r.last()
	loss := errors.New("prior archive failure")
	m.finishSwitch = func() error { return loss }
	m = press(t, m, "down")
	m, first := update(t, m, keyMsg("enter"))
	m, second := update(t, m, keyMsg("enter"))
	m, _ = update(t, m, second())
	if !old.closed {
		t.Error("new capture opened before the previous drain")
	}
	m, _ = update(t, m, keyMsg("q"))
	if !errors.Is(m.ShutdownError(), loss) {
		t.Error("lost previous drain error")
	}
	if msg := first(); msg != nil {
		t.Fatalf("late command reopened capture: %T", msg)
	}
}

// reportingSource models a local source that can temporarily lose access to statistics.
type reportingSource struct {
	kernel, device int
	*fakeSource
	available bool
}

// CaptureDrops returns synthetic source loss independently of the archive.
func (s *reportingSource) CaptureDrops() (int, int, bool) { return s.kernel, s.device, s.available }

// TestCaptureDropDisplay distinguishes unavailable statistics from reported kernel loss.
func TestCaptureDropDisplay(t *testing.T) {
	t.Parallel()
	src := &reportingSource{fakeSource: newFakeSource()}
	m := NewModelWithSource("eth0", src)
	for _, tc := range []struct {
		name           string
		available      bool
		kernel, device int
		want           string
	}{
		{"initial", false, 0, 0, "source drops unavailable"},
		{"zero", true, 0, 0, "libpcap | kernel drops 0 | interface drops 0"},
		{"reported", true, 7, 3, "libpcap | kernel drops 7 | interface drops 3"},
		{"failed", false, 7, 3, "source drops unavailable"},
		{"recovered", true, 7, 3, "libpcap | kernel drops 7 | interface drops 3"},
	} {
		src.available, src.kernel, src.device = tc.available, tc.kernel, tc.device
		m, _ = update(t, m, tickMsg(time.Now()))
		view := m.View()
		if !strings.Contains(view, tc.want) || strings.Contains(view, "source drops unavailable") == tc.available || strings.Contains(view, "kernel drops") != tc.available {
			t.Errorf("%s: expected %q", tc.name, tc.want)
		}
	}
	m, _ = update(t, m, keyMsg("?"))
	if !strings.Contains(m.View(), "Zero libpcap drops do not guarantee lossless capture.") {
		t.Error("missing counter limitation in help")
	}
	remote := NewModelWithSource("host (eth0)", newFakeSource())
	remote, _ = update(t, remote, tickMsg(time.Now()))
	if !strings.Contains(remote.View(), "source drops unavailable") {
		t.Error("unsupported source must distinguish missing stats from zero")
	}
}

// remoteStreamSource exposes session transitions without generating source errors.
type remoteStreamSource struct {
	*fakeSource
	streaming bool
	gaps      uint64
}

// StreamStatus returns the current synthetic stream state.
func (s *remoteStreamSource) StreamStatus() (bool, uint64) { return s.streaming, s.gaps }

// TestRemoteStreamStatus keeps gaps visible after recovery, including a clean EOF.
func TestRemoteStreamStatus(t *testing.T) {
	t.Parallel()
	src := &remoteStreamSource{fakeSource: newFakeSource()}
	m := NewModelWithSource("host (eth0)", src)
	if !strings.Contains(m.View(), "connecting | stream gaps 0") {
		t.Error("missing connection state before first tick")
	}
	for _, tc := range []struct {
		active bool
		gaps   uint64
		want   string
	}{
		{false, 0, "connecting | stream gaps 0"},
		{true, 0, "capturing | stream gaps 0"},
		{false, 1, "reconnecting | stream gaps 1"},
		{true, 1, "capturing | stream gaps 1"},
		{false, 2, "reconnecting | stream gaps 2"},
	} {
		src.streaming, src.gaps = tc.active, tc.gaps
		m, _ = update(t, m, tickMsg(time.Now()))
		if !strings.Contains(m.View(), tc.want) || !strings.Contains(m.View(), "source drops unavailable") {
			t.Errorf("missing %q or unavailable drops", tc.want)
		}
	}
}

// TestArchiveHelp distinguishes current pressure from independent maxima.
func TestArchiveHelp(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	m.state = viewHelp
	m.progress = capture.Progress{Pending: 17, PendingPayloadBytes: 18122, PeakPending: 50128, PeakPayloadBytes: 64 << 20}
	if !strings.Contains(m.View(), "Archive pending 17 frames, 18122 payload bytes | peaks 50128 frames, 67108864 payload bytes") {
		t.Error("missing archive pressure at capacity")
	}
	if !strings.Contains(m.View(), "queue full 0, payload limit 0") {
		t.Fatal("missing zero loss counts")
	}
	m.archive = nil
	if m.View() != helpText {
		t.Error("archive pressure visible without an archive")
	}
}

// BenchmarkRewindRefresh isolates capture ticks after the first historical table has rendered.
func BenchmarkRewindRefresh(b *testing.B) {
	m := NewModelWithSource("eth0", nil)
	frame := samplePacket(0)
	m.timeline = timelineState{active: true, at: frame.Time}
	m.snapshot = true
	m.rewindArchiveAt = frame.Time
	m.rewindArchive = make([]store.Packet, capture.ArchiveQueueCapacity)
	for i := range m.rewindArchive {
		m.rewindArchive[i] = frame
	}
	m.refreshRows()
	for b.Loop() {
		m.dirty = true
		next, _ := m.Update(tickMsg(frame.Time))
		m = next.(Model)
	}
}

// TestPipelineRewindRefresh checks that new frames update counters without rebuilding fixed rows.
func TestPipelineRewindRefresh(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, tc.binary)
			source := m.source.(*fakeSource)
			first, second := samplePacket(1), samplePacket(2)
			second.Time = first.Time
			source.packets = make(chan store.Packet, 2)
			source.packets <- first
			source.packets <- second
			if err := source.Close(); err != nil {
				t.Fatal(err)
			}
			m, consume := update(t, m, waitForPacket(source)())
			m.timeline = timelineState{active: true, at: first.Time}
			m = loadRewindWindow(t, m)
			if !m.snapshot || m.displayed.count() != 1 {
				t.Fatal("missing pipeline snapshot")
			}
			original := m.displayed.at(0)
			m, _ = update(t, m, consume())
			m, next := update(t, m, tickMsg(first.Time))
			if next == nil || m.dirty || m.progress.Received != 1 || m.displayed.count() != 1 || m.displayed.at(0) != original {
				t.Fatal("live arrival rebuilt a fixed rewind window or lost progress")
			}
			m, _ = update(t, m, keyMsg("/"))
			m.filterBar.input.SetValue("dport=9999")
			m, _ = update(t, m, keyMsg("enter"))
			if m.displayed.count() != 0 {
				t.Fatal("filter did not refresh historical rows")
			}
			m, _ = update(t, m, keyMsg("/"))
			m.filterBar.input.SetValue("")
			m, _ = update(t, m, keyMsg("enter"))
			if m.displayed.count() != 1 {
				t.Fatal("clearing filter lost historical rows")
			}
			m, _ = update(t, m, keyMsg("L"))
			if m.displayed.count() != 2 {
				t.Fatal("return to live lost an arrival")
			}
		})
	}
}

// TestRewindRefreshScope checks stale snapshots cannot suppress ring updates.
func TestRewindRefreshScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                      string
		active, snapshot, current bool
	}{
		{"returned live", false, true, true},
		{"pending scrub", true, true, false},
		{"ring and archive merge", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("eth0", nil)
			frame := samplePacket(1)
			m.timeline = timelineState{active: tc.active, at: frame.Time}
			if tc.current {
				m.rewindArchiveAt = frame.Time
			}
			m.snapshot = tc.snapshot
			m, _ = update(t, m, packetMsg(frame))
			m, _ = update(t, m, tickMsg(frame.Time))
			if m.displayed.count() != 1 || m.displayed.at(0).SrcPort != frame.SrcPort {
				t.Fatal("stale snapshot blocked current rows")
			}
		})
	}
}

// TestRewindRefreshLoad measures navigation through a loaded window while capture ticks continue.
func TestRewindRefreshLoad(t *testing.T) {
	t.Parallel()
	measureRewindRefresh(t, NewModelWithSource("eth0", nil))
}

// measureRewindRefresh includes the capture tick, cursor movement and complete terminal view.
func measureRewindRefresh(t *testing.T, m Model) {
	t.Helper()
	const steps = 100
	frame := samplePacket(0)
	m.timeline = timelineState{active: true, at: frame.Time}
	m.pendingRewind = &frame.Time
	frames := make([]store.Packet, capture.ArchiveQueueCapacity)
	for i := range frames {
		frames[i] = frame
	}
	m, _ = update(t, m, archiveWindowMsg{request: m.pendingRewind, snapshot: true, pkts: frames})
	var durations [steps]time.Duration
	for i := range steps {
		m, _ = update(t, m, packetMsg(frame))
		start := time.Now()
		m, _ = update(t, m, tickMsg(frame.Time))
		m, _ = update(t, m, keyMsg("down"))
		view := m.View()
		durations[i] = time.Since(start)
		if m.table.Cursor() != i+1 || !strings.Contains(view, "50000 packets shown") {
			t.Fatalf("navigation failed at step %d", i)
		}
	}
	slices.Sort(durations[:])
	const rank = (steps*95 - 1) / 100
	t.Logf("rewind tick, down and view p95 %v", durations[rank])
	if durations[rank] >= renderInterval {
		t.Fatal("rewind navigation exceeded the render budget")
	}
}

// TestArchiveHelpStall keeps loss causes visible through a blocked batch and recovery.
func TestArchiveHelpStall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		queued, overflow int
		payload          int
		want             string
	}{
		{"queue overflow", capture.ArchiveQueueCapacity, 3, 1024, "queue full 3, payload limit 0"},
		{"payload overflow", 0, 2, 64 << 20, "queue full 0, payload limit 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			m.state = viewHelp
			m.ring = store.NewRing(1, 0)
			synctest.Test(t, func(t *testing.T) {
				input := make(chan store.Packet)
				release := make(chan struct{})
				entered := make(chan struct{})
				first := true
				m.pipeline = capture.NewPipeline(m.ring, func(batch []store.Packet) (uint64, error) {
					if first {
						first = false
						close(entered)
						<-release
						return uint64(len(batch)), errors.New("private storage detail")
					}
					return 0, nil
				})
				go m.pipeline.Run(input)
				frame := samplePacket(1)
				frame.Raw = make([]byte, tc.payload)
				check := func(t *testing.T, pending int, failed uint64) {
					m, _ = update(t, m, tickMsg(time.Now()))
					view := m.View()
					want := fmt.Sprintf("%s), writes failed %d, longest drop run %d frames", tc.want, failed, tc.overflow)
					if m.progress.Pending != pending || m.progress.Dropped != testsupport.Count(tc.overflow) || !strings.Contains(view, want) || strings.Contains(view, "private storage detail") {
						t.Fatalf("expected %q at pending %d, progress %+v, help %s", want, pending, m.progress, view)
					}
				}
				scenario := chaos.Builder{
					Name: tc.name,
					Faults: []chaos.Fault{{Inject: func() {
						input <- frame
						input <- frame
						<-entered
						for range tc.queued + tc.overflow {
							input <- frame
						}
						close(input)
						synctest.Wait()
					}, Remediate: func() { close(release); synctest.Wait() }}},
					During: []func(*testing.T){func(t *testing.T) { check(t, tc.queued+1, 0) }},
					After:  []func(*testing.T){func(t *testing.T) { check(t, 0, 1) }},
				}
				scenario.Build()(t)
			})
		})
	}
}

// TestRewindBlockedWriter keeps buffered records accessible until disk history replaces the preview.
func TestRewindBlockedWriter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
		recent bool
	}{
		{"jsonl", false, false},
		{"recent-jsonl", false, true},
		{"binary", true, false},
		{"recent-binary", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, _ := archivedModelWithFormat(t, tc.binary)
				m.ring = store.NewRing(1, 0)
				start := time.Now().Add(-rewindStep)
				unit := time.Second
				selection := timelineState{active: true, at: start}
				if tc.recent {
					unit = 50 * time.Millisecond
					selection = timelineState{active: true, recent: true, at: start.Add(2 * unit)}
				}
				frame := func(port int, offset time.Duration) store.Packet {
					p := samplePacket(port)
					p.Time = start.Add(offset)
					return p
				}
				if err := m.archive.Write(frame(1, -unit)); err != nil {
					t.Fatal(err)
				}
				input := make(chan store.Packet)
				entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
				first := true
				archive := m.archive
				m.pipeline = capture.NewPipeline(m.ring, func(batch []store.Packet) (uint64, error) {
					if first {
						first = false
						close(entered)
						<-release
					}
					return archive.WriteBatch(batch)
				})
				var load tea.Cmd
				scenario := chaos.Builder{
					Name: tc.name,
					Faults: []chaos.Fault{{Inject: func() {
						go func() { defer close(done); m.pipeline.Run(input) }()
						input <- frame(3, unit)
						input <- frame(2, 0)
						<-entered
						input <- frame(4, unit)
						input <- frame(5, 2*unit)
						input <- frame(6, 2*rewindStep)
						close(input)
						// A channel send alone does not prove the final frame has entered the ring.
						synctest.Wait()
						if n := m.pipeline.Progress().Received; n != 5 {
							t.Fatalf("pipeline received %d frames before the stall check", n)
						}
					}, Remediate: func() { close(release); <-done }}},
					During: []func(*testing.T){func(t *testing.T) {
						m.timeline = selection
						load = m.rewindMoved()
						if load == nil || m.displayed.count() != 4 || m.displayed.at(0).SrcPort != 1002 || m.displayed.at(1).SrcPort != 1003 || m.displayed.at(2).SrcPort != 1004 {
							t.Fatalf("expected queued rows in stable time order, got %v", m.displayed)
						}
						m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 10})
						m, _ = update(t, m, keyMsg("down"))
						if !strings.Contains(m.table.View(), "10.0.0.1:1003") || strings.Contains(m.table.View(), "10.0.0.1:1002") {
							t.Fatal("stalled writer hid the selected preview row")
						}
						m, _ = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 20})
						m, _ = update(t, m, keyMsg("left"))
						if m.displayed.count() != 0 || strings.Contains(m.table.View(), "10.0.0.1:1003") {
							t.Fatal("scrubbing reused a preview from the previous window")
						}
						m, _ = update(t, m, keyMsg("L"))
						if m.rewindPreview != nil || m.exportBlockReason() != "" || !strings.Contains(m.table.View(), "10.0.0.1:1006") {
							t.Fatalf("return to live retained preview state: displayed %v, progress %+v, view %q", m.displayed, m.pipeline.Progress(), m.table.View())
						}
						m.timeline = selection
						load = m.rewindMoved()
						if !strings.Contains(m.View(), "loading history") || m.exportBlockReason() == "" {
							t.Fatal("partial preview enabled export")
						}
						m, _ = update(t, m, keyMsg("/"))
						m.filterBar.input.SetValue("sport=1002")
						m, _ = update(t, m, keyMsg("enter"))
						if m.displayed.count() != 1 || m.displayed.at(0).SrcPort != 1002 {
							t.Fatal("filter lost queued row")
						}
						m, _ = update(t, m, keyMsg("/"))
						m.filterBar.input.SetValue("")
						m, _ = update(t, m, keyMsg("enter"))
					}},
					After: []func(*testing.T){func(t *testing.T) {
						m, _ = update(t, m, load())
						if m.displayed.count() != 5 || m.exportBlockReason() != "" || !strings.Contains(m.table.View(), "10.0.0.1:1001") {
							t.Fatalf("incomplete recovery: %v", m.displayed)
						}
						for i := range m.displayed.count() {
							p := m.displayed.at(i)
							if p.SrcPort != uint16(1001+i) {
								t.Fatalf("position %d: %v", i, p)
							}
						}
					}},
				}
				scenario.Build()(t)
			})
		})
	}
}

// TestRewindArchiveLoss rejects a partial window even after a fresh visit and a healthy read.
func TestRewindArchiveLoss(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{
		{"jsonl", false}, {"binary", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, tc.binary)
			m.SetExportDir(t.TempDir())
			m.ring = store.NewRing(1, 0)
			lost, kept, later := samplePacket(1), samplePacket(2), samplePacket(3)
			kept.Time = lost.Time.Add(time.Second)
			later.Time = lost.Time.Add(2 * rewindStep)
			archive := m.archive
			entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			input := make(chan store.Packet)
			pipeline := capture.NewPipeline(m.ring, func(batch []store.Packet) (uint64, error) {
				if batch[0].SrcPort == lost.SrcPort {
					close(entered)
					<-release
					return 1, errors.New("archive unavailable")
				}
				return archive.WriteBatch(batch)
			})
			m.pipeline = pipeline
			var load tea.Cmd
			scenario := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{Inject: func() {
					go func() { defer close(done); pipeline.Run(input) }()
					input <- lost
					input <- kept
					<-entered
					input <- later
					close(input)
				}, Remediate: func() { close(release); <-done }}},
				During: []func(*testing.T){func(t *testing.T) {
					m.timeline = timelineState{active: true, at: lost.Time}
					load = m.rewindMoved()
					if m.displayed.count() != 2 || load == nil {
						t.Fatal("missing buffered preview")
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					m, _ = update(t, m, load())
					for range 2 {
						m = press(t, m, "e")
						files, err := os.ReadDir(m.exportDir)
						if err != nil || len(files) != 0 || m.displayed.count() != 1 || !strings.Contains(m.View(), "incomplete history") {
							t.Fatalf("partial export: %d files, %d displayed, reason %q, %v", len(files), m.displayed.count(), m.exportBlockReason(), err)
						}
						m.timeline.at = later.Time
						m = loadRewindWindow(t, m)
						if m.exportBlockReason() != "" || m.displayed.count() != 1 || strings.Contains(m.View(), "archive loss in rewind window") {
							t.Fatal("unaffected window blocked or still displaying a loss")
						}
						m.timeline.at = lost.Time
						m = loadRewindWindow(t, m)
					}
				}},
			}
			scenario.Build()(t)
		})
	}
}

// TestRewindArchiveLossSwitch covers a failed ring drain before the next interface has a pipeline.
func TestRewindArchiveLossSwitch(t *testing.T) {
	t.Parallel()
	m, _ := liveOn(t, 2)
	dir := t.TempDir()
	a, err := store.NewArchive(store.ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	m.EnableArchive(a, store.NewArchiveReader(dir))
	frame := samplePacket(1)
	m, _ = update(t, m, packetMsg(frame))
	scenario := chaos.Builder{
		Name: "directory unavailable during interface switch",
		Faults: []chaos.Fault{{Inject: func() {
			if err := os.Rename(dir, dir+"-unavailable"); err != nil {
				t.Fatal(err)
			}
		}, Remediate: func() {
			if err := os.Rename(dir+"-unavailable", dir); err != nil {
				t.Fatal(err)
			}
		}}},
		During: []func(*testing.T){func(t *testing.T) {
			m = press(t, m, "tab")
			if !errors.Is(m.ShutdownError(), os.ErrNotExist) {
				t.Fatalf("switch: %v", m.ShutdownError())
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			m.timeline = timelineState{active: true, at: frame.Time}
			m = loadRewindWindow(t, m)
			if !strings.Contains(m.exportBlockReason(), "incomplete history") {
				t.Fatal("switch forgot missing frame")
			}
			m, _ = update(t, m, keyMsg("L"))
			later := samplePacket(2)
			later.Time = frame.Time.Add(2 * rewindStep)
			m, _ = update(t, m, packetMsg(later))
			m.timeline = timelineState{active: true, at: later.Time}
			m = loadRewindWindow(t, m)
			if m.exportBlockReason() != "" {
				t.Fatal("new interface blocked outside loss window")
			}
			m.timeline.at = frame.Time
			m = loadRewindWindow(t, m)
			if !strings.Contains(m.exportBlockReason(), "incomplete history") {
				t.Fatal("new pipeline forgot switch failure")
			}
		}},
	}
	scenario.Build()(t)
}

// TestPreviewReuse checks canceled previews release payloads and never alias a complete archive read.
func TestPreviewReuse(t *testing.T) {
	t.Parallel()
	m, _ := archivedModelWithFormat(t, true)
	m.ring = store.NewRing(1, 0)
	archive := m.archive
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m.pipeline = capture.NewPipeline(m.ring, func(batch []store.Packet) (uint64, error) {
		close(entered)
		<-release
		return archive.WriteBatch(batch)
	})
	input := make(chan store.Packet, 2)
	at := time.Unix(1, 0)
	for i := range 2 {
		frame := samplePacket(i + 1)
		frame.Time = at
		input <- frame
	}
	close(input)
	pipeline := m.pipeline
	go func() { defer close(done); pipeline.Run(input) }()
	<-entered
	var resume sync.Once
	drain := func() { resume.Do(func() { close(release); <-done }) }
	defer drain()
	m.timeline = timelineState{active: true, at: at}
	stale := m.rewindMoved()
	first := m.rewindPreview
	if len(first) != 2 {
		t.Fatal(len(first))
	}
	m.timeline.jumpToLive()
	m.rewindMoved()
	m, _ = update(t, m, tickMsg{})
	if cap(m.sparePreview) != 2 {
		t.Fatal("blocked writer lost spare storage")
	}
	for _, p := range first {
		if p.Raw != nil || !p.Time.IsZero() || p.Summary != "" {
			t.Fatal("canceled preview retained packet references")
		}
	}
	m.timeline = timelineState{active: true, at: at}
	current := m.rewindMoved()
	if len(m.rewindPreview) != 2 || &first[0] != &m.rewindPreview[0] {
		t.Fatal("same-sized preview allocated fresh storage")
	}
	drain()
	m, _ = update(t, m, stale())
	if m.pendingRewind == nil || len(m.rewindPreview) != 2 {
		t.Fatal("stale result displaced preview")
	}
	m, _ = update(t, m, current())
	if m.displayed.count() != 2 || &first[0] == m.displayed.at(0) {
		t.Fatal("archive result aliases preview")
	}
	m.timeline = timelineState{active: true, at: at.Add(time.Second)}
	m.rewindMoved()
	m.timeline.jumpToLive()
	m.rewindMoved()
	if cap(m.sparePreview) == 0 {
		t.Fatal("missing canceled preview")
	}
	m, _ = update(t, m, tickMsg{})
	if m.sparePreview != nil {
		t.Fatal("drained pipeline retained spare preview")
	}
}

// TestBufferedArchiveAdmission checks the selected byte budget on two successive live pipelines.
func TestBufferedArchiveAdmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		buffered bool
		dropped  uint64
	}{
		{"default", false, 1}, {"buffered", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			if tc.buffered {
				m.EnableArchiveBuffering()
			}
			const defaultBudget = 64 << 20
			frame := samplePacket(1)
			frame.Raw = make([]byte, 1, defaultBudget+1)
			for session := range 2 {
				m.ring = store.NewRing(1, 0)
				m.startPipeline()
				m.state = viewHelp
				if strings.Contains(m.View(), "Buffered archive queue (125,000 waiting frames, 128 MiB payload limit)") != tc.buffered {
					t.Fatalf("queue help session %d: %s", session, m.View())
				}
				input := make(chan store.Packet, 2)
				input <- frame
				input <- samplePacket(2)
				close(input)
				m.pipeline.Run(input)
				stats := m.pipeline.Progress()
				if stats.Dropped != tc.dropped || stats.Failed != 0 || stats.Pending != 0 || m.archive.Acknowledged() != uint64(session+1)*(1-tc.dropped) {
					t.Fatalf("queue admission session %d: %+v", session, stats)
				}
			}
		})
	}
}

// TestRecentArchive reads adjacent windows of a short archive and rejects stale responses.
func TestRecentArchive(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, _ := archivedModelWithFormat(t, tc.binary)
				now := time.Now()
				const span = 250 * time.Millisecond
				for i, age := range []time.Duration{2 * span, span, span - time.Nanosecond, 0, -time.Nanosecond} {
					p := samplePacket(i)
					p.Time = now.Add(-age)
					if err := m.archive.Write(p); err != nil {
						t.Fatal(err)
					}
				}
				m, old := update(t, m, keyMsg("left"))
				m, cmd := update(t, m, keyMsg("r"))
				if cmd == nil || old == nil {
					t.Fatal("recent archive request missing")
				}
				if !strings.Contains(m.View(), "tcpview - recent preview: eth0") {
					t.Fatalf("missing preview header: %s", m.View())
				}
				m, _ = update(t, m, cmd())
				if !strings.Contains(m.View(), "tcpview - recent snapshot: eth0  (2 packets shown)") {
					t.Fatalf("missing snapshot header: %s", m.View())
				}
				m, _ = update(t, m, old())
				if m.displayed.count() != 2 || m.displayed.at(0).SrcPort != 1002 || m.displayed.at(1).SrcPort != 1003 || !strings.Contains(m.View(), "RECENT") {
					t.Fatalf("recent selection: %v", m.displayed)
				}
				m, cmd = update(t, m, keyMsg("left"))
				m, _ = update(t, m, cmd())
				if m.displayed.count() != 1 || m.displayed.at(0).SrcPort != 1001 {
					t.Fatalf("previous selection: %v", m.displayed)
				}
				m, _ = update(t, m, keyMsg("L"))
				m, _ = update(t, m, keyMsg("left"))
				from, to := m.timeline.window()
				if !from.Equal(now.Add(-15*time.Second)) || !to.Equal(now.Add(-5*time.Second)) {
					t.Fatal("normal rewind was not restored")
				}
			})
		})
	}
}

// TestRepeatedShutdown preserves the completed drain when Bubble Tea returns after a keyboard exit.
func TestRepeatedShutdown(t *testing.T) {
	t.Parallel()
	m := NewModelWithSource("fixture", nil)
	m, _ = update(t, m, keyMsg("q"))
	final := m.ring
	m.Shutdown()
	if err := m.ShutdownError(); err != nil || m.ring != final {
		t.Fatalf("repeated drain after keyboard quit: %v", err)
	}
}

// BenchmarkRewindNavigation measures repeated cursor moves and view generation on a fixed snapshot.
func BenchmarkRewindNavigation(b *testing.B) {
	m := NewModelWithSource("eth0", nil)
	frame := samplePacket(0)
	m.timeline = timelineState{active: true, at: frame.Time}
	m.snapshot = true
	m.rewindArchiveAt = frame.Time
	frames := make([]store.Packet, capture.ArchiveQueueCapacity)
	for i := range frames {
		frames[i] = samplePacket(i)
	}
	m.setRows(frames)
	down, home := keyMsg("down"), tea.KeyMsg{Type: tea.KeyHome}
	for b.Loop() {
		key := down
		if m.snapshotStart+m.table.Cursor() == len(frames)-1 {
			key = home
		}
		next, _ := m.Update(key)
		m = next.(Model)
		_ = m.View()
	}
}
