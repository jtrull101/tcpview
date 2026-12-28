// Package ui implements tcpview's terminal UI with Bubble Tea. It reads
// from a capture.Source and store.Ring but never decides capture engine
// details itself - local vs. remote is resolved by whatever constructs the
// Model, so the UI code is identical either way.
package ui

import (
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
)

type viewState int

const (
	viewPickInterface viewState = iota
	viewLiveTail
	viewDetail
	viewHelp
	viewDashboard
	viewFinishingExport
)

const ringCapacity = 1000

// SourceOpener lazily opens a capture.Source for the interface the user
// picked. Kept as a function (rather than opening eagerly for every listed
// interface) so capture only actually starts once the user makes a choice.
type SourceOpener func(ifaceName string) (capture.Source, error)

// Model is tcpview's root Bubble Tea model.
type Model struct {
	dropStatus   string
	streamStatus string
	opens        *openGroup
	firstFrame   tea.Cmd
	state        viewState
	ifaces       []capture.Interface
	cursor       int

	label                  string // interface name, or a remote host label
	host                   string // remote host being captured on, "" for local capture
	open                   SourceOpener
	source                 capture.Source
	ring                   *store.Ring
	pipeline               *capture.Pipeline
	progress               capture.Progress
	received, sourceErrors uint64
	stopped                bool
	finishSwitch           func() error
	snapshot               bool
	table                  table.Model
	dirty                  bool // true when the ring or the active filter changed since the last table rebuild

	// openGen counts interface opens requested via the picker or tab
	// switching. Each openSource result carries the gen it was requested
	// under, so a slow open that's been superseded by a later tab press is
	// closed and dropped instead of replacing the newer source.
	openGen int
	// ticking is true once the tickCmd chain is running; it re-arms itself
	// for the rest of the program, so switching sources must not start a
	// second one.
	ticking bool

	// displayed retains the complete filtered snapshot for export. The table
	// cursor is relative to the first rendered row in that selection.
	displayed     []store.Packet
	snapshotStart int
	selected      store.Packet
	detailTop     int

	// pickerReturn distinguishes the picker shown at startup (nothing to go
	// back to; esc does nothing) from the picker reopened mid-capture with
	// "i" (esc returns to the live view). pickerSaved is the interface
	// capture is actually on while the picker browses, since cursor doubles
	// as the picker's cursor and would otherwise leave the live view
	// pointing at whatever was last highlighted when the user cancels.
	pickerReturn bool
	pickerSaved  int

	offline   offlineBrowser
	filterBar filterBarState
	timeline  timelineState

	status         string // transient informational message (e.g. "exported N packets to ..."), distinct from err
	statusIsExport bool   // A retry supersedes only the last export confirmation.
	exportDir      string // directory export writes land in; "" means the process's cwd
	pendingExport  *exportRequest

	// archive/archiveReader are nil unless EnableArchive was called -
	// archiving to disk is opt-in (main.go wires it from a flag), not a
	// hard dependency of the UI.
	archive       *store.Archive
	archiveReader *store.ArchiveReader
	archiveGaps   *capture.ArchiveGaps
	queueProfile  capture.QueueProfile

	// rewindArchive caches what the archive holds for the current rewind
	// window, loaded off the Update goroutine (see loadArchiveWindow):
	// reading the archive can take a while, and the view redraws every
	// renderInterval. rewindArchiveAt is the timeline.at it was loaded
	// for; any other value means "not loaded (yet)".
	rewindArchive    []store.Packet
	sparePreview     []store.Packet // Cleared scratch for scrubbing during a writer stall.
	rewindPreview    []store.Packet // Fixed in-memory rows for this request, never exported.
	rewindArchiveAt  time.Time
	pendingRewind    *time.Time // Each visit owns a distinct timestamp pointer, even on a return trip.
	rewindReadFailed bool

	shutdownErr   error
	closed        bool
	err           error
	width, height int
}

// Address column widths: wide enough for "255.255.255.255:65535" by
// default, growing with the terminal up to a full bracketed IPv6
// address and port ("[ffff:...:ffff]:65535", 47 chars).
const (
	minAddrWidth = 24
	maxAddrWidth = 47
	// fixedColsWidth is everything but the two address columns: Time,
	// Proto and Len, plus the table's 1-cell padding either side of all
	// five columns.
	fixedColsWidth = 12 + 6 + 6 + 5*2
)

func tableColumns(addrWidth int) []table.Column {
	return []table.Column{
		{Title: "Time", Width: 12},
		{Title: "Proto", Width: 6},
		{Title: "Source", Width: addrWidth},
		{Title: "Destination", Width: addrWidth},
		{Title: "Len", Width: 6},
	}
}

// addrWidthFor splits whatever terminal width the fixed columns leave
// between Source and Destination, within [minAddrWidth, maxAddrWidth].
func addrWidthFor(termWidth int) int {
	return min(max((termWidth-fixedColsWidth)/2, minAddrWidth), maxAddrWidth)
}

func newTable() table.Model {
	return table.New(table.WithColumns(tableColumns(minAddrWidth)), table.WithFocused(true), table.WithHeight(20))
}

// NewModel starts in the interface-picker view; capture begins once the
// user selects one, via open.
func NewModel(ifaces []capture.Interface, open SourceOpener) Model {
	return Model{
		archiveGaps: new(capture.ArchiveGaps),
		opens:       newOpenGroup(),
		state:       viewPickInterface,
		ifaces:      ifaces,
		open:        open,
		ring:        store.NewRing(ringCapacity, 0),
		table:       newTable(),
		filterBar:   newFilterBarState(),
	}
}

