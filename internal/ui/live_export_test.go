package ui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestLivePageOwnership keeps a full live ring reusable only until export or rewind borrows it.
func TestLivePageOwnership(t *testing.T) {
	t.Parallel()
	const capacity = 2
	for _, tc := range []struct {
		name   string
		filter bool
	}{
		{"all packets", false}, {"filter after export", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("eth0", nil)
			m.ring = store.NewRing(capacity, 0)
			dir := t.TempDir()
			m.SetExportDir(dir)
			show := func(first byte) *store.Packet {
				for i := range capacity {
					p := samplePacket(i)
					p.Time = time.Unix(1700000000, int64(i)).UTC()
					p.Raw = []byte{first, byte(i)}
					m.ring.Add(p)
				}
				m.refreshRows()
				if m.displayed.count() != capacity || m.displayed.at(0).Raw[0] != first {
					t.Fatalf("wrong replacement page %d", first)
				}
				return m.displayed.at(0)
			}
			initial := show(1)
			atExport := show(2)
			if initial != atExport {
				t.Error("allocated another full live page")
			}
			write := m.exportCurrentView()
			if write == nil {
				t.Fatal("no export command")
			}
			if tc.filter {
				active, err := filter.ParseExpression("dport=443")
				if err != nil {
					t.Fatal(err)
				}
				m.filterBar.apply(active)
			}
			replacement := show(3)
			show(4)
			if replacement == atExport || atExport.Raw[0] != 2 {
				t.Fatal("reused an exported page")
			}
			result := write().(exportResultMsg)
			if result.err != nil {
				t.Fatal(result.err)
			}
			file, err := capture.OpenOffline(result.job.path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			if file.Len() != capacity {
				t.Fatal(file.Len())
			}
			for i := range capacity {
				packet, err := file.Packet(i)
				if err != nil || !bytes.Equal(packet.Raw, []byte{2, byte(i)}) {
					t.Fatalf("published row %d = %x: %v", i, packet.Raw, err)
				}
			}
			m, _ = update(t, m, result)
			m.timeline = timelineState{active: true, at: m.displayed.at(1).Time}
			m.refreshRows()
			if m.displayed.count() != capacity {
				t.Fatal("lost rewind rows")
			}
			rewind := m.displayed.at(0)
			m.timeline.jumpToLive()
			if show(5) == rewind || rewind.Raw[0] != 4 {
				t.Fatal("reused a historical page")
			}
		})
	}
}

// TestRejectedExportFeedback keeps the refusal visible even if the first job finishes before redraw.
func TestRejectedExportFeedback(t *testing.T) {
	t.Parallel()
	const notice = "new export skipped, another was already running"
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"first export succeeds", nil, "exported 1 packet(s) to first.pcapng"},
		{"first export fails", io.ErrClosedPipe, io.ErrClosedPipe.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			original := NewModelWithSource("eth0", nil)
			original.ring.Add(samplePacket(1))
			original.refreshRows()
			job := &exportRequest{path: "first.pcapng", count: 1}
			original.pendingExport = job
			m, duplicate := update(t, original, keyMsg("e"))
			if duplicate != nil || m.pendingExport != job || strings.Contains(original.View(), notice) {
				t.Fatal("second key changed the pending job or the previous view")
			}
			if view := m.View(); !strings.Contains(view, notice+"\nexporting 1 packet(s) to first.pcapng") {
				t.Fatalf("no refusal alongside the active file: %s", view)
			}
			result := exportResultMsg{job: job, result: export.Result{Packets: 1}, err: tc.err}
			m, _ = update(t, m, result)
			if view := m.View(); !strings.Contains(view, notice) || !strings.Contains(view, tc.want) {
				t.Fatalf("completion lost the refusal or the write result: %s", view)
			}
			if tc.err != nil && m.statusText() != notice {
				t.Fatalf("failed write left an empty confirmation after %q", m.statusText())
			}
			m, _ = update(t, m, keyMsg("j"))
			if view := m.View(); strings.Contains(view, notice) || !strings.Contains(view, tc.want) {
				t.Fatalf("next key must clear only the refusal: %s", view)
			}
		})
	}
}

