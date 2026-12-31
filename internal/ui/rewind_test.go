package ui

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

func newArchivedModel(t *testing.T) (Model, string) {
	t.Helper()
	return archivedModelWithFormat(t, false)
}

// archivedModelWithFormat exercises the same capture path with either on-disk encoding.
func archivedModelWithFormat(t *testing.T, binary bool) (Model, string) {
	t.Helper()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	dir := t.TempDir()
	a, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: binary})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, a.Close) })
	m.EnableArchive(a, store.NewArchiveReader(dir))
	return m, dir
}

// --- positive ---

func TestModel_LeftArrowEntersRewindMode(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)

	mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	m = mUpdated.(Model)
	if !m.timeline.active {
		t.Fatal("timeline.active = false after left arrow")
	}
}

func TestModel_EvictedPacketsGetArchived(t *testing.T) {
	t.Parallel()
	m, dir := newArchivedModel(t)

	const n = ringCapacity + 10
	base := time.Now()
	for i := 0; i < n; i++ {
		mUpdated, _ := m.Update(packetMsg(samplePacket(i)))
		m = mUpdated.(Model)
	}
	_ = m.archive.Close() // flush before reading back

	r := store.NewArchiveReader(dir)
	got, err := r.Range(base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != 10 {
		t.Fatalf("archived %d packets, want exactly the 10 evicted from a %d-cap ring after %d adds", len(got), ringCapacity, n)
	}
}

func TestModel_RewindShowsArchivedPacketsOutsideRingWindow(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)

	old := samplePacket(1)
	old.Time = time.Now().Add(-time.Hour)
	if err := m.archive.Write(old); err != nil {
		t.Fatalf("archive.Write error: %v", err)
	}

	m.timeline = timelineState{active: true, at: old.Time}
	m = loadRewindWindow(t, m)
	pkts := m.packetsForDisplay()
	found := false
	for _, p := range pkts {
		if p.Time.Equal(old.Time) {
			found = true
		}
	}
	if !found {
		t.Fatal("packetsForDisplay did not include an archived packet within the rewind window")
	}
}

func TestModel_CapitalLJumpsToLive(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.timeline = timelineState{active: true, at: time.Now()}

	mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("L")})
	m = mUpdated.(Model)
	if m.timeline.active {
		t.Fatal("timeline.active = true after 'L'")
	}
}

func TestModel_ViewLiveTailShowsRewoundStatus(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.timeline = timelineState{active: true, at: time.Now()}
	if out := m.viewLiveTail(); !strings.Contains(out, "rewound") {
		t.Fatalf("viewLiveTail() = %q, want it to mention 'rewound'", out)
	}
}

// --- negative ---

func TestModel_RewindWithNoArchiveStillUsesRing(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs) // no EnableArchive call

	base := time.Now()
	mUpdated, _ := m.Update(packetMsg(samplePacket(1)))
	m = mUpdated.(Model)

	m.timeline = timelineState{active: true, at: base}
	pkts := m.packetsForDisplay() // must not panic with archiveReader == nil
	if len(pkts) == 0 {
		t.Fatal("packetsForDisplay returned nothing for a packet within the ring's window")
	}
}

// TestModel_ArchiveWriteErrorIsSurfacedNotFatal checks loss reporting and the next healthy eviction.
func TestModel_ArchiveWriteErrorIsSurfacedNotFatal(t *testing.T) {
	t.Parallel()
	t.Run("invalid metadata", func(t *testing.T) {
		t.Parallel()
		verifyEvictionFailure(t, os.ErrInvalid)
	})
	// Only a non-root Unix process can rely on removal of directory write access.
	if os.Geteuid() > 0 {
		t.Run("directory permission", func(t *testing.T) {
			t.Parallel()
			verifyEvictionFailure(t, os.ErrPermission)
		})
	}
}

// verifyEvictionFailure drives the same model through a failed archive write and a successful retry with a different frame.
func verifyEvictionFailure(t *testing.T, want error) {
	t.Helper()
	m, dir := newArchivedModel(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	start := time.Unix(1, 0).UTC()
	first := samplePacket(0)
	first.Time = start
	push := func(i int) {
		t.Helper()
		p := samplePacket(i)
		p.Time = start.Add(time.Duration(i) * time.Second)
		if i == 0 {
			p = first
		}
		next, _ := m.Update(packetMsg(p))
		m = next.(Model)
	}
	run := chaos.Builder{
		Name: "restore archive eviction",
		Faults: []chaos.Fault{{
			Inject: func() {
				if want == os.ErrInvalid {
					first.MetadataOnly, first.Raw = true, []byte("unexpected")
				} else if err := root.Chmod(".", 0500); err != nil {
					t.Fatal(err)
				}
			},
			Remediate: func() {
				if want == os.ErrPermission {
					if err := root.Chmod(".", 0700); err != nil {
						t.Fatal(err)
					}
				}
			},
		}},
		During: []func(*testing.T){func(t *testing.T) {
			for i := range ringCapacity + 1 {
				push(i)
			}
			if !errors.Is(m.err, want) || m.archive.Acknowledged() != 0 {
				t.Fatalf("missing archive error: got %v, want %v, writes %d", m.err, want, m.archive.Acknowledged())
			}
			if !m.archiveGaps.Overlaps(start, start) {
				t.Fatal("missing eviction gap")
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			push(ringCapacity + 1)
			next := start.Add(time.Second)
			got, err := m.archiveReader.Range(start, next)
			if err != nil || len(got) != 1 || !got[0].Time.Equal(next) || m.archive.Acknowledged() != 1 {
				t.Fatalf("archive did not recover after failure: got %v, %v", got, err)
			}
			if !m.archiveGaps.Overlaps(start, start) || m.archiveGaps.Overlaps(next, next) {
				t.Fatal("wrong eviction gap after recovery")
			}
		}},
	}.Build()
	run(t)
}

// --- chaos ---

func TestModel_Chaos_RapidRewindScrubbing(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	for i := 0; i < 50; i++ {
		mUpdated, _ := m.Update(packetMsg(samplePacket(i)))
		m = mUpdated.(Model)
	}

	keys := []tea.KeyMsg{
		{Type: tea.KeyLeft}, {Type: tea.KeyLeft}, {Type: tea.KeyRight},
		{Type: tea.KeyRunes, Runes: []rune("L")}, {Type: tea.KeyRight}, {Type: tea.KeyLeft},
	}
	for i := 0; i < 500; i++ {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("Update panicked at i=%d: %v", i, rec)
				}
			}()
			mUpdated, _ := m.Update(keys[i%len(keys)])
			m = mUpdated.(Model)
			_ = m.View()
		}()
	}
}