// NewModelWithSource skips the picker and starts live-tailing an
// already-open source immediately - used for remote capture, where there's
// no local interface list to choose from (and so no tab switching).
func NewModelWithSource(label string, source capture.Source) Model {
	m := Model{
		archiveGaps: new(capture.ArchiveGaps),
		opens:       newOpenGroup(),
		state:       viewLiveTail,
		label:       label,
		source:      source,
		firstFrame:  sync.OnceValue(waitForPacket(source)),
		ticking:     source != nil, // Init starts the tick chain
		ring:        store.NewRing(ringCapacity, 0),
		table:       newTable(),
		filterBar:   newFilterBarState(),
	}
	m.refreshProgress()
	return m
}

// SetRemoteHost marks the model as capturing on host over SSH: interface
// labels become "host (iface)" and the picker says which host it's
// listing. Call before Init/the first Update.
func (m *Model) SetRemoteHost(host string) {
	m.host = host
}

// SetInterfaces enables tab/shift+tab switching for a model built with
// NewModelWithSource (remote capture started on an interface given up
// front), positioning the cursor on current. If current isn't in ifaces
// (e.g. the remote's tcpdump -D omitted it) it's added at the front, so
// cycling can always get back to it.
func (m *Model) SetInterfaces(ifaces []capture.Interface, open SourceOpener, current string) {
	idx := -1
	for i, iface := range ifaces {
		if iface.Name == current {
			idx = i
			break
		}
	}
	if idx < 0 {
		ifaces = append([]capture.Interface{{Name: current}}, ifaces...)
		idx = 0
	}
	m.ifaces = ifaces
	m.open = open
	m.cursor = idx
}

// ifaceLabel is what the header shows for capturing on iface.
func (m Model) ifaceLabel(iface string) string {
	if m.host == "" {
		return iface
	}
	return fmt.Sprintf("%s (%s)", m.host, iface)
}

// EnableArchive wires a bounded on-disk archive into the model: packets
// evicted from the in-memory ring get written to it instead of discarded,
// and rewind queries fall back to reading it for anything older than what
// the ring still holds. Optional - a Model with no archive just can't
// rewind past the ring's retention window.
func (m *Model) EnableArchive(a *store.Archive, r *store.ArchiveReader) {
	m.archive = a
	m.archiveReader = r
}

// EnableArchiveBuffering selects the larger bounded queue before starting a live pipeline.
func (m *Model) EnableArchiveBuffering() { m.queueProfile = capture.BufferedQueue }

// SetStatus sets the transient informational line shown under the live
// view, e.g. for main to explain why something at startup was degraded.
func (m *Model) SetStatus(status string) {
	m.status = status
	m.statusIsExport = false
}

// SetExportDir sets the directory pcap exports (the "e" key) are written
// into. Defaults to the process's current working directory if never
// called.
func (m *Model) SetExportDir(dir string) {
	m.exportDir = dir
}

// exportBlockReason explains why the current view cannot be exported in full.
func (m Model) exportBlockReason() string {
	if !m.timeline.active || m.archiveReader == nil {
		return ""
	}
	if !m.rewindArchiveAt.Equal(m.timeline.at) {
		return "loading history, export unavailable"
	}
	from, to := m.timeline.window()
	if m.rewindReadFailed || m.archiveGaps.Overlaps(from, to) {
		return "incomplete history, export unavailable"
	}
	for _, packet := range m.displayed {
		if packet.MetadataOnly {
			return "metadata-only history, export unavailable"
		}
	}
	return ""
}

// exportCurrentView starts one export of the selection visible at the keypress.
func (m *Model) exportCurrentView() tea.Cmd {
	if m.pendingExport != nil {
		return nil
	}
	if m.statusIsExport {
		m.SetStatus("")
	}
	if m.exportBlockReason() != "" {
		return nil
	}
	name := fmt.Sprintf("tcpview-export-%d.pcapng", time.Now().UnixNano())
	path := filepath.Join(m.exportDir, name)
	m.err = nil
	if m.offline.file != nil {
		m.pendingExport = newOfflineExport(path, m.offline.file, m.offline.matches)
	} else {
		m.pendingExport = newLiveExport(path, m.displayed)
	}
	return m.pendingExport.run
}

// reportExport preserves any new read error that arose while a successful export was in flight.
func (m *Model) reportExport(path string, res export.Result, err error) {
	if err != nil {
		m.err = err
		return
	}
	m.statusIsExport = true
	m.status = fmt.Sprintf("exported %d packet(s) to %s", res.Packets, path)
	if res.LinkTypes > 1 {
		m.status += fmt.Sprintf(" (mixes %d link types: opens in Wireshark, not tcpdump)", res.LinkTypes)
	}
}

func (m Model) Init() tea.Cmd {
	if m.state == viewLiveTail && m.source != nil {
		return tea.Batch(m.firstFrame, waitForSourceErr(m.source), tickCmd())
	}
	return nil
}

// --- messages bridging capture.Source's channels into Bubble Tea's
// message-driven Update loop ---

type packetMsg store.Packet
type packetsClosedMsg struct{}
type sourceErrMsg struct{ err error }
type sourceOpenedMsg struct {
	prior  error
	source capture.Source
	gen    int
}
type openErrMsg struct {
	prior error
	err   error
	gen   int
}

// archiveWindowMsg carries the archive's contents for the rewind window
// around the requested time, read in the background by loadArchiveWindow.
type archiveWindowMsg struct {
	snapshot bool
	request  *time.Time
	pkts     []store.Packet
	err      error
}

// loadArchiveWindow includes packets waiting for disk when ingestion is running.
func loadArchiveWindow(r *store.ArchiveReader, pipeline *capture.Pipeline, request *time.Time, from, to time.Time) tea.Cmd {
	return func() tea.Msg {
		if pipeline != nil {
			pkts, err := pipeline.Window(r, from, to)
			sort.SliceStable(pkts, func(i, j int) bool { return pkts[i].Time.Before(pkts[j].Time) })
			return archiveWindowMsg{request: request, pkts: pkts, err: err, snapshot: true}
		}
		pkts, err := r.Range(from, to)
		return archiveWindowMsg{request: request, pkts: pkts, err: err}
	}
}

