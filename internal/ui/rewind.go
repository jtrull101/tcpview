package ui

import (
	"context"
	"runtime"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

// archiveWindowMsg carries the archive's contents for the rewind window
// around the requested time, read in the background by loadArchiveWindow.
type archiveWindowMsg struct {
	snapshot bool
	request  *time.Time
	pkts     []store.Packet
	err      error
}

// loadArchiveWindow includes buffered packets and preserves capture order for equal timestamps.
func loadArchiveWindow(ctx context.Context, reader *store.ArchiveReader, pipeline *capture.Pipeline, request *time.Time, from, to time.Time) archiveWindowMsg {
	query := reader.WithContext(ctx)
	if pipeline == nil {
		pkts, err := query.Range(from, to)
		return archiveWindowMsg{request: request, pkts: pkts, err: err}
	}
	pkts, err := pipeline.Window(query, from, to)
	// A failed disk read can still return the buffered portion of the window.
	if canceled := ctx.Err(); canceled != nil {
		return archiveWindowMsg{request: request, err: canceled}
	}
	sort.SliceStable(pkts, func(i, j int) bool { return pkts[i].Time.Before(pkts[j].Time) })
	return archiveWindowMsg{request: request, pkts: pkts, err: err, snapshot: true}
}

// clearRewindRequest retires queued work and rejects results already waiting for delivery.
func (m *Model) clearRewindRequest() {
	m.pendingRewind = nil
	if m.cancelRewind != nil {
		m.cancelRewind()
		m.cancelRewind = nil
	}
}

// scheduleRewind bounds concurrent decoding to one window per terminal, even during a slow disk read.
func (m *Model) scheduleRewind(read func(context.Context) archiveWindowMsg) tea.Cmd {
	slot := m.rewindSlot
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRewind = cancel
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case slot <- struct{}{}:
			defer func() { <-slot }()
		}
		// Cancellation and an available slot can arrive together.
		if ctx.Err() != nil {
			return nil
		}
		result := read(ctx)
		if ctx.Err() != nil {
			return nil
		}
		return result
	}
}

// retireRewind leaves any export in sole ownership of its snapshot. At 1 KiB per
// frame a half-million packets retain over half a GiB. Normal heap growth can
// exceed a 4 GiB budget before the next collection when replacing such windows.
func (m *Model) retireRewind() {
	const largeWindowFrames = 1 << 19
	if len(m.rewindArchive) >= largeWindowFrames {
		m.beforeRewind = runtime.GC
	}
	m.rewindArchive, m.rewindArchiveAt = nil, time.Time{}
}

// rewindMoved redraws after the rewind point changed, and starts loading
// the archive's part of the new window if it isn't cached already. Until
// that arrives the view includes buffered frames still waiting for storage.
func (m *Model) rewindMoved() tea.Cmd {
	m.clearRewindRequest()
	if m.rewindPreview != nil {
		clear(m.rewindPreview)
		m.sparePreview = m.rewindPreview[:0]
		m.rewindPreview = nil
	}
	if !m.timeline.active || !m.rewindArchiveAt.Equal(m.timeline.at) {
		m.retireRewind()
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
	reader, pipeline := m.archiveReader, m.pipeline
	// A canceled read may itself leave partial results. Disarm cleanup only
	// after the active request has delivered its replacement to Update.
	reclaim := m.beforeRewind
	return m.scheduleRewind(func(ctx context.Context) archiveWindowMsg {
		if reclaim != nil {
			reclaim()
		}
		return loadArchiveWindow(ctx, reader, pipeline, &at, from, to)
	})
}