// TestLiveExportSelection replaces the entire filtered ring and switches interfaces before writing.
func TestLiveExportSelection(t *testing.T) {
	t.Parallel()
	m, sources := liveOn(t, 2)
	dir := t.TempDir()
	m.SetExportDir(dir)
	query, err := filter.ParseExpression("dport=443")
	if err != nil {
		t.Fatal(err)
	}
	m.filterBar.apply(query)
	visible, hidden := samplePacket(1), samplePacket(2)
	visible.Raw = []byte("original frame")
	hidden.Raw, hidden.DstPort = []byte("hidden frame"), 80
	m.ring.Add(visible)
	m.ring.Add(hidden)
	m.refreshRows()
	m, write := update(t, m, keyMsg("e"))
	files, err := os.ReadDir(dir)
	if write == nil || err != nil || len(files) != 0 || !strings.Contains(m.View(), "exporting 1 packet(s)") {
		t.Fatalf("live export did not defer the selected frame: %v %v", files, err)
	}
	late := samplePacket(3)
	late.Raw = []byte("later frame")
	for range ringCapacity {
		m.ring.Add(late)
	}
	m.refreshRows()
	first := sources.last()
	m = press(t, m, "tab")
	if !first.closed || m.label != "eth1" {
		t.Fatal("export delayed interface switch")
	}
	m.SetExportDir(t.TempDir())
	for range ringCapacity {
		var duplicate tea.Cmd
		m, duplicate = update(t, m, keyMsg("e"))
		if duplicate != nil {
			t.Fatal("second export scheduled while writing")
		}
	}
	m, _ = update(t, m, write())
	if m.err != nil || !strings.Contains(m.View(), "exported 1 packet(s) to "+dir) {
		t.Fatalf("lost original export: %s", m.View())
	}
	files, err = os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("wrong published files: %v %v", files, err)
	}
	file, err := capture.OpenOffline(filepath.Join(dir, files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	got, readErr := file.Packet(0)
	if err := errors.Join(readErr, file.Close()); err != nil || file.Len() != 1 || !bytes.Equal(got.Raw, visible.Raw) {
		t.Fatalf("wrong export after interface switch: %q %v", got.Raw, err)
	}
	m.Shutdown()
	if !sources.last().closed || m.ShutdownError() != nil {
		t.Fatalf("second source did not close cleanly: %v", m.ShutdownError())
	}
}

// TestLiveExportQuit requires capture and archive shutdown even when publication has yet to start.
func TestLiveExportQuit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key    string
		broken bool
	}{{"q", false}, {"ctrl+c", true}} {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			source := m.source.(*fakeSource)
			packet := samplePacket(1)
			packet.Raw = []byte("last frame")
			m.ring.Add(packet)
			m.refreshRows()
			dir := t.TempDir()
			if tc.broken {
				dir = filepath.Join(dir, "missing")
			}
			m.SetExportDir(dir)
			m, write := update(t, m, keyMsg("e"))
			m, early := update(t, m, keyMsg(tc.key))
			if write == nil || early != nil || !source.closed || m.source != nil || m.archive.Acknowledged() != 1 || m.View() != exportExitMarker {
				t.Fatal("capture was not retired ahead of the pending export")
			}
			m, late := update(t, m, packetMsg(packet))
			if late != nil || m.received != 0 {
				t.Fatal("accepted live data while exiting")
			}
			m, quit := update(t, m, write())
			if quit == nil || (m.ShutdownError() != nil) != tc.broken || m.archive.Acknowledged() != 1 {
				t.Fatalf("wrong archive or export outcome: %v", m.ShutdownError())
			}
			if _, ok := quit().(tea.QuitMsg); !ok {
				t.Fatal("pending export did not finish quit")
			}
			if tc.broken {
				if !strings.Contains(m.ShutdownError().Error(), "export: open destination") {
					t.Fatal(m.ShutdownError())
				}
			} else if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Fatalf("missing export after drain: %v %v", files, err)
			}
		})
	}
}