// --- detail pane integration ---

func TestModel_EnterOnLiveTailOpensDetailForCursorRow(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	mUpdated, _ := m.Update(packetMsg(samplePacket(1)))
	m = mUpdated.(Model)
	mUpdated, _ = m.Update(tickMsg(time.Now()))
	m = mUpdated.(Model)

	mUpdated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mUpdated.(Model)
	if m.state != viewDetail {
		t.Fatalf("state = %v, want viewDetail after enter on a populated table", m.state)
	}
}

func TestModel_AnyKeyClosesDetailBackToLiveTail(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.state = viewDetail
	m.selected = samplePacket(1)

	mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m = mUpdated.(Model)
	if m.state != viewLiveTail {
		t.Fatalf("state = %v, want viewLiveTail after any key in detail view", m.state)
	}
}

func TestModel_QuestionMarkOpensHelpAnyKeyCloses(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)

	mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	m = mUpdated.(Model)
	if m.state != viewHelp {
		t.Fatalf("state = %v, want viewHelp after '?'", m.state)
	}
	if out := m.View(); !strings.Contains(out, "keybindings") {
		t.Fatalf("View() in help state = %q, want it to show the help text", out)
	}

	mUpdated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = mUpdated.(Model)
	if m.state != viewLiveTail {
		t.Fatalf("state = %v, want viewLiveTail after closing help", m.state)
	}
}

func TestModel_EnterWithEmptyTableIsNoop(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs) // no packets added, table empty

	mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mUpdated.(Model)
	if m.state != viewLiveTail {
		t.Fatalf("state = %v, want to stay viewLiveTail when the table is empty", m.state)
	}
}

func TestModel_Chaos_DetailAndHelpTogglingNeverPanics(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	for i := 0; i < 30; i++ {
		mUpdated, _ := m.Update(packetMsg(samplePacket(i)))
		m = mUpdated.(Model)
	}
	mUpdated, _ := m.Update(tickMsg(time.Now()))
	m = mUpdated.(Model)

	keys := []tea.KeyMsg{
		{Type: tea.KeyEnter}, {Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune("?")},
		{Type: tea.KeyRunes, Runes: []rune("q")}, {Type: tea.KeyDown}, {Type: tea.KeyUp},
	}
	for i := 0; i < 500; i++ {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("Update panicked at i=%d: %v", i, rec)
				}
			}()
			mUpdated, _ := m.Update(keys[i%len(keys)])
			m = mUpdated.(Model)
			_ = m.View()
		}()
	}
}

// --- export integration ---

func TestModel_EKeyExportsDisplayedPacketsToPcap(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.SetExportDir(t.TempDir())

	withRaw := samplePacket(1)
	withRaw.Raw = []byte("a raw ethernet frame")
	mUpdated, _ := m.Update(packetMsg(withRaw))
	m = mUpdated.(Model)
	mUpdated, _ = m.Update(tickMsg(time.Now()))
	m = mUpdated.(Model)

	m = press(t, m, "e")

	if m.status == "" {
		t.Fatal("status is empty after export")
	}
	if !strings.Contains(m.status, "exported 1 packet") {
		t.Fatalf("status = %q, want it to mention exporting 1 packet", m.status)
	}

	entries, err := os.ReadDir(m.exportDir)
	if err != nil {
		t.Fatalf("ReadDir error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("export dir has %d entries, want 1", len(entries))
	}
}

func TestModel_ExportWithNoDisplayedPacketsWritesZero(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.SetExportDir(t.TempDir())

	m = press(t, m, "e")
	if !strings.Contains(m.status, "exported 0 packet") {
		t.Fatalf("status = %q, want it to mention exporting 0 packets", m.status)
	}
}

func TestModel_ExportErrorIsSurfacedOnErrField(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.SetExportDir(filepath.Join(t.TempDir(), "does-not-exist"))

	m = press(t, m, "e")
	if m.err == nil {
		t.Fatal("err is nil after exporting to a nonexistent directory")
	}
}

// --- extreme resize across every screen state ---
//
// Mirrors manual testing via a real tmux session resized down to 1x1 (and
// various other extremes) while live-tailing, mid-filter-edit, viewing
// packet detail, viewing help, and on the interface picker - all survived
// without a crash. These tests pin that down as an automated regression
// check, including dimensions a real terminal couldn't even produce
// (negative, exactly zero) for extra margin.

func extremeSizes() []tea.WindowSizeMsg {
	return []tea.WindowSizeMsg{
		{Width: 0, Height: 0},
		{Width: 1, Height: 1},
		{Width: -5, Height: -5},
		{Width: 300, Height: 1},
		{Width: 1, Height: 300},
		{Width: 150, Height: 24}, // back to a sane size
	}
}

func resizeThroughAllSizes(t *testing.T, m Model) Model {
	t.Helper()
	for _, sz := range extremeSizes() {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("Update(%+v) panicked: %v", sz, rec)
				}
			}()
			mUpdated, _ := m.Update(sz)
			m = mUpdated.(Model)
			_ = m.View()
		}()
	}
	return m
}

func TestModel_ExtremeResize_OnInterfacePicker(t *testing.T) {
	t.Parallel()
	m := NewModel([]capture.Interface{{Name: "eth0"}, {Name: "lo"}}, nil)
	resizeThroughAllSizes(t, m)
}

func TestModel_ExtremeResize_OnLiveTail(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	mUpdated, _ := m.Update(packetMsg(samplePacket(1)))
	m = mUpdated.(Model)
	mUpdated, _ = m.Update(tickMsg(time.Now()))
	m = mUpdated.(Model)
	resizeThroughAllSizes(t, m)
}

func TestModel_ExtremeResize_WhileEditingFilter(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	m = mUpdated.(Model)
	mUpdated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	m = mUpdated.(Model)
	if !m.filterBar.editing {
		t.Fatal("setup failed: not in filter-editing mode")
	}
	resizeThroughAllSizes(t, m)
}

