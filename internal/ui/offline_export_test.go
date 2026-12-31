package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// completeOfflineExport delivers the write result before checking the published capture.
func completeOfflineExport(t *testing.T, m *Model) {
	t.Helper()
	next, write := update(t, *m, keyMsg("e"))
	if write == nil {
		t.Fatal("missing export command")
	}
	*m, _ = update(t, next, write())
}

const (
	visibleInterface = "silly"
	hiddenInterface  = "ethernet interface"
	terminatedFilter = "proto=udp dport=67 iface=" + visibleInterface
)

// terminateFixtureName replaces the separator in a private copy of test001 and returns the suffix offset.
func terminateFixtureName(t *testing.T, data []byte) int {
	t.Helper()
	label := []byte(visibleInterface + " " + hiddenInterface)
	if bytes.Count(data, label) != 1 {
		t.Fatal("expected a single reference interface")
	}
	end := bytes.Index(data, label) + len(visibleInterface)
	data[end] = 0
	return end + 1
}

// TestOfflineTerminatedExport checks display, exact filtering and header integrity in both byte orders.
func TestOfflineTerminatedExport(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"be", "le"} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			_, source := flowFixture(t, "pcapgo/tests/"+order+"/test001.pcapng", 1)
			data, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			offset := terminateFixtureName(t, data)
			changed := bytes.Clone(data)
			changed[offset] = 'E'
			path := filepath.Join(t.TempDir(), "input.pcapng")
			stamp := time.Unix(1700000000, 0)
			write := func(input []byte) func() {
				return func() {
					if err := os.WriteFile(path, input, 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(path, stamp, stamp); err != nil {
						t.Fatal(err)
					}
				}
			}
			restore := write(data)
			restore()
			file, err := capture.OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			m := NewOfflineModel("test001", file)
			if label := m.displayed.at(0).Iface; label != visibleInterface {
				t.Errorf("display label %q", label)
			}
			flowPress(&m, "enter")
			if m.state != viewDetail || m.selected.Iface != visibleInterface || strings.Contains(m.View(), hiddenInterface) {
				t.Errorf("detail label %q", m.selected.Iface)
			}
			flowPress(&m, "x")
			checkTerminatedSelection(t, &m, 4)
			flowPress(&m, "/")
			m.filterBar.input.SetValue(terminatedFilter)
			flowPress(&m, "enter")
			if len(m.offline.matches) != 2 {
				t.Fatalf("visible interface matched %d packets", len(m.offline.matches))
			}
			dir := t.TempDir()
			m.SetExportDir(dir)
			scenario := chaos.Builder{
				Name:   "only the bytes after the terminator change",
				Faults: []chaos.Fault{{Inject: write(changed), Remediate: restore}},
				During: []func(*testing.T){func(t *testing.T) {
					completeOfflineExport(t, &m)
					if files, err := os.ReadDir(dir); err != nil || len(files) != 0 || !strings.Contains(m.View(), "capture changed") {
						t.Fatalf("changed header produced %v: %v, %s", files, err, m.View())
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					checkTerminatedSelection(t, &m, 2)
				}},
			}
			scenario.Build()(t)
		})
	}
}

// checkTerminatedSelection inspects raw output and compares every selected packet with an independent reader.
func checkTerminatedSelection(t *testing.T, m *Model, count int) {
	t.Helper()
	dir := t.TempDir()
	m.SetExportDir(dir)
	completeOfflineExport(t, m)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || m.err != nil || len(m.offline.matches) != count {
		t.Fatalf("export %v: %v, %s", files, err, m.View())
	}
	raw, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(hiddenInterface)) {
		t.Error("export contains bytes after the interface name terminator")
	}
	reader, err := pcapgo.NewNgReader(bytes.NewReader(raw), pcapgo.DefaultNgReaderOptions)
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range m.offline.matches {
		want, err := m.offline.file.Packet(index)
		if err != nil {
			t.Fatal(err)
		}
		data, ci, err := reader.ReadPacketData()
		if err != nil || !bytes.Equal(data, want.Raw) || !ci.Timestamp.Equal(want.Time) || ci.Length != want.Length {
			t.Fatalf("packet %d changed: %v", index, err)
		}
		iface, err := reader.Interface(ci.InterfaceIndex)
		if err != nil || iface.Name != visibleInterface || uint16(iface.LinkType) != want.LinkType {
			t.Errorf("packet %d has interface %q, link %d: %v", index, iface.Name, iface.LinkType, err)
		}
	}
	if _, _, err := reader.ReadPacketData(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected end of selection: %v", err)
	}
}