// rewindMoved redraws after the rewind point changed, and starts loading
// the archive's part of the new window if it isn't cached already. Until
// that arrives the view includes buffered frames still waiting for storage.
func (m *Model) rewindMoved() tea.Cmd {
	m.pendingRewind = nil
	if m.rewindPreview != nil {
		clear(m.rewindPreview)
		m.sparePreview = m.rewindPreview[:0]
		m.rewindPreview = nil
	}
	if !m.timeline.active {
		m.rewindArchive, m.rewindArchiveAt = nil, time.Time{}
	}
	if !m.timeline.active || m.archiveReader == nil || m.rewindArchiveAt.Equal(m.timeline.at) {
		m.refreshRows()
		return nil
	}
	from, to := m.timeline.window()
	at := m.timeline.at
	m.pendingRewind = &at
	if m.pipeline != nil {
		m.rewindPreview = m.pipeline.Preview(m.sparePreview, from, to)
		m.sparePreview = nil
	}
	m.refreshRows()
	return loadArchiveWindow(m.archiveReader, m.pipeline, m.pendingRewind, from, to)
}

// fromSourceMsg tags a message read off one specific source's channels.
// After a tab switch the old source's pending waitForPacket/
// waitForSourceErr reads still complete (with a last packet, or the
// close), and without the tag they'd be indistinguishable from the new
// source's - leaking old-interface packets into the new view and arming a
// duplicate reader on the new source.
type fromSourceMsg struct {
	source capture.Source
	msg    tea.Msg
}

// tickMsg drives the table redraw on a fixed cadence (see renderInterval)
// instead of on every packetMsg - rebuilding and restyling a 1000-row table
// on every single incoming packet doesn't scale to realistic capture rates
// (measured: ~50k rebuilds/sec is actually the ~10ms-per-rebuild regime,
// i.e. rebuilding per-packet caps the whole UI at ~100 packets/sec). No
// human needs more than renderInterval's worth of redraw rate anyway.
type tickMsg time.Time

const renderInterval = 100 * time.Millisecond

func tickCmd() tea.Cmd {
	return tea.Tick(renderInterval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func waitForPacket(source capture.Source) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-source.Packets()
		if !ok {
			return fromSourceMsg{source: source, msg: packetsClosedMsg{}}
		}
		return fromSourceMsg{source: source, msg: packetMsg(p)}
	}
}

func waitForSourceErr(source capture.Source) tea.Cmd {
	return func() tea.Msg {
		err, ok := <-source.Errors()
		if !ok {
			return nil
		}
		return fromSourceMsg{source: source, msg: sourceErrMsg{err: err}}
	}
}

// openGroup owns successful results until Update accepts them or the UI quits.
type openGroup struct {
	mu      sync.Mutex
	pending map[int]capture.Source
}

// newOpenGroup gives each model its own pending handles.
func newOpenGroup() *openGroup { return &openGroup{pending: make(map[int]capture.Source)} }

// stop retires pending opens without holding the lock across blocking closes.
func (g *openGroup) stop() error {
	g.mu.Lock()
	pending := g.pending
	g.pending = nil
	g.mu.Unlock()
	var err error
	for _, src := range pending {
		err = errors.Join(err, src.Close())
	}
	return err
}

// claim transfers ownership to the UI unless shutdown already took it.
func (g *openGroup) claim(gen int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pending, gen)
	return g.pending != nil
}

// openSource checks for shutdown on both sides of the blocking open.
func (g *openGroup) openSource(open SourceOpener, iface string, gen int, finish func() error) tea.Cmd {
	return func() tea.Msg {
		var prior error
		if finish != nil {
			prior = finish()
		}
		g.mu.Lock()
		stopped := g.pending == nil
		g.mu.Unlock()
		if stopped {
			return nil
		}
		src, err := open(iface)
		if err != nil {
			return openErrMsg{err: err, gen: gen, prior: prior}
		}
		g.mu.Lock()
		if g.pending == nil {
			g.mu.Unlock()
			return closeSource(src)()
		}
		g.pending[gen] = src
		g.mu.Unlock()
		return sourceOpenedMsg{source: src, gen: gen, prior: prior}
	}
}

// closeSource closes src off the Update goroutine: closing a libpcap
// handle can block until its in-flight read times out, which would
// otherwise freeze the UI on every tab press.
func closeSource(src capture.Source) tea.Cmd {
	return func() tea.Msg {
		_ = src.Close()
		return nil
	}
}

// canSwitchInterface reports whether tab/shift+tab can move capture to
// another interface: that needs an interface list and an opener (remote
// capture started without SetInterfaces has neither), and somewhere else
// to go.
func (m Model) canSwitchInterface() bool {
	return m.open != nil && len(m.ifaces) > 1
}

// openPicker reopens the interface list from the live view ("i"), so
// reaching a specific interface doesn't mean tabbing through every one in
// between - each tab tears down a capture and empties the ring, so
// cycling past four interfaces to reach the fifth throws away four
// captures. Capture keeps running untouched until a choice is made.
func (m *Model) openPicker() {
	if !m.canSwitchInterface() {
		return
	}
	m.pickerReturn = true
	m.pickerSaved = m.cursor
	m.err = nil
	m.state = viewPickInterface
}

// switchInterface moves capture delta positions through the interface
// list, wrapping at either end.
func (m *Model) switchInterface(delta int) tea.Cmd {
	if !m.canSwitchInterface() {
		return nil
	}
	n := len(m.ifaces)
	return m.switchToIndex(((m.cursor+delta)%n + n) % n)
}