func TestModel_ExtremeResize_OnPacketDetail(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.state = viewDetail
	m.selected = samplePacket(1)
	resizeThroughAllSizes(t, m)
}

func TestModel_ExtremeResize_OnHelpScreen(t *testing.T) {
	t.Parallel()
	fs := newFakeSource()
	m := NewModelWithSource("eth0", fs)
	m.state = viewHelp
	resizeThroughAllSizes(t, m)
}

func TestModel_ExtremeResize_WhileRewound(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	for i := 0; i < 20; i++ {
		mUpdated, _ := m.Update(packetMsg(samplePacket(i)))
		m = mUpdated.(Model)
	}
	m.timeline = timelineState{active: true, at: time.Now()}
	resizeThroughAllSizes(t, m)
}

// --- rewind boundary conditions ---
//
// Mirrors a real live session: rewound 120 steps (20 minutes) before any
// capture had even started, combined a zero-match filter with an active
// rewind over a window that *does* have real data, and spammed 60 rapid
// alternating left/right presses - all against a running instance via
// tmux, all survived cleanly. These pin down the same scenarios as fast
// automated checks.

func TestModel_RewindFarBeforeAnyDataIsEmptyNotError(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	mUpdated, _ := m.Update(packetMsg(samplePacket(1)))
	m = mUpdated.(Model)

	// 120 steps back (20 minutes) - well before this model (or its archive)
	// ever had any data at all.
	for i := 0; i < 120; i++ {
		mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyLeft})
		m = mUpdated.(Model)
	}
	if !m.timeline.active {
		t.Fatal("timeline.active = false after stepping back")
	}

	pkts := m.packetsForDisplay()
	if len(pkts) != 0 {
		t.Fatalf("packetsForDisplay() = %d packets, want 0 for a window far before any data existed", len(pkts))
	}
	// The real point of this test: it must not panic or hang getting here.
	_ = m.View()
}

func TestModel_RewindWithZeroMatchFilterOverRealData(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)

	base := time.Now()
	for i := 0; i < 20; i++ {
		p := samplePacket(i)
		p.Time = base.Add(time.Duration(i) * time.Second)
		mUpdated, _ := m.Update(packetMsg(p))
		m = mUpdated.(Model)
	}

	// Filter on a port nothing matches, then rewind into the exact window
	// that DOES have real (but now filtered-out) data.
	mUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	m = mUpdated.(Model)
	for _, r := range "dport=9999" {
		mUpdated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = mUpdated.(Model)
	}
	mUpdated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mUpdated.(Model)
	if m.filterBar.editing {
		t.Fatal("still editing after applying the filter")
	}

	m.timeline = timelineState{active: true, at: base.Add(10 * time.Second)}
	m.refreshRows()

	if len(m.table.Rows()) != 0 {
		t.Fatalf("table has %d rows, want 0 (real data present, but none matches dport=9999)", len(m.table.Rows()))
	}
}

func TestModel_Stress_RapidAlternatingScrubAgainstRealData(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	for i := 0; i < 30; i++ {
		mUpdated, _ := m.Update(packetMsg(samplePacket(i)))
		m = mUpdated.(Model)
	}

	for i := 0; i < 60; i++ {
		key := tea.KeyLeft
		if i%2 == 0 {
			key = tea.KeyRight
		}
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("Update panicked at i=%d: %v", i, rec)
				}
			}()
			mUpdated, _ := m.Update(tea.KeyMsg{Type: key})
			m = mUpdated.(Model)
			_ = m.View()
		}()
	}
}

// loadRewindWindow runs the archive load rewindMoved starts for m's
// current rewind point and delivers its result, the way Bubble Tea would.
func loadRewindWindow(t *testing.T, m Model) Model {
	t.Helper()
	cmd := m.rewindMoved()
	if cmd == nil {
		t.Fatal("rewindMoved started no archive load")
	}
	mUpdated, _ := m.Update(cmd())
	return mUpdated.(Model)
}

func oldArchivedPacket(t *testing.T, m Model, ago time.Duration, port int) store.Packet {
	t.Helper()
	p := samplePacket(port)
	p.Time = time.Now().Add(-ago)
	if err := m.archive.Write(p); err != nil {
		t.Fatalf("archive.Write error: %v", err)
	}
	return p
}

func TestRewind_ArchiveLoadsInBackgroundNotOnEveryRedraw(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	old := oldArchivedPacket(t, m, 10*time.Second, 1)

	m, cmd := update(t, m, keyMsg("left"))
	if cmd == nil {
		t.Fatal("left with an archive enabled started no background load")
	}
	if m.displayed.count() != 0 {
		t.Fatal("archived packet shown before its load finished - the read happened on the Update goroutine")
	}
	m, _ = update(t, m, cmd())
	if m.displayed.count() != 1 || !m.displayed.at(0).Time.Equal(old.Time) {
		t.Fatalf("displayed %d packets after the load, want the archived one", m.displayed.count())
	}

	// Point the reader at an empty archive: redraws while rewound must
	// keep using the cache rather than re-reading the disk every tick.
	// (Swapped rather than deleted - Windows can't delete the file the
	// archive writer still holds open.)
	m.archiveReader = store.NewArchiveReader(t.TempDir())
	m.dirty = true
	m, _ = update(t, m, tickMsg(time.Now()))
	if m.displayed.count() != 1 {
		t.Fatal("redraw re-read the archive instead of using the cached window")
	}
}

func TestRewind_StaleArchiveLoadDropped(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	oldArchivedPacket(t, m, 10*time.Second, 1)

	m, first := update(t, m, keyMsg("left"))
	m, _ = update(t, m, keyMsg("left")) // scrub on before the first load lands
	m, _ = update(t, m, first())
	if !m.rewindArchiveAt.IsZero() {
		t.Fatal("a load for a rewind point the user already left was applied")
	}

	m, _ = update(t, m, keyMsg("L"))
	if m.rewindArchive != nil {
		t.Fatal("jumping to live kept the rewind cache")
	}
}

func TestRewind_EvictedPacketsStayVisibleInLoadedWindow(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	for i := 0; i < ringCapacity; i++ {
		m, _ = update(t, m, packetMsg(samplePacket(i)))
	}
	m.timeline = timelineState{active: true, at: time.Now()}
	m = loadRewindWindow(t, m)
	before := len(m.packetsForDisplay())

	// Fresh packets push the window's oldest out of the ring into the archive.
	for i := 0; i < 50; i++ {
		p := samplePacket(i)
		p.Time = time.Now().Add(time.Hour) // outside the window
		m, _ = update(t, m, packetMsg(p))
	}
	if after := len(m.packetsForDisplay()); after != before {
		t.Fatalf("window shows %d packets after evictions, had %d - evicted ones vanished", after, before)
	}
}

