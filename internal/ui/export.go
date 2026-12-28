package ui

import (
	"errors"
	"fmt"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/export"
)

// exportRequest owns the original selection until publication or cleanup finishes.
type exportRequest struct {
	path  string
	count int
	write func() (export.Result, error)
}

// exportResultMsg ties the outcome to its request, including failures without an output file.
type exportResultMsg struct {
	job    *exportRequest
	result export.Result
	err    error
}

// newExportRequest shares one write between command dispatch and terminal shutdown.
func newExportRequest(path string, count int, write func() (export.Result, error)) *exportRequest {
	return &exportRequest{path: path, count: count, write: sync.OnceValues(write)}
}

// newOfflineExport retains the original offsets. Filters and flow changes replace completed match slices.
func newOfflineExport(path string, file export.IndexedFrames, matches []int) *exportRequest {
	return newExportRequest(path, len(matches), func() (export.Result, error) {
		return export.WriteSelection(path, file, matches)
	})
}

// newLiveExport borrows the fixed ring or archive snapshot. Only loading previews reuse
// their backing storage, and the completeness check rejects them before scheduling.
func newLiveExport(path string, packets packetSelection) *exportRequest {
	count := packets.count()
	return newExportRequest(path, count, func() (export.Result, error) {
		return export.WriteSnapshot(path, count, packets.at)
	})
}

// run streams the original packets without holding the terminal event loop.
func (job *exportRequest) run() tea.Msg {
	result, err := job.write()
	return exportResultMsg{job: job, result: result, err: err}
}

const exportBusyNotice = "new export skipped, another was already running"

// statusText distinguishes a refused key from the pending write or its result.
func (m Model) statusText() string {
	status := m.status
	if job := m.pendingExport; job != nil {
		status = fmt.Sprintf("exporting %d packet(s) to %s", job.count, job.path)
	}
	if m.exportDeclined {
		if status == "" {
			return exportBusyNotice
		}
		return exportBusyNotice + "\n" + status
	}
	return status
}

// finishExport accepts only the active request and reports exit failures to the caller.
func (m Model) finishExport(msg exportResultMsg) (tea.Model, tea.Cmd) {
	job := m.pendingExport
	if job == nil || job != msg.job {
		return m, nil
	}
	m.pendingExport = nil
	if m.state == viewFinishingExport {
		m.shutdownErr = errors.Join(m.shutdownErr, msg.err)
		return m.quit()
	}
	m.reportExport(job.path, msg.result, msg.err)
	return m, nil
}