// TestOfflineExportStatus routes replies by request identity even when the output names match.
func TestOfflineExportStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		active, current bool
	}{
		{"current", true, true},
		{"stale", true, false},
		{"idle", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			job := &exportRequest{path: "saved.pcapng"}
			m := Model{state: viewDetail, err: os.ErrClosed}
			if tc.active {
				m.pendingExport = job
			}
			reply := exportResultMsg{job: &exportRequest{path: job.path}, result: export.Result{Packets: 3, LinkTypes: 2}}
			if tc.current {
				reply.job = job
			}
			next, cmd := update(t, m, reply)
			if cmd != nil || next.state != viewDetail || next.err != os.ErrClosed {
				t.Fatal("export response displaced newer detail state")
			}
			if tc.current {
				if next.pendingExport != nil || !next.statusIsExport || !strings.Contains(next.status, "exported 3 packet(s) to saved.pcapng (mixes 2 link types") {
					t.Fatalf("unreported mixed export: %s", next.status)
				}
			} else if next.pendingExport != m.pendingExport || next.status != "" || next.statusIsExport {
				t.Fatal("unrelated reply changed the export")
			}
		})
	}
}

// TestOfflineExportCommand requires the export key to return control before any filesystem work.
func TestOfflineExportCommand(t *testing.T) {
	t.Parallel()
	m, _ := flowFixture(t, "pcap/test_ethernet.pcap", 1)
	dir := t.TempDir()
	m.SetExportDir(dir)
	m, cmd := update(t, m, keyMsg("e"))
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 || cmd == nil || !strings.Contains(m.View(), "exporting 10 packet(s)") {
		t.Fatalf("export key blocked on the output or failed to schedule it: files %v, command %t, error %v, status %q", files, cmd != nil, err, m.status)
	}
	m, _ = update(t, m, cmd())
	if m.err != nil || !strings.Contains(m.View(), "exported 10 packet(s)") {
		t.Fatalf("export completion: %s", m.View())
	}
}

