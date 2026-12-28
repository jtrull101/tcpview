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

// TestRewindRetire checks that a pending read cannot pin an obsolete window or publish its preview.
func TestRewindRetire(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		binary, pipeline bool
	}{
		{"jsonl", false, false},
		{"binary", true, false},
		{"buffered jsonl", false, true},
		{"buffered binary", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, tc.binary)
			if tc.pipeline {
				m.startPipeline()
			}
			defer func() { m.Shutdown() }()
			at := time.Unix(1700000000, 0)
			for i := range 3 {
				p := samplePacket(i)
				p.Time = at.Add(-time.Duration(i) * rewindStep)
				p.Raw = []byte{byte(i)}
				if err := m.archive.Write(p); err != nil {
					t.Fatal(err)
				}
			}
			m.timeline = timelineState{active: true, at: at}
			m = loadRewindWindow(t, m)
			steps := []struct {
				key  tea.KeyType
				want byte
			}{{tea.KeyLeft, 1}, {tea.KeyLeft, 2}, {tea.KeyRight, 1}, {tea.KeyRight, 0}}
			for _, step := range steps {
				if len(m.rewindArchive) != 1 || m.displayed.count() != 1 || m.exportBlockReason() != "" || m.rewindMoved() != nil {
					t.Fatal("redrawing the loaded selection lost its cache")
				}
				var read tea.Cmd
				m, read = update(t, m, tea.KeyMsg{Type: step.key})
				if m.rewindArchive != nil || !m.rewindArchiveAt.IsZero() {
					t.Fatalf("retained obsolete window with %d packets", len(m.rewindArchive))
				}
				if read == nil || m.displayed.count() != 0 || m.exportBlockReason() == "" || m.exportCurrentView() != nil {
					t.Fatal("missing read or exportable preview")
				}
				m, _ = update(t, m, read())
				if m.err != nil || m.displayed.count() != 1 || !bytes.Equal(m.displayed.at(0).Raw, []byte{step.want}) {
					t.Fatalf("wrong window for %d: %v", step.want, m.err)
				}
			}
		})
	}
}

// TestRewindReclamation checks the threshold and each way to leave a heavy selection without allocating packet bodies.
func TestRewindReclamation(t *testing.T) {
	t.Parallel()
	const threshold = 1 << 19
	frames := make([]store.Packet, threshold+1)
	for _, tc := range []struct {
		name, key string
		count     int
		want      bool
	}{
		{"below", "left", threshold - 1, false},
		{"at threshold", "left", threshold, true},
		{"recent", "r", threshold + 1, true},
		{"live", "L", threshold, true},
		{"small recent", "r", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			defer func() { m.Shutdown() }()
			at := time.Unix(1700000000, 0)
			m.timeline = timelineState{active: true, at: at}
			m.rewindArchive, m.rewindArchiveAt = frames[:tc.count:tc.count], at
			m, _ = update(t, m, keyMsg(tc.key))
			if m.rewindArchive != nil || (m.beforeRewind != nil) != tc.want {
				t.Fatalf("retiring %d packets on %q scheduled reclamation %t", tc.count, tc.key, m.beforeRewind != nil)
			}
		})
	}
}

// TestRewindReclamationDispatch keeps cleanup off the key path and carries it across canceled commands.
func TestRewindReclamationDispatch(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	defer func() { m.Shutdown() }()
	m.timeline = timelineState{active: true, at: time.Unix(1700000000, 0)}
	calls := 0
	m.beforeRewind = func() { calls++ }
	first := m.rewindMoved()
	m, second := update(t, m, keyMsg("left"))
	if first == nil || second == nil || first() != nil || calls != 0 {
		t.Fatal("abandoned command or key handler ran cleanup")
	}
	msg := second()
	if calls != 1 || msg == nil {
		t.Fatal("active read missed cleanup")
	}
	m, _ = update(t, m, msg)
	if m.beforeRewind != nil || m.err != nil {
		t.Fatalf("completed read left cleanup armed: %v", m.err)
	}
	m, third := update(t, m, keyMsg("right"))
	if third == nil || third() == nil || calls != 1 {
		t.Fatal("small window repeated cleanup")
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