// switchToIndex moves capture to ifaces[i], local or remote alike: it
// closes the current source, hands the in-memory ring off to the archive
// (if enabled, so rewind can still reach the previous interface's
// traffic) and starts the view fresh for the new interface. The active
// filter is kept, same as it survives everything else.
func (m *Model) switchToIndex(i int) tea.Cmd {
	if !m.canSwitchInterface() {
		return nil
	}
	m.cursor = i
	name := m.ifaces[m.cursor].Name
	m.label = m.ifaceLabel(m.ifaces[m.cursor].DisplayName())
	m.err = nil
	m.SetStatus(fmt.Sprintf("opening %s...", m.label))

	old := *m
	m.finishSwitch = sync.OnceValue(func() error { return old.drain() })
	finish := m.finishSwitch
	m.source = nil
	m.pipeline = nil
	m.progress = capture.Progress{}
	m.received, m.sourceErrors = 0, 0
	m.dropStatus = ""
	m.streamStatus = ""
	m.stopped = false
	m.ring = store.NewRing(ringCapacity, 0)
	m.timeline.jumpToLive()
	m.rewindMoved()
	m.sparePreview = nil
	m.dirty = false
	m.openGen++
	return m.opens.openSource(m.open, name, m.openGen, finish)
}

// startPipeline binds the current source's ring and optional archive.
func (m *Model) startPipeline() {
	if m.archive != nil {
		writer := m.archive
		write := writer.WriteBatch
		var pipeline *capture.Pipeline
		if writer.HDD() {
			// Capture this source's pipeline even after the model switches interfaces.
			pending := func() int { return pipeline.Progress().Pending }
			write = func(batch []store.Packet) (uint64, error) {
				return writer.WriteQueued(batch, pending)
			}
		}
		pipeline = m.archiveGaps.Pipeline(m.ring, write, m.queueProfile)
		m.pipeline = pipeline
		return
	}
	m.pipeline = capture.NewPipeline(m.ring, nil)
}

// drain waits for earlier switches and all buffered packets before retiring the ring.
func (m *Model) drain() error {
	var err error
	if m.finishSwitch != nil {
		err = m.finishSwitch()
	}
	if m.source != nil {
		err = errors.Join(err, m.source.Close())
		if m.pipeline == nil {
			// Bubble Tea may already have read the first frame but not delivered it.
			first := m.firstFrame().(fromSourceMsg)
			if frame, ok := first.msg.(packetMsg); ok {
				m.ring.Add(store.Packet(frame))
			}
			m.startPipeline()
		}
		m.pipeline.Run(m.source.Packets())
		err = errors.Join(err, m.pipeline.Progress().Loss())
		m.source = nil
	}
	return errors.Join(err, m.resetRing())
}

// resetRing drains the detached ring in bounded batches and reports partial
// failures after attempting all records, including those after a failed write.
func (m *Model) resetRing() error {
	old := m.ring.Snapshot()
	m.ring = store.NewRing(ringCapacity, 0)
	if m.archive == nil {
		return nil
	}
	var failed uint64
	var failure error
	for batch := range slices.Chunk(old, capture.ArchiveBatchSize) {
		count, err := m.archive.WriteBatch(batch)
		if err != nil {
			for _, frame := range batch {
				m.archiveGaps.Record(frame.Time)
			}
		}
		failed += count
		failure = errors.Join(failure, err)
	}
	if failure != nil {
		return fmt.Errorf("archive: %d of %d buffered packets failed: %w", failed, len(old), failure)
	}
	return nil
}

// ShutdownError reports terminal failures separately from transient UI warnings.
func (m Model) ShutdownError() error {
	return m.shutdownErr
}

// quit stops live intake before waiting for the last export to publish or fail.
func (m Model) quit() (tea.Model, tea.Cmd) {
	if m.pendingExport != nil {
		if m.offline.file == nil {
			m.stopCapture()
		}
		m.state = viewFinishingExport
		return m, nil
	}
	m.Shutdown()
	return m, tea.Quit
}

// Shutdown drains the final model once, including exits handled directly by Bubble Tea.
func (m *Model) Shutdown() {
	m.stopCapture()
	if job := m.pendingExport; job != nil {
		// A direct terminal exit can race with command dispatch or result delivery.
		_, err := job.write()
		m.shutdownErr = errors.Join(m.shutdownErr, err)
		m.pendingExport = nil
	}
}

// stopCapture retires sources and drains the archive once, even if export completion arrives later.
func (m *Model) stopCapture() {
	if m.closed {
		return
	}
	m.closed = true
	m.shutdownErr = errors.Join(m.shutdownErr, m.opens.stop())
	m.err = m.drain()
	m.shutdownErr = errors.Join(m.shutdownErr, m.err)
	if m.archive != nil {
		m.shutdownErr = errors.Join(m.shutdownErr, m.archive.Close())
	}
}