func TestRewind_CorruptArchiveWarnsButStillShowsGoodPackets(t *testing.T) {
	t.Parallel()
	m, dir := newArchivedModel(t)
	old := oldArchivedPacket(t, m, 10*time.Second, 1)
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("archive files = %v (%v), want 1", files, err)
	}
	f, err := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open archive file: %v", err)
	}
	_, _ = f.WriteString("{\"Time\":\"2026-01-01T00:0\n")
	testsupport.Cleanup(t, f.Close)

	m, cmd := update(t, m, keyMsg("left"))
	m, _ = update(t, m, cmd())
	if m.displayed.count() != 1 || !m.displayed.at(0).Time.Equal(old.Time) {
		t.Fatalf("displayed %d packets, want the good archived one despite the corrupt line", m.displayed.count())
	}
	if !strings.Contains(m.View(), "1 corrupt archive line") || m.err != nil {
		t.Fatalf("View() = %q (err %v), want a corruption warning, not an error", m.View(), m.err)
	}
}

func TestRewind_ArchiveReadErrorSurfaced(t *testing.T) {
	t.Parallel()
	m := NewModelWithSource("eth0", newFakeSource())
	m.archiveReader = store.NewArchiveReader(t.TempDir())
	m, cmd := update(t, m, keyMsg("left"))
	if cmd == nil {
		t.Fatal("left started no archive load")
	}
	// Deliver a failed load directly: how the store's errors arise is
	// platform-specific (and tested in store); this is about the UI
	// surfacing one rather than dropping it.
	m, _ = update(t, m, archiveWindowMsg{request: m.pendingRewind, err: errors.New("disk on fire")})
	if m.err == nil || !strings.Contains(m.err.Error(), "rewind: read archive: disk on fire") {
		t.Fatalf("err = %v, want the archive read failure surfaced", m.err)
	}
}

func TestRewind_Chaos_ScrubbingWithLoadsArrivingOutOfOrder(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	for i := 0; i < 30; i++ {
		oldArchivedPacket(t, m, time.Duration(i)*10*time.Second, i)
	}
	var loads []tea.Cmd
	keys := []string{"left", "left", "right", "left", "L", "left", "left"}
	for i := 0; i < 70; i++ {
		var cmd tea.Cmd
		m, cmd = update(t, m, keyMsg(keys[i%len(keys)]))
		if cmd != nil {
			loads = append(loads, cmd)
		}
	}
	// Deliver every load, newest first, then verify only the current one stuck.
	for i := len(loads) - 1; i >= 0; i-- {
		m, _ = update(t, m, loads[i]())
	}
	if m.timeline.active && !m.rewindArchiveAt.IsZero() && !m.rewindArchiveAt.Equal(m.timeline.at) {
		t.Fatalf("cache loaded for %v while rewound to %v", m.rewindArchiveAt, m.timeline.at)
	}
	_ = m.View()
}

func TestModel_ExportWarnsWhenMixingLinkTypes(t *testing.T) {
	t.Parallel()
	m := NewModelWithSource("eth0", newFakeSource())
	m.SetExportDir(t.TempDir())
	for i, lt := range []uint16{1, 113} { // Ethernet, then Linux cooked ("any")
		p := samplePacket(i)
		p.Raw, p.LinkType, p.HasLinkType = []byte("frame"), lt, true
		m, _ = update(t, m, packetMsg(p))
	}
	m, _ = update(t, m, tickMsg(time.Now()))
	m = press(t, m, "e")
	if !strings.Contains(m.status, "exported 2 packet") || !strings.Contains(m.status, "mixes 2 link types") {
		t.Fatalf("status = %q, want the export count and a mixed-link-type warning", m.status)
	}
	entries, _ := os.ReadDir(m.exportDir)
	if len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), ".pcapng") {
		t.Fatalf("export dir = %v, want one .pcapng file", entries)
	}
}

// TestRewindExportAvailability blocks premature exports and verifies recovery after navigation.
func TestRewindExportAvailability(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		failure error
		notice  string
	}{
		{"pending", nil, "loading history"},
		{"unreadable", errors.New("read failure"), "incomplete history"},
		{"corrupt", &store.CorruptLinesError{Lines: 1}, "incomplete history"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			m.SetExportDir(t.TempDir())
			m, load := update(t, m, keyMsg("left"))
			if tc.failure != nil {
				m, _ = update(t, m, archiveWindowMsg{request: m.pendingRewind, err: tc.failure})
			}
			m = press(t, m, "e")
			files, err := os.ReadDir(m.exportDir)
			if err != nil || len(files) != 0 {
				t.Errorf("unsafe export %v, err %v", files, err)
			}
			if !strings.Contains(m.View(), tc.notice) {
				t.Errorf("missing %q", tc.notice)
			}
			if tc.failure != nil {
				m, load = update(t, m, keyMsg("left"))
			}
			m, _ = update(t, m, load())
			m = press(t, m, "e")
			if !strings.Contains(m.status, "exported 0 packet") || strings.Contains(m.View(), tc.notice) {
				t.Fatalf("export did not recover: %s", m.View())
			}
		})
	}
}

// TestExportAvailableWithoutHistoryRead checks live and memory-only views independently.
func TestExportAvailableWithoutHistoryRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		rewind bool
	}{
		{"live with archive", false}, {"rewind without archive", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("eth0", newFakeSource())
			if tc.rewind {
				m, _ = update(t, m, keyMsg("left"))
			} else {
				m.archiveReader = store.NewArchiveReader(t.TempDir())
			}
			if reason := m.exportBlockReason(); reason != "" {
				t.Fatal(reason)
			}
		})
	}
}

