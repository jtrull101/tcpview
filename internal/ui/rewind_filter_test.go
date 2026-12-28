package ui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// editRewindFilter commits an expression through the interactive editor.
func editRewindFilter(t *testing.T, m *Model, expression string) {
	t.Helper()
	*m, _ = update(t, *m, keyMsg("/"))
	m.filterBar.input.SetValue(expression)
	*m, _ = update(t, *m, keyMsg("enter"))
	if m.filterBar.editing || m.filterBar.err != nil || m.filterBar.text != expression {
		t.Fatalf("filter %q did not apply: %v", expression, m.filterBar.err)
	}
}

// filteredWindow delivers a complete immutable snapshot with a known request identity.
func filteredWindow(t *testing.T, frames []store.Packet) Model {
	t.Helper()
	m := NewModelWithSource("eth0", nil)
	at := time.Unix(1, 0)
	m.timeline = timelineState{active: true, at: at}
	m.pendingRewind = &at
	m, _ = update(t, m, archiveWindowMsg{request: &at, snapshot: true, pkts: frames})
	return m
}

// TestRewindFilterStorage requires contiguous matches to borrow just the selected range.
func TestRewindFilterStorage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, expr   string
		first, count int
	}{
		{"all", "proto=tcp", 0, 6},
		{"middle", "iface=eth1", 2, 3},
		{"first", "sport=1000", 0, 1},
		{"last", "sport=1005", 5, 1},
		{"no matches", "proto=udp", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frames := make([]store.Packet, 6)
			for i := range frames {
				frames[i] = samplePacket(i)
				if i >= 2 && i <= 4 {
					frames[i].Iface = "eth1"
				}
			}
			m := filteredWindow(t, frames)
			editRewindFilter(t, &m, tc.expr)
			if m.displayed.count() != tc.count || cap(m.displayed.packets) != tc.count {
				t.Fatalf("selection size %d capacity %d want %d", m.displayed.count(), cap(m.displayed.packets), tc.count)
			}
			for i := range m.displayed.count() {
				if m.displayed.at(i) != &frames[tc.first+i] {
					t.Fatalf("copied contiguous packet at %d", i)
				}
			}
			editRewindFilter(t, &m, "")
			if m.displayed.count() != len(frames) || m.displayed.at(0) != &frames[0] {
				t.Fatal("clearing the filter lost the full window")
			}
		})
	}
}

// TestRewindFilterMetadata checks that only selected metadata-only records block publication.
func TestRewindFilterMetadata(t *testing.T) {
	t.Parallel()
	frames := make([]store.Packet, 7)
	for i := range frames {
		frames[i] = samplePacket(i)
		frames[i].Raw = []byte{byte(i)}
		if i%2 == 1 {
			frames[i].Iface = "eth1"
		}
	}
	frames[5].MetadataOnly = true
	frames[5].Raw = nil
	m := filteredWindow(t, frames)
	m.archiveReader = store.NewArchiveReader(t.TempDir())
	for _, step := range []struct {
		expr    string
		count   int
		blocked bool
	}{
		{"iface=eth0", 4, false},
		{"iface=eth1", 3, true},
		{"sport=1004", 1, false},
		{"sport=1005", 1, true},
		{"dport=80", 0, false},
		{"", 7, true},
	} {
		editRewindFilter(t, &m, step.expr)
		reason := m.exportBlockReason()
		if m.displayed.count() != step.count || (reason != "") != step.blocked {
			t.Fatalf("filter %q matched %d, export reason %q", step.expr, m.displayed.count(), reason)
		}
	}
}