// Update processes one UI event and schedules any resulting commands.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if result, ok := msg.(exportResultMsg); ok {
		return m.finishExport(result)
	}
	if m.state == viewFinishingExport {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.showingSnapshot() {
			m.resizeSnapshot()
		} else {
			m.table.SetColumns(tableColumns(addrWidthFor(msg.Width)))
		}
		m.table.SetWidth(msg.Width)
		if h := msg.Height - 8; h > 0 {
			m.table.SetHeight(h)
		}
		if m.showingSnapshot() && len(m.table.Rows()) != m.snapshotSize() {
			m.placeSnapshot(m.snapshotStart + m.table.Cursor())
		}
		m.formatSnapshot()
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case fromSourceMsg:
		// Source implementations can contain functions or slices. Their channels identify the stream.
		if m.source == nil || msg.source.Packets() != m.source.Packets() || msg.source.Errors() != m.source.Errors() {
			return m, nil // from a source a tab switch already replaced
		}
		return m.Update(msg.msg)

	case sourceOpenedMsg:
		if !m.opens.claim(msg.gen) {
			return m, nil
		}
		if msg.gen != m.openGen {
			return m, closeSource(msg.source) // superseded by a later switch
		}
		m.shutdownErr = errors.Join(m.shutdownErr, msg.prior)
		m.finishSwitch = nil
		m.source = msg.source
		m.refreshProgress()
		m.firstFrame = sync.OnceValue(waitForPacket(msg.source))
		m.state = viewLiveTail
		m.SetStatus("")
		// A successful open supersedes whatever the last failed one left
		// behind, which would otherwise sit in the live view forever.
		m.err = nil
		cmds := []tea.Cmd{m.firstFrame, waitForSourceErr(m.source)}
		if !m.ticking {
			m.ticking = true
			cmds = append(cmds, tickCmd())
		}
		return m, tea.Batch(cmds...)

	case openErrMsg:
		if msg.gen != m.openGen {
			return m, nil
		}
		m.shutdownErr = errors.Join(m.shutdownErr, msg.prior)
		m.finishSwitch = nil
		m.err = msg.err
		m.SetStatus("")
		return m, nil

	case archiveWindowMsg:
		if m.pendingRewind == nil || msg.request != m.pendingRewind {
			return m, nil // scrubbed elsewhere (or back to live) since this load started
		}
		m.pendingRewind = nil
		m.rewindPreview = nil
		m.snapshot = msg.snapshot
		m.rewindReadFailed = msg.err != nil
		var corrupt *store.CorruptLinesError
		switch {
		case errors.As(msg.err, &corrupt):
			m.SetStatus(fmt.Sprintf("rewind: %v", msg.err)) // the rest of the archive still loaded
		// The incomplete-history banner already reports gaps for this window.
		case msg.err != nil && !errors.Is(msg.err, capture.ErrArchiveGap):
			m.err = fmt.Errorf("rewind: read archive: %w", msg.err)
		}
		m.rewindArchive, m.rewindArchiveAt = msg.pkts, *msg.request
		m.refreshRows()
		return m, nil

	case packetMsg:
		m.received++
		evicted := m.ring.Add(store.Packet(msg))
		if m.archive != nil {
			for _, e := range evicted {
				if err := m.archive.Write(e); err != nil {
					m.archiveGaps.Record(e.Time)
					m.err = err
				}
			}
			m.keepEvictedInRewindWindow(evicted)
		}
		m.dirty = true
		if m.source == nil {
			return m, nil
		}
		if m.pipeline == nil {
			m.startPipeline()
		}
		pipeline, source := m.pipeline, m.source
		return m, func() tea.Msg {
			pipeline.Run(source.Packets())
			return fromSourceMsg{source: source, msg: packetsClosedMsg{}}
		}

	case packetsClosedMsg:
		m.stopped = true
		m.refreshProgress()
		return m, nil

	case sourceErrMsg:
		m.sourceErrors++
		m.err = msg.err
		if m.source == nil {
			return m, nil
		}
		return m, waitForSourceErr(m.source)

	case tickMsg:
		m.refreshProgress()
		if m.progress.Pending == 0 {
			m.sparePreview = nil
		}
		if m.dirty {
			// Live arrivals cannot change an already rendered pipeline snapshot.
			if !m.showingSnapshot() {
				m.refreshRows()
			}
			m.dirty = false
		}
		// Keep ticking through detail/help too: those overlays return to
		// the live view, which needs the chain still running to redraw.
		return m, tickCmd()
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

// refreshProgress samples ingestion counters at render cadence, independently of disk.
func (m *Model) refreshProgress() {
	m.dropStatus = "source drops unavailable"
	if reporter, ok := m.source.(capture.StreamReporter); ok {
		streaming, gaps := reporter.StreamStatus()
		state := "connecting"
		if streaming {
			state = "capturing"
		} else if gaps != 0 {
			state = "reconnecting"
		}
		m.streamStatus = fmt.Sprintf("%s | stream gaps %d", state, gaps)
	}
	if reporter, ok := m.source.(capture.DropReporter); ok {
		if kernel, device, available := reporter.CaptureDrops(); available {
			m.dropStatus = fmt.Sprintf("libpcap | kernel drops %d | interface drops %d", kernel, device)
		}
	}
	if m.pipeline == nil {
		return
	}
	stats := m.pipeline.Progress()
	if stats.Received != m.progress.Received {
		m.dirty = true
	}
	m.progress = stats
}

// handleKey routes keys according to the active view.
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// ctrl+c always quits, even mid-filter-edit; plain "q" only quits
	// outside filter-editing, since "q" needs to be typeable there.
	if msg.String() == "ctrl+c" {
		return m.quit()
	}

	if m.state == viewDetail {
		m.navigateDetail(msg.String())
		return m, nil
	}
	if m.state == viewHelp || m.state == viewDashboard {
		// These are read-only overlays entered from viewLiveTail - any key
		// closes them back to it, matching "press any key to continue".
		m.state = viewLiveTail
		return m, nil
	}

	if m.state == viewPickInterface {
		switch msg.String() {
		case "q":
			return m.quit()
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
			return m, nil
		case "down", "j":
			if m.cursor < len(m.ifaces)-1 {
				m.cursor++
			}
			return m, nil
		case "esc":
			// Only meaningful for the picker reopened mid-capture; at
			// startup there's no live view to go back to.
			if m.pickerReturn {
				m.pickerReturn = false
				m.cursor = m.pickerSaved
				m.state = viewLiveTail
			}
			return m, nil
		case "enter":
			if len(m.ifaces) == 0 {
				return m, nil
			}
			if m.pickerReturn {
				m.pickerReturn = false
				// Re-picking the interface already being captured would
				// otherwise reopen the source and empty the ring, losing
				// the packets on screen for no change at all.
				if m.cursor == m.pickerSaved {
					m.state = viewLiveTail
					return m, nil
				}
				return m, m.switchToIndex(m.cursor)
			}
			name := m.ifaces[m.cursor].Name
			m.label = m.ifaceLabel(m.ifaces[m.cursor].DisplayName())
			m.openGen++
			return m, m.opens.openSource(m.open, name, m.openGen, m.finishSwitch)
		}
		return m, nil
	}

	if m.filterBar.editing {
		return m.handleFilterKey(msg)
	}

	switch msg.String() {
	case "q":
		return m.quit()
	case "/":
		m.filterBar.startEditing()
		return m, m.filterBar.input.Focus()
	case "?":
		m.state = viewHelp
		return m, nil
	case "e":
		cmd := m.exportCurrentView()
		return m, cmd
	}
	if m.offline.file != nil {
		return m.handleOfflineKey(msg.String()), nil
	}
	switch msg.String() {
	case "r":
		m.timeline = timelineState{active: true, recent: true, at: time.Now()}
		m.rewindArchive, m.rewindArchiveAt = nil, time.Time{}
		return m, m.rewindMoved()
	case "left":
		m.timeline.stepBack(time.Now())
		return m, m.rewindMoved()
	case "right":
		m.timeline.stepForward(time.Now())
		return m, m.rewindMoved()
	case "L":
		m.timeline.jumpToLive()
		return m, m.rewindMoved()
	case "enter":
		if cursor := m.snapshotStart + m.table.Cursor(); cursor >= 0 && cursor < len(m.displayed) {
			m.selected = m.displayed[cursor]
			m.state = viewDetail
		}
		return m, nil
	case "tab":
		return m, m.switchInterface(1)
	case "shift+tab":
		return m, m.switchInterface(-1)
	case "i":
		m.openPicker()
		return m, nil

	}

	var cmd tea.Cmd
	if m.showingSnapshot() {
		m.shiftSnapshot(msg)
		switch {
		case slices.Contains(m.table.KeyMap.LineDown.Keys(), msg.String()):
			m.prepareSnapshot(m.table.Cursor() + 1)
		case slices.Contains(m.table.KeyMap.LineUp.Keys(), msg.String()):
			m.prepareSnapshot(m.table.Cursor() - 1)
		default:
			m.table, cmd = m.table.Update(msg)
			m.formatSnapshot()
			return m, cmd
		}
	}
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m Model) handleFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		f, err := filter.ParseExpression(m.filterBar.input.Value())
		if err != nil {
			m.filterBar.err = err
			return m, nil
		}
		m.filterBar.apply(f)
		m.refreshRows()
		m.dirty = false
		return m, nil
	case "esc":
		m.filterBar.cancelEditing()
		return m, nil
	}

	var cmd tea.Cmd
	m.filterBar.input, cmd = m.filterBar.input.Update(msg)
	return m, cmd
}