// TestOfflineExportSelection changes filters while a flow export is pending, then replays an old result.
func TestOfflineExportSelection(t *testing.T) {
	t.Parallel()
	m, _ := flowFixture(t, "pcap/test_ethernet.pcap", 1)
	first := t.TempDir()
	m.SetExportDir(first)
	flowPress(&m, "/")
	m.filterBar.input.SetValue("dport=80")
	flowPress(&m, "enter", "f")
	m, write := update(t, m, keyMsg("e"))
	if write == nil || !strings.Contains(m.View(), "exporting 5 packet(s)") {
		t.Fatal("no pending flow export")
	}
	second := t.TempDir()
	m.SetExportDir(second)
	flowPress(&m, "f", "/")
	m.filterBar.input.SetValue("dport=65534")
	flowPress(&m, "enter")
	const attempts = 2048
	for range attempts {
		var duplicate tea.Cmd
		m, duplicate = update(t, m, keyMsg("e"))
		if duplicate != nil {
			t.Fatal("a second export replaced the pending selection")
		}
	}
	if !strings.Contains(m.View(), "exporting 5 packet(s)") || !strings.Contains(m.View(), exportBusyNotice) {
		t.Fatal(m.View())
	}
	delivery := write()
	m, _ = update(t, m, delivery)
	if m.err != nil || len(m.offline.matches) != 0 || !strings.Contains(m.View(), "exported 5 packet(s)") {
		t.Fatal(m.View())
	}
	m, retry := update(t, m, keyMsg("e"))
	m, _ = update(t, m, delivery)
	if retry == nil || !strings.Contains(m.View(), "exporting 0 packet(s)") || strings.Contains(m.View(), "exported 5 packet(s)") || strings.Contains(m.View(), exportBusyNotice) {
		t.Fatalf("stale export result changed retry: %s", m.View())
	}
	m, _ = update(t, m, retry())
	if m.err != nil || !strings.Contains(m.View(), "exported 0 packet(s)") {
		t.Fatal(m.View())
	}
	for _, selection := range []struct {
		dir   string
		count int
	}{{first, 5}, {second, 0}} {
		files, err := os.ReadDir(selection.dir)
		if err != nil || len(files) != 1 {
			t.Fatalf("expected one file, got %v: %v", files, err)
		}
		file, err := capture.OpenOffline(filepath.Join(selection.dir, files[0].Name()))
		if err != nil {
			t.Fatal(err)
		}
		if got := file.Len(); got != selection.count {
			t.Errorf("export has %d frames, want %d", got, selection.count)
		}
		for i := range file.Len() {
			if file.Metadata(i).DstPort != 80 {
				t.Error("flow export leaked a reply")
			}
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestOfflineExportQuit keeps the file open until an accepted export succeeds or fails.
func TestOfflineExportQuit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key    string
		broken bool
	}{{"q", false}, {"ctrl+c", true}} {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()
			m, _ := flowFixture(t, "pcap/test_ethernet.pcap", 1)
			dir := t.TempDir()
			if tc.broken {
				dir = filepath.Join(dir, "missing")
			}
			m.SetExportDir(dir)
			m, write := update(t, m, keyMsg("e"))
			m, early := update(t, m, keyMsg(tc.key))
			if early != nil || write == nil || m.closed || !strings.Contains(m.View(), "Finishing export before exit") {
				t.Fatal("quit did not wait for the offline export")
			}
			for _, key := range []string{"e", "?", "j", "/", "q", "ctrl+c"} {
				var command tea.Cmd
				m, command = update(t, m, keyMsg(key))
				if command != nil || m.offline.position != 0 || m.filterBar.editing || !strings.Contains(m.View(), "Finishing export before exit") {
					t.Fatalf("key %q disrupted shutdown", key)
				}
			}
			m, quit := update(t, m, write())
			if quit == nil || !m.closed || (m.ShutdownError() != nil) != tc.broken {
				t.Fatalf("wrong export exit: %v", m.ShutdownError())
			}
			if _, ok := quit().(tea.QuitMsg); !ok {
				t.Fatal("export did not complete quit")
			}
			if tc.broken {
				if !strings.Contains(m.ShutdownError().Error(), "export: open destination") {
					t.Fatal(m.ShutdownError())
				}
			} else if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Fatalf("quit lost the export: %v %v", files, err)
			}
		})
	}
}

// TestOfflineExportDirectExit verifies command dispatch and terminal shutdown can win in either order.
func TestOfflineExportDirectExit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name               string
		exitFirst, missing bool
	}{
		{"exit before command", true, false},
		{"exit before failed command", true, true},
		{"exit before result", false, false},
		{"exit before failed result", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := flowFixture(t, "pcap/test_ethernet.pcap", 1)
			dir := t.TempDir()
			if tc.missing {
				dir = filepath.Join(dir, "missing")
			}
			m.SetExportDir(dir)
			m, write := update(t, m, keyMsg("e"))
			if write == nil {
				t.Fatal("missing export command")
			}
			if tc.exitFirst {
				m.Shutdown()
			}
			reply := write().(exportResultMsg)
			m.Shutdown()
			if (reply.err != nil) != tc.missing || (m.ShutdownError() != nil) != tc.missing || m.pendingExport != nil {
				t.Fatalf("direct exit outcome: command %v, shutdown %v, pending %t", reply.err, m.ShutdownError(), m.pendingExport != nil)
			}
			if !tc.missing && reply.result.Packets != 10 {
				t.Fatalf("command did not observe the original result: %v", reply.result)
			}
			for _, late := range []exportResultMsg{reply, {}} {
				next, cmd := update(t, m, late)
				if cmd != nil || next.statusIsExport || next.err != nil || !next.closed {
					t.Fatal("accepted a result without an active job")
				}
			}
		})
	}
}