// TestRewindFilterExport holds a real filtered export while the user switches to the opposite selection.
func TestRewindFilterExport(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		unavailable bool
	}{{"export resumes", false}, {"destination unavailable", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			m.startPipeline()
			defer func() { m.Shutdown() }()
			const count = 2*offlinePageSize + 2
			at := time.Unix(1, 0)
			frames := make([]store.Packet, count)
			for i := range frames {
				p := samplePacket(i)
				p.Time = at
				p.Raw = []byte(fmt.Sprintf("frame %d", i))
				p.Length = len(p.Raw)
				if i%2 == 1 {
					p.Iface = "eth1"
				}
				frames[i] = p
			}
			if failed, err := m.archive.WriteBatch(frames); failed != 0 || err != nil {
				t.Fatal(failed, err)
			}
			m.timeline = timelineState{active: true, at: at}
			m = loadRewindWindow(t, m)
			editRewindFilter(t, &m, "iface=eth1")
			dir := t.TempDir()
			if tc.unavailable {
				m.SetExportDir(filepath.Join(dir, "missing"))
			} else {
				m.SetExportDir(dir)
			}
			m, begin := update(t, m, keyMsg("e"))
			original := m.pendingExport
			if begin == nil || original == nil || original.count != count/2 {
				t.Fatal("missing interleaved export")
			}
			entered, release := make(chan struct{}), make(chan struct{})
			stalled := newExportRequest(original.path, original.count, func() (export.Result, error) {
				close(entered)
				<-release
				return original.write()
			})
			m.pendingExport = stalled
			completed := make(chan tea.Msg, 1)
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject: func() {
						go func() { completed <- stalled.run() }()
						<-entered
					},
					Remediate: func() { close(release); m, _ = update(t, m, <-completed) },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					editRewindFilter(t, &m, "iface=eth0")
					if m.displayed.count() != count/2 || m.displayed.at(0).Iface != "eth0" || m.pendingExport != stalled {
						t.Fatal("stalled export displaced the active filter")
					}
					m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEnd})
					detail, _ := update(t, m, keyMsg("enter"))
					if detail.selected.SrcPort != frames[count-2].SrcPort {
						t.Fatal("wrong detail during export")
					}
					for _, key := range []tea.KeyType{tea.KeyLeft, tea.KeyRight} {
						var read tea.Cmd
						m, read = update(t, m, tea.KeyMsg{Type: key})
						if read == nil || m.rewindArchive != nil || m.exportBlockReason() == "" || m.pendingExport != stalled {
							t.Fatal("held export pinned the old display cache")
						}
						m, _ = update(t, m, read())
					}
					if m.displayed.count() != count/2 || m.displayed.at(0).Iface != "eth0" || m.pendingExport != stalled {
						t.Fatal("scrubbing changed the export or active filter")
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if m.pendingExport != nil || (m.err != nil) != tc.unavailable || m.displayed.at(0).Iface != "eth0" {
						t.Fatalf("wrong selection or export status after release: %v", m.err)
					}
					if tc.unavailable {
						if !errors.Is(m.err, os.ErrNotExist) {
							t.Fatal(m.err)
						}
						if _, err := os.Lstat(original.path); !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("failed export published a file: %v", err)
						}
					} else {
						checkFilteredExport(t, original.path, frames, 1)
					}
					m.SetExportDir(dir)
					var next tea.Cmd
					m, next = update(t, m, keyMsg("e"))
					if next == nil || m.pendingExport == nil {
						t.Fatal("export did not recover")
					}
					path := m.pendingExport.path
					m, _ = update(t, m, next())
					if m.err != nil || m.pendingExport != nil {
						t.Fatalf("second export: %v", m.err)
					}
					checkFilteredExport(t, path, frames, 0)
				}},
			}
			run.Build()(t)
		})
	}
}

// checkFilteredExport reopens the entire PCAPNG and compares every selected frame, including timestamp ties.
func checkFilteredExport(t *testing.T, path string, frames []store.Packet, first int) {
	t.Helper()
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	if file.Len() != len(frames)/2 {
		t.Fatalf("exported %d frames", file.Len())
	}
	for i := range file.Len() {
		want := frames[first+2*i]
		got, err := file.Packet(i)
		if err != nil || !got.Time.Equal(want.Time) || got.Iface != want.Iface || !bytes.Equal(got.Raw, want.Raw) {
			t.Fatalf("exported match %d: %q on %s, error %v", i, got.Raw, got.Iface, err)
		}
	}
}

// TestRewindFilterOrder checks equal timestamps across four uneven scan partitions and multiple table pages.
func TestRewindFilterOrder(t *testing.T) {
	t.Parallel()
	const count = 200_003
	const stride = 3
	p := samplePacket(0)
	p.Time = time.Unix(1, 0)
	frames := make([]store.Packet, count)
	for i := range frames {
		frames[i] = p
		frames[i].Length = i + 1
		if i%stride == 0 {
			frames[i].Iface = "eth1"
		}
	}
	m := filteredWindow(t, frames)
	editRewindFilter(t, &m, "iface=eth1 src=10.0.0.1 dport=443 proto=tcp")
	const matches = (count + stride - 1) / stride
	if m.displayed.count() != matches {
		t.Fatalf("got %d matches want %d", m.displayed.count(), matches)
	}
	for i := range m.displayed.count() {
		if m.displayed.at(i).Length != i*stride+1 {
			t.Fatalf("match %d reordered, length %d", i, m.displayed.at(i).Length)
		}
		if m.displayed.at(i) != &frames[i*stride] {
			t.Fatalf("copied interleaved packet at %d", i)
		}
	}
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	detail, _ := update(t, m, keyMsg("enter"))
	if detail.state != viewDetail || detail.selected.Length != (matches-1)*stride+1 {
		t.Fatalf("last match detail length %d", detail.selected.Length)
	}
	m, _ = update(t, m, keyMsg("/"))
	m.filterBar.input.SetValue("sport=invalid")
	m, _ = update(t, m, keyMsg("enter"))
	if m.filterBar.err == nil || m.displayed.count() != matches {
		t.Fatal("malformed filter changed the selection")
	}
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.filterBar.editing || m.displayed.count() != matches {
		t.Fatal("canceling the edit lost matches")
	}
	editRewindFilter(t, &m, "")
	for i := range frames {
		if m.displayed.at(i).Length != i+1 {
			t.Fatalf("backing packet %d overwritten", i)
		}
	}
}