func (m *Model) refreshRows() {
	if m.offline.file != nil {
		m.indexMatches()
		return
	}
	m.setRows(m.packetsForDisplay())
	if !m.timeline.active {
		// Live tail always pins to the newest row; a rewound view is a
		// fixed historical window that doesn't grow, so leave the user's
		// scroll position alone instead of yanking it to the bottom.
		m.table.GotoBottom()
	}
}

// setRows formats the visible packet window for the table.
func (m *Model) setRows(pkts []store.Packet) {
	displayed := pkts
	if !m.filterBar.active.IsZero() {
		displayed = make([]store.Packet, 0, len(pkts))
		for _, p := range pkts {
			if m.filterBar.active.Matches(p) {
				displayed = append(displayed, p)
			}
		}
	}
	position := m.snapshotStart + m.table.Cursor()
	m.snapshotStart = 0
	m.displayed = displayed
	if m.showingSnapshot() {
		m.placeSnapshot(position)
		m.formatSnapshot()
		return
	}
	if len(m.table.Columns()) == 1 {
		m.table.SetColumns(tableColumns(addrWidthFor(m.width)))
	}
	rows := make([]table.Row, len(displayed))
	for i, p := range displayed {
		rows[i] = packetRow(p)
	}
	m.table.SetRows(rows)
}

// snapshotSize allows two screens of movement and a screen of rendering on either side.
func (m *Model) snapshotSize() int {
	const screens = 6
	return min(len(m.displayed), max(offlinePageSize, screens*m.table.Height()))
}

// placeSnapshot bounds Bubbles viewport allocations, which scale with its row count.
func (m *Model) placeSnapshot(position int) {
	size := m.snapshotSize()
	m.snapshotStart = min(max(0, position-size/2), len(m.displayed)-size)
	m.table.SetRows(make([]table.Row, size))
	m.resizeSnapshot()
	m.table.SetCursor(position - m.snapshotStart)
}

var plainCell = regexp.MustCompile(`^[ -~]*$`)

// fitsSnapshotLine keeps exact-width timestamps on the plain formatting path.
func fitsSnapshotLine(cols []table.Column, cells table.Row) bool {
	for i, cell := range cells {
		if len(cell) > cols[i].Width || !plainCell.MatchString(cell) {
			return false
		}
	}
	return true
}

// snapshotLine caches ordinary fields with the same two spaces between adjacent cells as Bubbles.
func snapshotLine(cols []table.Column, cells table.Row) string {
	const gap = "  "
	if !fitsSnapshotLine(cols, cells) {
		return styledSnapshotLine(cols, cells)
	}
	for i, cell := range cells {
		cells[i] = cell + strings.Repeat(" ", cols[i].Width-len(cell))
	}
	return strings.Join(cells, gap)
}

