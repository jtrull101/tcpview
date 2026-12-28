package ui

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestRewindLocalWindows avoids scheduling disk work for live, in-memory and cached views.
func TestRewindLocalWindows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		archive, live bool
	}{
		{"memory only", false, false},
		{"cached selection", true, false},
		{"return to live", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var m Model
			if tc.archive {
				m, _ = newArchivedModel(t)
			} else {
				m = NewModelWithSource("eth0", newFakeSource())
			}
			defer func() { m.Shutdown() }()
			p := samplePacket(42)
			p.Time = time.Unix(1, 0)
			m.timeline = timelineState{active: true, at: p.Time}
			if tc.archive {
				if err := m.archive.Write(p); err != nil {
					t.Fatal(err)
				}
				m = loadRewindWindow(t, m)
			} else {
				m.ring.Add(p)
			}
			if tc.live {
				m.timeline.jumpToLive()
				m.ring.Add(p)
			}
			if m.rewindMoved() != nil || m.pendingRewind != nil || m.cancelRewind != nil {
				t.Fatal("unnecessary archive read")
			}
			if m.displayed.count() != 1 || m.displayed.at(0).SrcPort != p.SrcPort {
				t.Fatalf("lost visible selection, got %d packets", m.displayed.count())
			}
		})
	}
}

// TestRewindAbandon dispatches a queued command after leaving its selection.
func TestRewindAbandon(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"left", "L", "tab", "q", "ctrl+c", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			m, _ := liveOn(t, 2)
			dir := t.TempDir()
			a, err := store.NewArchive(store.ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			m.EnableArchive(a, store.NewArchiveReader(dir))
			defer func() { m.Shutdown() }()
			packet := samplePacket(1)
			packet.Time = time.Unix(1, 0)
			if err := a.Write(packet); err != nil {
				t.Fatal(err)
			}
			m.timeline = timelineState{active: true, at: packet.Time}
			read := m.rewindMoved()
			if read == nil {
				t.Fatal("missing original read")
			}
			switch action {
			case "shutdown":
				m.Shutdown()
			case "tab":
				m = press(t, m, action)
			default:
				m, _ = update(t, m, keyMsg(action))
			}
			if result := read(); result != nil {
				t.Fatalf("abandoned archive command returned %T after %s", result, action)
			}
		})
	}
}

// TestRewindCanceledTail rejects a live prefix returned alongside canceled archive data.
func TestRewindCanceledTail(t *testing.T) {
	t.Parallel()
	for _, pipeline := range []bool{false, true} {
		name := "archive"
		if pipeline {
			name = "pipeline"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			if pipeline {
				m.startPipeline()
			}
			defer m.Shutdown()
			p := samplePacket(1)
			m.ring.Add(p)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			got := loadArchiveWindow(ctx, m.archiveReader, m.pipeline, &p.Time, p.Time, p.Time)
			if got.request != &p.Time || !errors.Is(got.err, context.Canceled) || got.pkts != nil {
				t.Fatalf("canceled read delivered %d packets: %v", len(got.pkts), got.err)
			}
		})
	}
}

// TestRewindBeforeDispatch requires abandoned commands to avoid even starting a read.
func TestRewindBeforeDispatch(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	defer m.Shutdown()
	const visits = 100
	for range visits {
		deferred := m.scheduleRewind(func(context.Context) archiveWindowMsg {
			t.Fatal("disk work started after cancellation")
			return archiveWindowMsg{}
		})
		m.clearRewindRequest()
		if msg := deferred(); msg != nil {
			t.Fatalf("obsolete command returned %T", msg)
		}
	}
}

