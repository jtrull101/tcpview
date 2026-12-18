package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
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
	if m.ring.Len() != ringCapacity || len(m.displayed) != ringCapacity {
		t.Errorf("ring=%d displayed=%d, want %d", m.ring.Len(), len(m.displayed), ringCapacity)
	}
	m, _ = update(t, m, sourceErrMsg{err: errors.New("offline")})
	for _, want := range []string{"stopped", "received 1005 |", "source errors 1 | archive pending 0 dropped 0 failed 0"} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("missing %q in %s", want, m.View())
		}
	}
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
	if len(m.displayed) != 1 {
		t.Fatal("missing resident frame")
	}
	m, _ = update(t, m, keyMsg("left"))
	if len(m.displayed) != 0 {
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