// styledSnapshotLine delegates truncation and terminal display widths to the live table renderer.
func styledSnapshotLine(cols []table.Column, cells table.Row) string {
	const headerAndRow = 2
	const cellPadding = 2
	width := 0
	for _, col := range cols {
		width += col.Width + cellPadding
	}
	plain := table.Styles{Cell: table.DefaultStyles().Cell}
	line := table.New(table.WithColumns(cols), table.WithStyles(plain), table.WithWidth(width), table.WithHeight(headerAndRow), table.WithRows([]table.Row{cells}))
	_, text, _ := strings.Cut(line.View(), "\n")
	// The snapshot table supplies the outer padding and selection style.
	return strings.TrimSuffix(strings.TrimPrefix(text, " "), " ")
}

// resizeSnapshot rebuilds only prepared lines so Bubbles renders one cell per row on each move.
func (m *Model) resizeSnapshot() {
	cols := tableColumns(addrWidthFor(m.width))
	titles := make(table.Row, len(cols))
	for i, col := range cols {
		titles[i] = col.Title
	}
	title := snapshotLine(cols, titles)
	for i, row := range m.table.Rows() {
		if row != nil {
			row[0] = snapshotLine(cols, packetRow(m.displayed[m.snapshotStart+i]))
		}
	}
	m.table.SetColumns([]table.Column{{Title: title, Width: len(title)}})
}

// shiftSnapshot keeps a full page move and its rendered neighborhood inside the window.
func (m *Model) shiftSnapshot(msg tea.KeyMsg) {
	cursor, size := m.table.Cursor(), len(m.table.Rows())
	const marginScreens = 2
	margin := marginScreens * m.table.Height()
	switch {
	case slices.Contains(m.table.KeyMap.GotoTop.Keys(), msg.String()):
		if m.snapshotStart != 0 {
			m.placeSnapshot(0)
		}
	case slices.Contains(m.table.KeyMap.GotoBottom.Keys(), msg.String()):
		if m.snapshotStart+size < len(m.displayed) {
			m.placeSnapshot(len(m.displayed))
		}
	case m.snapshotStart > 0 && cursor < margin:
		m.placeSnapshot(m.snapshotStart + cursor)
	case m.snapshotStart+size < len(m.displayed) && cursor+margin >= size:
		m.placeSnapshot(m.snapshotStart + cursor)
	}
}

// formatSnapshot fills the cursor neighborhood rendered by Bubbles UpdateViewport.
// Keep all packet positions for navigation, filtering and selection.
func (m *Model) formatSnapshot() {
	if !m.showingSnapshot() {
		return
	}
	m.prepareSnapshot(m.table.Cursor())
	m.table.UpdateViewport()
}

// prepareSnapshot fills the next viewport before a line move renders it.
func (m *Model) prepareSnapshot(cursor int) {
	rows := m.table.Rows()
	height := m.table.Height()
	cursor = max(0, cursor)
	start := max(0, cursor-height)
	end := min(len(rows), cursor+height)
	for i := start; i < end; i++ {
		if rows[i] == nil {
			rows[i] = table.Row{snapshotLine(tableColumns(addrWidthFor(m.width)), packetRow(m.displayed[m.snapshotStart+i]))}
		}
	}
}

// packetRow formats one frame for the five table columns.
func packetRow(p store.Packet) table.Row {
	return table.Row{
		packetTime(p, "15:04:05.000"),
		string(p.Proto),
		endpoint(p.SrcIP, p.SrcPort),
		endpoint(p.DstIP, p.DstPort),
		strconv.Itoa(p.Length),
	}
}

// keepEvictedInRewindWindow adds packets the ring just evicted into the
// archive to the cached rewind window, when they fall inside it. Without
// this, rewinding to a point the ring still covered and then letting the
// ring evict it would make those packets vanish: no longer in the ring,
// and newer than the archive snapshot the cache was loaded from.
func (m *Model) keepEvictedInRewindWindow(evicted []store.Packet) {
	if m.snapshot || !m.timeline.active || !m.rewindArchiveAt.Equal(m.timeline.at) {
		return
	}
	from, to := m.timeline.window()
	for _, e := range evicted {
		if !e.Time.Before(from) && !e.Time.After(to) {
			m.rewindArchive = append(m.rewindArchive, e)
		}
	}
}

// showingSnapshot identifies fixed rows that live arrivals cannot change.
func (m Model) showingSnapshot() bool {
	return m.rewindPreview != nil || (m.timeline.active && m.snapshot && m.rewindArchiveAt.Equal(m.timeline.at))
}

// packetsForDisplay returns the packets refreshRows should render: the
// full live ring when not rewound, or a merged, time-sorted view of
// whatever the ring and the cached archive window (once loaded) hold
// within the current rewind window otherwise.
func (m Model) packetsForDisplay() []store.Packet {
	if !m.timeline.active {
		return m.ring.Snapshot()
	}

	if m.rewindPreview != nil {
		return m.rewindPreview
	}
	if m.showingSnapshot() {
		return m.rewindArchive
	}
	from, to := m.timeline.window()
	pkts := m.ring.Range(from, to)
	if len(m.rewindArchive) > 0 && m.rewindArchiveAt.Equal(m.timeline.at) {
		pkts = slices.Concat(m.rewindArchive, pkts)
		sort.SliceStable(pkts, func(i, j int) bool { return pkts[i].Time.Before(pkts[j].Time) })
	}
	return pkts
}