// TestRewindExportBurst verifies repeated requests cannot export before the matching read.
func TestRewindExportBurst(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	m.SetExportDir(t.TempDir())
	m = press(t, m, "e")
	if !strings.Contains(m.View(), "exported 0 packet") {
		t.Fatal("initial export missing")
	}
	m.SetExportDir(t.TempDir())
	m, stale := update(t, m, keyMsg("left"))
	m, load := update(t, m, keyMsg("left"))
	p := samplePacket(1)
	p.Time = m.timeline.at
	p.Raw = []byte("archived frame")
	if err := m.archive.Write(p); err != nil {
		t.Fatal(err)
	}
	m, _ = update(t, m, stale())
	for range ringCapacity {
		m = press(t, m, "e")
	}
	if strings.Contains(m.View(), "exported ") || !strings.Contains(m.View(), "loading history") {
		t.Fatal("blocked retry retained stale confirmation or lost loading notice")
	}
	m, _ = update(t, m, load())
	m = press(t, m, "e")
	files, err := os.ReadDir(m.exportDir)
	if err != nil || len(files) != 1 || !strings.Contains(m.status, "exported 1 packet") {
		t.Fatalf("files %d, err %v, status %q", len(files), err, m.status)
	}
}

// TestQuitArchive verifies one copy of every accepted packet across all keyboard exits.
func TestQuitArchive(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		keys  []string
		count int
	}{
		{"short live capture", []string{"q"}, 3},
		{"filter editor interrupt", []string{"/", "ctrl+c"}, 1},
		{"picker quit", []string{"i", "q"}, 2},
		{"ring overflow and repeated quit", []string{"q", "q"}, ringCapacity + 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			source := m.source.(*fakeSource)
			m.SetInterfaces([]capture.Interface{{Name: "eth0"}, {Name: "lo"}}, func(string) (capture.Source, error) { return newFakeSource(), nil }, "eth0")
			base := time.Unix(1700000000, 0)
			for i := range tc.count {
				p := samplePacket(i)
				p.Time = base.Add(time.Duration(i) * time.Millisecond)
				p.Raw = []byte(p.Time.String())
				m, _ = update(t, m, packetMsg(p))
			}
			var cmd tea.Cmd
			for _, key := range tc.keys {
				m, cmd = update(t, m, keyMsg(key))
			}
			if cmd == nil {
				t.Fatal("no quit command")
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Fatal("expected quit")
			}
			if !source.closed {
				t.Error("source still open")
			}
			got, err := m.archiveReader.Range(base, base.Add(time.Hour))
			if err != nil || len(got) != tc.count {
				t.Fatalf("got %d packets, want %d: %v", len(got), tc.count, err)
			}
			for i, p := range got {
				want := base.Add(time.Duration(i) * time.Millisecond)
				if !p.Time.Equal(want) || string(p.Raw) != want.String() {
					t.Fatalf("packet %d differs: %v", i, p)
				}
			}
		})
	}
}

// TestQuitArchiveFailure simulates a vanished destination while recent packets remain buffered.
func TestQuitArchiveFailure(t *testing.T) {
	t.Parallel()
	m, dir := newArchivedModel(t)
	m, _ = update(t, m, packetMsg(samplePacket(1)))
	if err := os.Rename(dir, dir+"-offline"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(dir+"-offline", dir); err != nil {
			t.Error(err)
		}
	}()
	m, _ = update(t, m, keyMsg("q"))
	if !errors.Is(m.err, os.ErrNotExist) || !errors.Is(m.ShutdownError(), os.ErrNotExist) {
		t.Fatalf("missing archive failure: %v", m.err)
	}
}