// stalledSelection holds a real indexed export after its first staged packet.
type stalledSelection struct {
	*capture.Offline
	pause func()
}

// Packet releases the second read only after the test has exercised in-flight interactions.
func (s stalledSelection) Packet(i int) (store.Packet, error) {
	if i == 1 {
		s.pause()
	}
	return s.Offline.Packet(i)
}

const ethernetFixtureFrames = 10

// TestOfflineExportRecovery changes the open capture while its selection is being streamed.
func TestOfflineExportRecovery(t *testing.T) {
	t.Parallel()
	const indexedBlock = 32_768
	for _, tc := range []struct {
		name   string
		copies int
	}{
		{"short capture", 1},
		{"complete view block and tail", indexedBlock/ethernetFixtureFrames + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkOfflineExportRecovery(t, tc.copies)
		})
	}
}

// checkOfflineExportRecovery holds the second packet across a filter change and an interrupted export.
func checkOfflineExportRecovery(t *testing.T, copies int) {
	t.Helper()
	const matchingFlow = 5
	m, path := flowFixture(t, "pcap/test_ethernet.pcap", copies)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	m.SetExportDir(dir)
	paused, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	source := stalledSelection{m.offline.file, func() {
		close(paused)
		<-resume
	}}
	job := newOfflineExport(filepath.Join(dir, "first.pcapng"), source, m.offline.matches)
	m.pendingExport = job
	result := make(chan tea.Msg, 1)
	finished := make(chan struct{})
	setTime := func(at time.Time) {
		t.Helper()
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	run := chaos.Builder{
		Name: "input changed after first staged frame",
		Faults: []chaos.Fault{{
			Inject: func() {
				go func() {
					defer close(finished)
					result <- job.run()
				}()
				select {
				case <-paused:
				case reply := <-result:
					t.Fatalf("export finished without second read: %v", reply)
				}
			},
			Remediate: func() {
				release()
				<-finished
			},
		}, {
			Inject:    func() { setTime(info.ModTime().Add(time.Hour)) },
			Remediate: func() { setTime(info.ModTime()) },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 || filepath.Ext(files[0].Name()) != ".tmp" {
				t.Fatalf("expected only the stage: %v %v", files, err)
			}
			flowPress(&m, "j", "enter")
			if m.offline.position != 1 || m.state != viewLiveTail || !strings.Contains(m.View(), "capture changed") {
				t.Fatal(m.View())
			}
			held := m.offline.matches
			before := slices.Clone(held)
			flowPress(&m, "/")
			m.filterBar.input.SetValue("dport=80")
			flowPress(&m, "enter", "f")
			if len(m.offline.matches) != matchingFlow*copies || !slices.Equal(held, before) || m.pendingExport != job {
				t.Fatal("reselection changed the paused export")
			}
			flowPress(&m, "/")
			m.filterBar.input.SetValue("")
			flowPress(&m, "enter")
			if !slices.Equal(m.offline.matches, before) || !slices.Equal(held, before) {
				t.Fatal("clearing filter lost the full selection")
			}
			release()
			m, _ = update(t, m, <-result)
			if !strings.Contains(m.View(), "export: read frame 1") || !strings.Contains(m.View(), "capture changed") {
				t.Fatal(m.View())
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatalf("interrupted export left files: %v %v", files, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			completeOfflineExport(t, &m)
			files, err := os.ReadDir(dir)
			want := ethernetFixtureFrames * copies
			if err != nil || len(files) != 1 || m.err != nil || !strings.Contains(m.View(), fmt.Sprintf("exported %d packet(s)", want)) {
				t.Fatalf("recovery %v %v: %s", files, err, m.View())
			}
			reopened, err := capture.OpenOffline(filepath.Join(dir, files[0].Name()))
			if err != nil {
				t.Fatal(err)
			}
			if n, err := reopened.Len(), reopened.Close(); n != want || err != nil {
				t.Fatalf("recovered %d frames, want %d: %v", n, want, err)
			}
		}},
	}.Build()
	run(t)
}

// TestOfflineDetailExportFailure keeps a failed write visible across independent detail transitions.
func TestOfflineDetailExportFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                          string
		before, after, broken, cancel bool
	}{
		{"export fails before Enter", true, false, false, false},
		{"export fails before detail opens", false, false, false, false},
		{"export fails after detail opens", false, true, false, false},
		{"detail fails after export", false, false, true, false},
		{"export fails after detail error", false, true, true, false},
		{"cancel a failed read", false, false, true, true},
		{"cancel before the late export", false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, src := detailFixture(t)
			info, err := os.Stat(src)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			move := func(from, to string) {
				t.Helper()
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			touch := func(at time.Time) {
				t.Helper()
				if err := os.Chtimes(src, at, at); err != nil {
					t.Fatal(err)
				}
			}
			m.SetExportDir(dir)
			var failure exportResultMsg
			test := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() { move(dir, dir+".moved") },
				Remediate: func() {
					move(dir+".moved", dir)
					touch(info.ModTime())
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				var write, read tea.Cmd
				m, write = update(t, m, keyMsg("e"))
				if write == nil {
					t.Fatal("missing export command")
				}
				failure = write().(exportResultMsg)
				if !errors.Is(failure.err, os.ErrNotExist) {
					t.Fatalf("expected an absent destination: %v", failure.err)
				}
				if tc.before {
					m, _ = update(t, m, failure)
				}
				m, read = update(t, m, keyMsg("enter"))
				if read == nil || !strings.Contains(m.View(), "Loading packet") {
					t.Fatal("missing detail request")
				}
				if tc.before && !errors.Is(m.err, failure.err) {
					t.Error("starting detail erased the export failure")
				}
				if !tc.before && !tc.after {
					m, _ = update(t, m, failure)
				}
				if tc.cancel {
					m, _ = update(t, m, keyMsg("q"))
				}
				if tc.broken {
					touch(info.ModTime().Add(time.Hour))
				}
				detail := read().(detailResultMsg)
				if (detail.err != nil) != tc.broken {
					t.Fatalf("detail fault: %v", detail.err)
				}
				m, _ = update(t, m, detail)
				if tc.after {
					m, _ = update(t, m, failure)
				}
				if !tc.broken && !tc.cancel {
					if m.state != viewDetail {
						t.Fatal("successful detail did not open")
					}
					m, _ = update(t, m, keyMsg("esc"))
				}
				if m.state != viewLiveTail || m.closed || !errors.Is(m.err, failure.err) || strings.Count(m.View(), failure.err.Error()) != 1 {
					t.Errorf("returning to table lost or duplicated export failure: %v", m.err)
				}
				if detail.err != nil && errors.Is(m.err, detail.err) == tc.cancel {
					t.Errorf("wrong detail error after cancellation=%t: %v", tc.cancel, m.err)
				}
				const cancellations = 128
				for range cancellations {
					m, read = update(t, m, keyMsg("enter"))
					if read == nil {
						t.Fatal("stale reply retained the reader")
					}
					m, _ = update(t, m, keyMsg("q"))
					m, _ = update(t, m, read())
					if m.closed || !errors.Is(m.err, failure.err) || strings.Count(m.View(), failure.err.Error()) != 1 {
						t.Fatal("cancellation changed the export failure")
					}
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				completeOfflineExport(t, &m)
				m, _ = update(t, m, failure)
				if m.err != nil || m.exportFailure != nil || !strings.Contains(m.View(), "exported 2 packet(s)") {
					t.Fatalf("retry did not replace the old failure: %v", m.err)
				}
				files, err := os.ReadDir(dir)
				if err != nil || len(files) != 1 {
					t.Fatalf("export retry: %v, %v", files, err)
				}
				reopened, err := capture.OpenOffline(filepath.Join(dir, files[0].Name()))
				if err != nil {
					t.Fatal(err)
				}
				if count, err := reopened.Len(), reopened.Close(); err != nil || count != 2 {
					t.Fatalf("retry reopened with %d frames: %v", count, err)
				}
			}}}.Build()
			test(t)
		})
	}
}