// TestLiveExportDirectExit checks that a terminal exit drains capture before joining a queued write.
func TestLiveExportDirectExit(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	source := m.source.(*fakeSource)
	dir := t.TempDir()
	m.SetExportDir(dir)
	packet := samplePacket(1)
	packet.Raw = []byte("last frame")
	m.ring.Add(packet)
	m.refreshRows()
	m, command := update(t, m, keyMsg("e"))
	if command == nil || m.pendingExport == nil {
		t.Fatal("missing queued export")
	}
	original := m.pendingExport
	job := newExportRequest(original.path, original.count, func() (export.Result, error) {
		if !source.closed || m.archive.Acknowledged() != 1 {
			t.Fatal("terminal exit waited on export before draining capture")
		}
		return original.write()
	})
	m.pendingExport = job
	m.Shutdown()
	if m.ShutdownError() != nil || m.pendingExport != nil || !m.closed {
		t.Fatalf("direct exit did not finish the export: %v", m.ShutdownError())
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("direct exit lost the export: %v %v", files, err)
	}
	late := command().(exportResultMsg)
	if late.err != nil || late.result.Packets != 1 {
		t.Fatalf("late command did not reuse the published result: %v %v", late.result, late.err)
	}
}

// TestLiveExportStall holds publication through ring eviction and shutdown, then checks both outcomes.
func TestLiveExportStall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		fail bool
	}{{"resume", false}, {"prior source error and late destination failure", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			source := m.source.(*fakeSource)
			dir := t.TempDir()
			if tc.fail {
				m.shutdownErr = io.ErrClosedPipe
				dir = filepath.Join(dir, "unavailable")
			}
			m.SetExportDir(dir)
			packet := samplePacket(1)
			packet.Raw = []byte("original")
			source.packets <- packet
			m, runPipeline := update(t, m, m.firstFrame())
			m.refreshRows()
			m, start := update(t, m, keyMsg("e"))
			if start == nil || runPipeline == nil || m.pendingExport == nil {
				t.Fatal("missing live export")
			}
			// Keep the real selection and publication, only gate entry to the writer.
			const deadline = 5 * time.Second
			ctx, cancel := context.WithTimeout(t.Context(), deadline)
			defer cancel()
			entered, release := make(chan struct{}), make(chan struct{})
			original := m.pendingExport
			stalled := newExportRequest(original.path, original.count, func() (export.Result, error) {
				close(entered)
				select {
				case <-release:
					return original.write()
				case <-ctx.Done():
					return export.Result{}, ctx.Err()
				}
			})
			m.pendingExport = stalled
			written, drained := make(chan tea.Msg, 1), make(chan tea.Msg, 1)
			var completion tea.Msg
			const arrivals = 4 * ringCapacity
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject: func() {
						go func() { written <- stalled.run() }()
						<-entered
						go func() { drained <- runPipeline() }()
					},
					Remediate: func() {
						close(release)
						if !source.closed {
							if err := source.Close(); err != nil {
								t.Error(err)
							}
						}
						<-drained
						completion = <-written
					},
				}},
				During: []func(*testing.T){func(t *testing.T) {
					for i := range arrivals {
						source.packets <- samplePacket(i)
					}
					var early tea.Cmd
					m, early = update(t, m, keyMsg("e"))
					if early != nil || m.pendingExport != stalled || !strings.Contains(m.View(), exportBusyNotice) {
						t.Fatal("stalled publication did not report the rejected key")
					}
					m, early = update(t, m, keyMsg("q"))
					if early != nil || !source.closed || m.archive.Acknowledged() != arrivals+1 || m.View() != exportExitMarker {
						t.Fatal("stalled export delayed capture drain")
					}
					if ctx.Err() != nil {
						t.Fatal(ctx.Err())
					}
					if m.pendingExport != stalled {
						t.Fatal("lost pending export during shutdown")
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					var quit tea.Cmd
					m, quit = update(t, m, completion)
					if quit == nil || m.pendingExport != nil {
						t.Fatal("export did not release shutdown")
					}
					if tc.fail {
						err := m.ShutdownError()
						if !errors.Is(err, io.ErrClosedPipe) || !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("missing shutdown error: %v", err)
						}
					} else if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || m.ShutdownError() != nil {
						t.Fatalf("resumed publication: %v %v %v", files, err, m.ShutdownError())
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// TestExportWhileSwitching requires both replies through the picker, a switch and recovery.
func TestExportWhileSwitching(t *testing.T) {
	t.Parallel()
	const (
		beforePicker = "before picker"
		inPicker     = "in picker"
		opening      = "while opening"
		afterOpen    = "after open"
		denied       = "open eth1: permission denied"
		progress     = "opening eth1..."
	)
	for _, tc := range []struct {
		name                 string
		failExport, failOpen bool
	}{
		{"both succeed", false, false},
		{"missing destination", true, false},
		{"open denied", false, true},
		{"both fail", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, order := range []string{beforePicker, inPicker, opening, afterOpen} {
				t.Run(order, func(t *testing.T) {
					t.Parallel()
					opener := &recordingOpener{failFor: map[string]bool{"eth1": tc.failOpen}}
					m := press(t, NewModel(ifaceList(2), opener.open), "enter")
					t.Cleanup(func() { m.Shutdown() })
					dir := t.TempDir()
					if tc.failExport {
						dir = filepath.Join(dir, "missing")
					}
					m.SetExportDir(dir)
					packet := samplePacket(1)
					packet.Raw = []byte("visible")
					m.ring.Add(packet)
					m.refreshRows()
					m, write := update(t, m, keyMsg("e"))
					if write == nil {
						t.Fatal("missing export command")
					}
					result := write().(exportResultMsg)
					if (result.err != nil) != tc.failExport {
						t.Fatalf("unexpected export result: %v", result.err)
					}
					want := "exported 1 packet(s) to " + result.job.path
					if tc.failExport {
						want = result.err.Error()
					}
					// Deliver the real reply at exactly one boundary, then check each redraw.
					check := func(point string) {
						t.Helper()
						if point == order {
							m, _ = update(t, m, result)
						}
						view := m.View()
						if m.pendingExport != nil {
							if !strings.Contains(view, "exporting 1 packet(s) to "+result.job.path) {
								t.Errorf("missing pending export at %s: %s", point, view)
							}
						} else if strings.Count(view, want) != 1 {
							t.Errorf("missing or repeated export result at %s: %s", point, view)
						}
						if strings.Contains(view, progress) != (point == opening) {
							t.Errorf("wrong opening status at %s: %s", point, view)
						}
					}
					check(beforePicker)
					m = press(t, press(t, m, "i"), "down")
					check(inPicker)
					m, open := update(t, m, keyMsg("enter"))
					if open == nil {
						t.Fatal("missing open command")
					}
					check(opening)
					m, _ = update(t, m, open())
					check(afterOpen)
					if m.pendingExport != nil || m.label != "eth1" || (m.source == nil) != tc.failOpen || strings.Contains(m.View(), denied) != tc.failOpen {
						t.Fatalf("wrong interface outcome: %s", m.View())
					}
					if tc.failOpen {
						m = press(t, press(t, m, "up"), "enter")
						if m.source == nil || m.label != "eth0" || strings.Contains(m.View(), denied) {
							t.Fatalf("failed to recover: %s", m.View())
						}
						check("recovered")
					}
					m, _ = update(t, m, sourceErrMsg{err: io.ErrUnexpectedEOF})
					check("new source error")
					if !errors.Is(m.err, io.ErrUnexpectedEOF) || !strings.Contains(m.View(), io.ErrUnexpectedEOF.Error()) {
						t.Fatalf("missing source error: %s", m.View())
					}
					m.SetExportDir(t.TempDir())
					m = press(t, m, "e")
					if view := m.View(); strings.Contains(view, want) || !strings.Contains(view, "exported 0 packet(s) to "+m.exportDir) {
						t.Errorf("wrong export retry result: %s", view)
					}
				})
			}
		})
	}
}