// TestQuitArchiveLoad verifies sustained eviction followed by a bounded full-ring flush.
func TestQuitArchiveLoad(t *testing.T) {
	t.Parallel()
	const frames = 5 * ringCapacity
	const budget = 10 * time.Second
	m, _ := newArchivedModel(t)
	base := time.Unix(1700000000, 0)
	start := time.Now()
	for i := range frames {
		p := samplePacket(i)
		p.Time = base.Add(time.Duration(i) * time.Millisecond)
		p.Raw = []byte("synthetic frame")
		m, _ = update(t, m, packetMsg(p))
		if m.err != nil {
			t.Fatal(m.err)
		}
	}
	m, _ = update(t, m, keyMsg("ctrl+c"))
	if err := m.ShutdownError(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > budget {
		t.Fatalf("%d frames took %v, budget %v", frames, elapsed, budget)
	}
	got, err := m.archiveReader.Range(base, base.Add(time.Hour))
	if err != nil || len(got) != frames {
		t.Fatalf("saved %d of %d frames: %v", len(got), frames, err)
	}
}

// TestQuitIgnoresLatePackets verifies detached source messages cannot repopulate a flushed ring.
func TestQuitIgnoresLatePackets(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	source := m.source
	m, _ = update(t, m, keyMsg("q"))
	m, cmd := update(t, m, fromSourceMsg{source: source, msg: packetMsg(samplePacket(1))})
	if m.ring.Len() != 0 || cmd != nil {
		t.Fatal("processed a late packet after quit")
	}
}

// TestMetadataOnlyExport prevents silent partial files when a rewind mixes live and redacted frames.
func TestMetadataOnlyExport(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	m.SetExportDir(t.TempDir())
	m, load := update(t, m, keyMsg("left"))
	m, _ = update(t, m, load())
	live := samplePacket(1)
	live.Raw = []byte("frame")
	m.setRows([]store.Packet{live, {MetadataOnly: true}})
	m = press(t, m, "e")
	entries, err := os.ReadDir(m.exportDir)
	if err != nil || len(entries) != 0 || !strings.Contains(m.View(), "metadata-only") {
		t.Fatalf("mixed history export created %d files, err %v, reason %q", len(entries), err, m.exportBlockReason())
	}
	m.setRows([]store.Packet{live})
	m = press(t, m, "e")
	if !strings.Contains(m.status, "exported 1 packet") {
		t.Fatalf("export after filtering: %s, %v", m.status, m.err)
	}
}

// TestMetadataShutdown checks both queued evictions and the final ring flush after an archive fault.
func TestMetadataShutdown(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := store.NewArchive(store.ArchiveOptions{Dir: dir, MetadataOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	reader := store.NewArchiveReader(dir)
	source := newFakeSource()
	const count = ringCapacity + 128
	source.packets = make(chan store.Packet, count)
	m := NewModelWithSource("eth0", source)
	m.EnableArchive(a, reader)
	start := time.Unix(1700000000, 0)
	invalid := samplePacket(0)
	invalid.Time = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	invalid.Raw = []byte("secret")
	if err := a.Write(invalid); err == nil {
		t.Fatal("expected invalid timestamp to fail")
	}
	for i := range count {
		p := samplePacket(i)
		p.Time = start.Add(time.Duration(i) * time.Microsecond)
		p.Raw = []byte("secret")
		p.Summary = "sensitive text"
		source.packets <- p
	}
	m, _ = update(t, m, keyMsg("q"))
	if err := m.ShutdownError(); err != nil {
		t.Fatal(err)
	}
	got, err := reader.Range(start, start.Add(time.Second))
	if err != nil || len(got) != count {
		t.Fatalf("recovered %d packets, err %v", len(got), err)
	}
	for i, p := range got {
		if !p.MetadataOnly || len(p.Raw) != 0 || p.Summary != "" {
			t.Fatalf("record %d retained payload", i)
		}
	}
}

// TestRewindTimestampTies keeps archived packets first when the ring shares their timestamp.
func TestRewindTimestampTies(t *testing.T) {
	t.Parallel()
	m := NewModelWithSource("test", nil)
	at := time.Unix(1700000000, 0)
	m.timeline = timelineState{active: true, at: at}
	m.rewindArchiveAt = at
	m.rewindArchive = []store.Packet{{Time: at, Length: 1}, {Time: at, Length: 2}}
	m.ring.Add(store.Packet{Time: at, Length: 3})
	got := m.packetsForDisplay()
	if len(got) != 3 {
		t.Fatal(len(got))
	}
	for i, p := range got {
		if p.Length != i+1 {
			t.Fatalf("position %d got frame %d", i, p.Length)
		}
	}
}

// TestBinaryRewindRecovery blocks incomplete exports and restores them after the segment is repaired.
func TestBinaryRewindRecovery(t *testing.T) {
	t.Parallel()
	m, dir := archivedModelWithFormat(t, true)
	at := time.Unix(1700000000, 0).UTC()
	frame := samplePacket(1)
	frame.Time = at
	frame.Raw = []byte("first")
	if err := m.archive.Write(frame); err != nil {
		t.Fatal(err)
	}
	frame.Raw = []byte("second")
	if err := m.archive.Write(frame); err != nil {
		t.Fatal(err)
	}
	if err := m.archive.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || filepath.Ext(entries[0].Name()) != ".tv1" {
		t.Fatalf("segments %v: %v", entries, err)
	}
	path := filepath.Join(dir, entries[0].Name())
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m.timeline = timelineState{active: true, at: at}
	output := t.TempDir()
	m.SetExportDir(output)
	prior := m.rewindMoved()()
	load := func(t *testing.T) Model {
		t.Helper()
		cmd := m.rewindMoved()
		latest := cmd()
		view, _ := update(t, m, latest)
		view, _ = update(t, view, prior)
		prior = latest
		view = press(t, view, "e")
		return view
	}
	run := chaos.Builder{
		Name: "damaged binary tail",
		Faults: []chaos.Fault{{
			Inject: func() {
				if err := os.Truncate(path, int64(len(data)-1)); err != nil {
					t.Fatal(err)
				}
			},
			Remediate: func() {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			},
		}},
		During: []func(*testing.T){func(t *testing.T) {
			view := load(t)
			if view.displayed.count() != 1 || string(view.displayed.at(0).Raw) != "first" || !strings.Contains(view.View(), "corrupt archive") || view.exportBlockReason() == "" {
				t.Fatal(view.View())
			}
			if files, err := os.ReadDir(output); err != nil || len(files) != 0 {
				t.Fatalf("unexpected export %v: %v", files, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			view := load(t)
			if view.displayed.count() != 2 || string(view.displayed.at(1).Raw) != "second" || view.exportBlockReason() != "" || view.err != nil {
				t.Fatal(view.View())
			}
			if files, err := os.ReadDir(output); err != nil || len(files) != 1 {
				t.Fatalf("expected export %v: %v", files, err)
			}
		}},
	}.Build()
	run(t)
}

// TestQuitPartialBatch verifies invalid records do not discard the remainder of the final ring.
func TestQuitPartialBatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, tc.binary)
			base := time.Unix(1700000000, 0)
			const damaged = ringCapacity / 2
			for i := range ringCapacity {
				frame := samplePacket(i)
				frame.Time = base.Add(time.Duration(i) * time.Millisecond)
				if i == damaged {
					frame.Time = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
				}
				m.ring.Add(frame)
			}
			m, _ = update(t, m, keyMsg("q"))
			got, err := m.archiveReader.Range(base, base.Add(time.Second))
			if err != nil || len(got) != ringCapacity-1 {
				t.Fatalf("retained %d valid frames, read error %v, shutdown %v", len(got), err, m.ShutdownError())
			}
			for i, p := range got {
				index := i
				if i >= damaged {
					index++
				}
				if !p.Time.Equal(base.Add(time.Duration(index) * time.Millisecond)) {
					t.Fatalf("incorrect order at %d", i)
				}
			}
			if err := m.ShutdownError(); err == nil || !strings.Contains(err.Error(), "1 of 1000 buffered packets failed") {
				t.Fatalf("missing failure count: %v", err)
			}
		})
	}
}

// TestRewindRevisitedWindow delivers the first read before and after its replacement.
func TestRewindRevisitedWindow(t *testing.T) {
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
			m, first := update(t, m, keyMsg("left"))
			stale := first().(archiveWindowMsg)
			p := samplePacket(1)
			p.Time = m.timeline.at
			if err := m.archive.Write(p); err != nil {
				t.Fatal(err)
			}
			m, _ = update(t, m, keyMsg("left"))
			m, current := update(t, m, keyMsg("right"))
			m, _ = update(t, m, stale)
			if !strings.Contains(m.exportBlockReason(), "loading history") {
				t.Fatal("old read unlocked pending export")
			}
			latest := current().(archiveWindowMsg)
			m, _ = update(t, m, latest)
			stale.err = errors.New("late disk failure")
			m, _ = update(t, m, stale)
			if m.err != nil || len(m.rewindArchive) != 1 || m.exportBlockReason() != "" {
				t.Fatal("late read replaced current window")
			}
			latest.err = stale.err
			m, _ = update(t, m, latest)
			if m.err != nil {
				t.Fatal("duplicate result accepted")
			}
		})
	}
}