// endpoint renders addr[:port] for the table. IPv6 addresses with a port
// are bracketed ("[2001:db8::1]:443"): unbracketed, the port would read
// as just another address group. A missing address (e.g. ARP) shows "?".
func endpoint(addr netip.Addr, port uint16) string {
	switch {
	case !addr.IsValid():
		if port == 0 {
			return "?"
		}
		return fmt.Sprintf("?:%d", port)
	case port == 0:
		return addr.String()
	default:
		return netip.AddrPortFrom(addr, port).String()
	}
}

func (m Model) View() string {
	switch m.state {
	case viewPickInterface:
		return m.viewPicker()
	case viewDetail:
		return m.viewDetail()
	case viewDashboard:
		return m.offline.dashboard
	case viewFinishingExport:
		return "Finishing export before exit…"
	case viewHelp:
		if m.offline.file != nil {
			return offlineHelp
		}
		if m.archive != nil {
			help := helpText
			if m.queueProfile == capture.BufferedQueue {
				help = "Buffered archive queue (125,000 waiting frames, 128 MiB payload limit)\n" + help
			}
			return fmt.Sprintf("Archive pending %d frames, %d payload bytes | peaks %d frames, %d payload bytes\n%s\n%s",
				m.progress.Pending, m.progress.PendingPayloadBytes, m.progress.PeakPending, m.progress.PeakPayloadBytes, m.progress.LossCounts(), help)
		}
		return helpText
	default:
		if m.offline.file != nil {
			return m.viewOffline()
		}
		return m.viewLiveTail()
	}
}

const helpText = `tcpview - keybindings

  up/down, j/k    move the table cursor / interface picker cursor
  enter           view packet detail (live-tail) / select interface (picker)
  i               reopen the interface list to pick one directly
  tab / shift+tab switch capture to the next / previous interface
  /               edit the filter
  esc             cancel filter editing / leave the interface list as-is
  r               latest 250 ms, then scrub in 250 ms steps until live
  left / right    rewind backward / forward in time
  L               jump back to live
  e               export the currently shown packets to a pcap file
  ?               toggle this help
  q               quit (or go back, from detail/help)
  ctrl+c          quit immediately, from anywhere

Zero libpcap drops do not guarantee lossless capture.
press any key to close this help
`

// pickerNameWidth sizes the picker's name column to its longest name (so
// e.g. "bluetooth-monitor" doesn't push its description out of line),
// capped so one long name can't push every description off screen.
func pickerNameWidth(ifaces []capture.Interface) int {
	const maxWidth = 24
	width := 0
	for _, iface := range ifaces {
		if n := len([]rune(iface.DisplayName())); n > width && iface.Description != iface.DisplayName() {
			width = n
		}
	}
	return min(width, maxWidth)
}

func (m Model) viewPicker() string {
	var b strings.Builder
	if m.host != "" {
		fmt.Fprintf(&b, "tcpview - choose an interface on %s\n\n", m.host)
	} else {
		b.WriteString("tcpview - choose an interface\n\n")
	}
	if len(m.ifaces) == 0 {
		b.WriteString("  (no interfaces found)\n")
	}
	width := pickerNameWidth(m.ifaces)
	for i, iface := range m.ifaces {
		cursor := "  "
		if i == m.cursor {
			cursor = "> "
		}
		name := iface.DisplayName()
		switch iface.Description {
		case name:
			// Already shown as the name (Windows adapters).
			fmt.Fprintf(&b, "%s%s\n", cursor, name)
		case "":
			fmt.Fprintf(&b, "%s%-*s -\n", cursor, width, name)
		default:
			fmt.Fprintf(&b, "%s%-*s %s\n", cursor, width, name, iface.Description)
		}
	}
	if m.pickerReturn {
		fmt.Fprintf(&b, "\n↑/↓ move  enter select  esc keep %s  q quit\n", m.ifaceLabel(m.ifaces[m.pickerSaved].DisplayName()))
	} else {
		b.WriteString("\n↑/↓ move  enter select  q quit\n")
	}
	if m.err != nil {
		fmt.Fprintf(&b, "\nerror: %v\n", m.err)
	}
	return b.String()
}

func (m Model) viewLiveTail() string {
	var b strings.Builder
	reason := m.exportBlockReason()
	modeLabel := "live"
	switch {
	case m.timeline.recent && reason != "":
		modeLabel = "recent preview"
	case m.timeline.recent:
		modeLabel = "recent snapshot"
	case m.timeline.active:
		modeLabel = "rewound"
	}
	current := m.label
	if m.canSwitchInterface() {
		current = fmt.Sprintf("%s [%d/%d, i to choose, tab to cycle]", m.label, m.cursor+1, len(m.ifaces))
	}
	fmt.Fprintf(&b, "tcpview - %s: %s  (%d packets shown)\n", modeLabel, current, len(m.displayed))
	state := "capturing"
	if m.streamStatus != "" {
		state = m.streamStatus
	}
	if m.stopped {
		state = "stopped"
	}
	fmt.Fprintf(&b, "%s | received %d | source errors %d", state, m.received+m.progress.Received, m.sourceErrors)
	if m.archive != nil {
		fmt.Fprintf(&b, " | archive pending %d dropped %d failed %d", m.progress.Pending, m.progress.Dropped, m.progress.Failed)
	}
	fmt.Fprintf(&b, "\n%s\n", m.dropStatus)
	b.WriteString(m.table.View())
	b.WriteString("\n\n")
	if reason != "" {
		fmt.Fprintln(&b, reason)
	}
	if m.shutdownErr != nil {
		fmt.Fprintf(&b, "prior capture: %v\n", m.shutdownErr)
	}
	b.WriteString(m.timeline.view())
	b.WriteString(m.filterBar.view())
	if status := m.statusText(); status != "" {
		fmt.Fprintf(&b, "%s\n", status)
	}
	if m.err != nil {
		fmt.Fprintf(&b, "error: %v\n", m.err)
	}
	return b.String()
}