// TestRewindReadStall supersedes both an in-flight and a queued read, then loads only the newest request.
func TestRewindReadStall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
	}{{"late success", nil}, {"late failure", errors.New("old disk error")}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, _ := newArchivedModel(t)
				defer func() { m.Shutdown() }()
				p := samplePacket(42)
				if err := m.archive.Write(p); err != nil {
					t.Fatal(err)
				}
				release := make(chan struct{})
				started := make(chan context.Context, 1)
				var first, latest <-chan tea.Msg
				dispatch := func(cmd tea.Cmd) <-chan tea.Msg {
					reply := make(chan tea.Msg, 1)
					go func() { reply <- cmd() }()
					synctest.Wait()
					return reply
				}
				scenario := chaos.Builder{
					Name: tc.name,
					Faults: []chaos.Fault{{
						Inject: func() {
							first = dispatch(m.scheduleRewind(func(ctx context.Context) archiveWindowMsg {
								started <- ctx
								<-release
								return archiveWindowMsg{pkts: []store.Packet{p}, err: tc.err}
							}))
						},
						Remediate: func() { close(release); synctest.Wait() },
					}},
					During: []func(*testing.T){func(t *testing.T) {
						if len(started) != 1 {
							t.Fatal("first read did not start")
						}
						active := <-started
						m.clearRewindRequest()
						if !errors.Is(active.Err(), context.Canceled) {
							t.Fatal("in-flight read not canceled")
						}
						queued := dispatch(m.scheduleRewind(func(context.Context) archiveWindowMsg {
							return archiveWindowMsg{err: errors.New("abandoned queued read ran")}
						}))
						if len(queued) != 0 {
							t.Fatal("overlapping archive decodes")
						}
						m.timeline = timelineState{active: true, at: p.Time}
						latest = dispatch(m.rewindMoved())
						if len(queued) != 1 || <-queued != nil {
							t.Fatal("obsolete request still waiting for disk")
						}
						if len(latest) != 0 || m.exportBlockReason() == "" {
							t.Fatal("newest read bypassed the stalled reader")
						}
					}},
					After: []func(*testing.T){func(t *testing.T) {
						if len(first) != 1 || <-first != nil {
							t.Fatal("stalled read delivered a stale result")
						}
						if len(latest) != 1 {
							t.Fatal("newest window did not resume")
						}
						m, _ = update(t, m, <-latest)
						if m.cancelRewind != nil || m.pendingRewind != nil || m.err != nil || m.displayed.count() != 1 || m.displayed.at(0).SrcPort != p.SrcPort || m.exportBlockReason() != "" {
							t.Fatalf("lost newest view after cancellation: %d displayed, %v", m.displayed.count(), m.err)
						}
					}},
				}
				scenario.Build()(t)
			})
		})
	}
}

// TestRewindDelayedVisits checks that leaving history cancels every queued read without canceling an export.
func TestRewindDelayedVisits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		binary, pipeline bool
	}{
		{"JSONL", false, false},
		{"JSONL live", false, true},
		{"binary", true, false},
		{"binary live", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, tc.binary)
			if tc.pipeline {
				m.startPipeline()
			}
			defer func() { m.Shutdown() }()
			m.SetExportDir(t.TempDir())
			packet := samplePacket(1)
			packet.Time = time.Unix(100, 0)
			packet.Raw = []byte("selected frame")
			packet.Length = len(packet.Raw)
			if err := m.archive.Write(packet); err != nil {
				t.Fatal(err)
			}
			at := timelineState{active: true, at: packet.Time}
			m.timeline = at
			m = loadRewindWindow(t, m)
			m, write := update(t, m, keyMsg("e"))
			if write == nil || m.pendingExport == nil {
				t.Fatal("missing pending export")
			}
			path := m.pendingExport.path
			const visits = 100
			var abandoned [visits]tea.Cmd
			for i := range abandoned {
				m, _ = update(t, m, keyMsg("L"))
				m.timeline = at
				abandoned[i] = m.rewindMoved()
				if abandoned[i] == nil {
					t.Fatalf("missing visit %d", i)
				}
			}
			m, _ = update(t, m, keyMsg("L"))
			newer := packet
			newer.Raw = []byte("newer frame")
			newer.Length = len(newer.Raw)
			if err := m.archive.Write(newer); err != nil {
				t.Fatal(err)
			}
			results := make(chan tea.Msg, visits)
			for _, read := range abandoned {
				go func() { results <- read() }()
			}
			m.timeline = at
			m = loadRewindWindow(t, m)
			unwanted := 0
			for range abandoned {
				if result := <-results; result != nil {
					unwanted++
				}
			}
			if unwanted != 0 || m.displayed.count() != 2 || m.err != nil {
				t.Errorf("%d abandoned replies, %d current frames: %v", unwanted, m.displayed.count(), m.err)
			}
			m, _ = update(t, m, write())
			x, err := capture.OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			original, readErr := x.Packet(0)
			if err := errors.Join(m.err, readErr, x.Close()); err != nil || x.Len() != 1 || !bytes.Equal(original.Raw, packet.Raw) {
				t.Fatalf("original export changed: %d frames, first %q, error %v", x.Len(), original.Raw, err)
			}
		})
	}
}