// TestRewindUnrequestedResult rejects unsolicited replies even before the first read.
func TestRewindUnrequestedResult(t *testing.T) {
	t.Parallel()
	m, _ := newArchivedModel(t)
	m, _ = update(t, m, archiveWindowMsg{err: errors.New("unsolicited")})
	if m.err != nil {
		t.Fatal(m.err)
	}
}

// TestRewindRevisitLoad checks that repeated navigation never admits a delayed read.
func TestRewindRevisitLoad(t *testing.T) {
	t.Parallel()
	const visits = 1000
	const budget = 10 * time.Second
	m, _ := newArchivedModel(t)
	m, first := update(t, m, keyMsg("left"))
	stale := first()
	start := time.Now()
	var latest tea.Cmd
	for range visits {
		m, _ = update(t, m, keyMsg("left"))
		m, latest = update(t, m, keyMsg("right"))
		m, _ = update(t, m, stale)
		if !m.rewindArchiveAt.IsZero() {
			t.Fatal("unexpected archive result")
		}
	}
	m, _ = update(t, m, latest())
	if !m.rewindArchiveAt.Equal(m.timeline.at) || m.err != nil {
		t.Fatal("current window unavailable")
	}
	if elapsed := time.Since(start); elapsed > budget {
		t.Fatalf("%d revisits took %v", visits, elapsed)
	}
}

// TestSnapshotViewport checks lazy formatting across navigation, resizing and selection.
func TestSnapshotViewport(t *testing.T) {
	t.Parallel()
	m := NewModelWithSource("eth0", nil)
	frames := make([]store.Packet, 200)
	for i := range frames {
		frames[i] = samplePacket(i)
	}
	m.timeline = timelineState{active: true, at: frames[0].Time}
	m.pendingRewind = &m.timeline.at
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 20})
	m, _ = update(t, m, archiveWindowMsg{request: m.pendingRewind, snapshot: true, pkts: frames})
	height := m.table.Height()
	rows := m.table.Rows()
	if rows[height-1] == nil || rows[height] != nil {
		t.Fatal("initial rows exceed or miss the viewport")
	}
	first := &rows[0][0]
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	if rows[height] == nil || first != &rows[0][0] {
		t.Fatal("resize failed to extend and reuse formatted rows")
	}
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	last := len(frames) - 1
	start := last - m.table.Height()
	if rows[start-1] != nil || rows[start] == nil || !strings.Contains(m.View(), "10.0.0.1:1199") {
		t.Fatal("end did not render the final viewport")
	}
	m, _ = update(t, m, keyMsg("enter"))
	if m.selected.SrcPort != frames[last].SrcPort {
		t.Fatal("selected the wrong packet")
	}
}

// TestSnapshotLine verifies each direction prepares the newly exposed row and no farther.
func TestSnapshotLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		fromEnd bool
	}{{"down", false}, {"up", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("eth0", nil)
			frames := make([]store.Packet, 200)
			for i := range frames {
				frames[i] = samplePacket(i)
			}
			m.timeline = timelineState{active: true, at: frames[0].Time}
			m.pendingRewind = &m.timeline.at
			m, _ = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 20})
			m, _ = update(t, m, archiveWindowMsg{request: m.pendingRewind, snapshot: true, pkts: frames})
			h := m.table.Height()
			want, edge, spare := 1, h, h+1
			if tc.fromEnd {
				m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEnd})
				want = len(frames) - 2
				edge, spare = want-h, want-h-1
			}
			m, _ = update(t, m, keyMsg(tc.name))
			rows := m.table.Rows()
			if m.table.Cursor() != want || rows[edge] == nil || rows[spare] != nil {
				t.Fatalf("cursor %d, edge %d=%v spare %d=%v", m.table.Cursor(), edge, rows[edge], spare, rows[spare])
			}
			m, _ = update(t, m, keyMsg("enter"))
			if m.selected.SrcPort != frames[want].SrcPort {
				t.Fatal("wrong selection")
			}
		})
	}
}

// TestExportRetry verifies that a failed destination clears only the previous confirmation.
func TestExportRetry(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		prior bool
	}{
		{"previous export", true}, {"unrelated notice", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			m := NewModelWithSource("eth0", newFakeSource())
			m.SetExportDir(dir)
			const notice = "archive unavailable"
			m = press(t, m, "e")
			if !strings.Contains(m.View(), "exported 0 packet") {
				t.Fatal("missing first confirmation")
			}
			if !tc.prior {
				m.SetStatus(notice)
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject:    func() { m.SetExportDir(filepath.Join(dir, "missing")) },
				Remediate: func() { m.SetExportDir(t.TempDir()) },
			}},
				During: []func(*testing.T){func(t *testing.T) {
					m = press(t, m, "e")
					if m.err == nil || strings.Contains(m.View(), "exported ") || strings.Contains(m.View(), notice) == tc.prior {
						t.Errorf("failed retry: %s", m.View())
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					m = press(t, m, "e")
					if m.err != nil || !strings.Contains(m.View(), "exported 0 packet") || !strings.Contains(m.View(), m.exportDir) {
						t.Errorf("recovery: %s", m.View())
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// TestSnapshotWindow checks that table work stays bounded while navigation spans the full selection.
func TestSnapshotWindow(t *testing.T) {
	t.Parallel()
	const count = 2048
	for _, tc := range []struct {
		name    string
		reverse bool
	}{
		{"forward", false},
		{"reverse", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("eth0", nil)
			frames := make([]store.Packet, count)
			for i := range frames {
				frames[i] = samplePacket(i)
			}
			m.timeline = timelineState{active: true, at: frames[0].Time}
			m.pendingRewind = &m.timeline.at
			m, _ = update(t, m, archiveWindowMsg{request: m.pendingRewind, snapshot: true, pkts: frames})
			if rows := len(m.table.Rows()); rows > offlinePageSize {
				t.Fatalf("table allocated %d rows for a single viewport", rows)
			}
			from, step, move := 0, 1, "f"
			if tc.reverse {
				m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEnd})
				from, step, move = count-1, -1, "b"
			}
			const moves = 20
			for i := 1; i <= moves; i++ {
				m, _ = update(t, m, keyMsg(move))
				want := frames[from+step*i*m.table.Height()].SrcPort
				if !strings.Contains(m.View(), fmt.Sprintf("10.0.0.1:%d", want)) {
					t.Fatalf("cursor packet %d hidden after move %d", want, i)
				}
				detail, _ := update(t, m, keyMsg("enter"))
				if detail.selected.SrcPort != want || !strings.Contains(m.View(), "2048 packets shown") {
					t.Fatalf("move %d selected %d want %d", i, detail.selected.SrcPort, want)
				}
			}
			position := from + step*moves*m.table.Height()
			m, _ = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 150})
			if got := len(m.table.Rows()); got != 6*m.table.Height() {
				t.Fatalf("resize allocated %d rows", got)
			}
			if !strings.Contains(m.View(), fmt.Sprintf("10.0.0.1:%d", frames[position].SrcPort)) {
				t.Fatalf("cursor packet hidden after resize")
			}
			for i := 1; i <= 3; i++ {
				m, _ = update(t, m, keyMsg(move))
				want := frames[position+step*i*m.table.Height()].SrcPort
				detail, _ := update(t, m, keyMsg("enter"))
				if detail.selected.SrcPort != want {
					t.Fatalf("large move %d selected %d want %d", i, detail.selected.SrcPort, want)
				}
			}
			m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyHome})
			detail, _ := update(t, m, keyMsg("enter"))
			if detail.selected.SrcPort != frames[0].SrcPort {
				t.Fatal("home missed first packet")
			}

		})
	}
}

// TestSnapshotMargins verifies exact recentering boundaries and reuse at both file edges.
func TestSnapshotMargins(t *testing.T) {
	t.Parallel()
	const size = offlinePageSize
	const count = 4 * size
	fixture := newTable()
	margin := 2 * fixture.Height()
	for _, tc := range []struct {
		name          string
		start, cursor int
		shift         bool
	}{
		{"first window", 0, 0, false},
		{"last window", count - size, size - 1, false},
		{"one before left margin", size, margin - 1, true},
		{"left margin", size, margin, false},
		{"one before right margin", size, size - margin - 1, false},
		{"right margin", size, size - margin, true},
		{"one before last window", count - size - 1, size - 1, true},
		{"one after first window", 1, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("fixture", nil)
			m.displayed = packetSelection{packets: make([]store.Packet, count)}
			m.placeSnapshot(tc.start + size/2)
			m.table.SetCursor(tc.cursor)
			before := m.table.Rows()
			m.shiftSnapshot(keyMsg("down"))
			if shifted := &before[0] != &m.table.Rows()[0]; shifted != tc.shift || m.snapshotStart+m.table.Cursor() != tc.start+tc.cursor {
				t.Fatalf("shifted %t start %d cursor %d height %d", shifted, m.snapshotStart, m.table.Cursor(), m.table.Height())
			}
		})
	}
}

// TestSnapshotSelection checks absolute selection after refresh and export beyond the table window.
func TestSnapshotSelection(t *testing.T) {
	t.Parallel()
	const count = 2048
	m := NewModelWithSource("fixture", nil)
	m.timeline.active = true
	m.snapshot = true
	frames := make([]store.Packet, count)
	for i := range frames {
		frames[i] = samplePacket(i)
		frames[i].Raw = []byte{byte(i)}
		if i%2 == 0 {
			frames[i].DstPort = 80
		}
	}
	query, err := filter.ParseExpression("dport=443")
	if err != nil {
		t.Fatal(err)
	}
	m.filterBar.apply(query)
	m.setRows(frames)
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	m.setRows(frames)
	detail, _ := update(t, m, keyMsg("enter"))
	if detail.selected.SrcPort != frames[count-1].SrcPort {
		t.Fatalf("refresh selected %d", detail.selected.SrcPort)
	}
	dir := t.TempDir()
	m.SetExportDir(dir)
	m = press(t, m, "e")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("export: %v %v", err, m.err)
	}
	file, err := capture.OpenOffline(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	if file.Len() != count/2 {
		t.Fatalf("exported %d", file.Len())
	}
	for i := range file.Len() {
		p, err := file.Packet(i)
		if err != nil || len(p.Raw) != 1 || p.Raw[0] != byte(2*i+1) {
			t.Fatalf("record %d: %v", i, err)
		}
	}
}

// TestSnapshotRowLayout compares cached snapshot text to the live table across resizes.
func TestSnapshotRowLayout(t *testing.T) {
	t.Parallel()
	for _, width := range []int{82, 120, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			t.Parallel()
			frames := []store.Packet{samplePacket(0), samplePacket(1)}
			frames[1].SrcIP = netip.MustParseAddr("2001:db8:1234:5678:9abc:def0:1234:5678")
			frames[1].Length = 12345678
			frames = append(frames, samplePacket(2))
			frames[2].Proto = "界"
			m := NewModelWithSource("eth0", nil)
			m.timeline = timelineState{active: true, at: frames[0].Time}
			m.snapshot = true
			m.rewindArchiveAt = m.timeline.at
			m.setRows(frames)
			if len(m.table.Rows()[0]) != 1 {
				t.Fatal("snapshot reformats individual cells on every move")
			}
			m, _ = update(t, m, keyMsg("down"))
			for _, w := range []int{width, 82} {
				size := tea.WindowSizeMsg{Width: w, Height: 30}
				m, _ = update(t, m, size)
				live := NewModelWithSource("eth0", nil)
				live, _ = update(t, live, size)
				live.setRows(frames)
				live.table.SetCursor(1)
				if got, want := m.table.View(), live.table.View(); got != want {
					t.Fatalf("width %d: got %q want %q", w, got, want)
				}
			}
			m.snapshot = false
			m.setRows(frames)
			if len(m.table.Rows()[0]) != len(tableColumns(minAddrWidth)) || !strings.Contains(m.table.View(), "10.0.0.1") {
				t.Fatal("live columns not restored")
			}
		})
	}
}

// TestSnapshotPlainFields checks the fast path independently of the equivalent formatted output.
func TestSnapshotPlainFields(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, stamp string
		want        bool
	}{
		{"short", "untimed", true},
		{"exact millisecond", "12:34:56.789", true},
		{"needs truncation", "12:34:56.7890", false},
		{"wide glyph", "界", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			row := packetRow(samplePacket(0))
			row[0] = tc.stamp
			if got := fitsSnapshotLine(tableColumns(minAddrWidth), row); got != tc.want {
				t.Fatalf("plain formatting for %q: %v", tc.stamp, got)
			}
		})
	}
}
