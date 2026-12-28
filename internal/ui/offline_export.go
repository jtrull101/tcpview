package ui

import (
	"errors"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jtrull101/tcpview/internal/export"
)

// offlineExport owns the original selection until publication or cleanup finishes.
type offlineExport struct {
	path  string
	count int
	write func() (export.Result, error)
}

// offlineExportMsg ties the outcome to its request, including failures without an output file.
type offlineExportMsg struct {
	job    *offlineExport
	result export.Result
	err    error
}

// newOfflineExport shares one write between the command and shutdown. Filtering and following
// flows replace completed match slices, so the worker can retain the original offsets.
func newOfflineExport(path string, file export.IndexedFrames, matches []int) *offlineExport {
	return &offlineExport{
		path: path, count: len(matches),
		write: sync.OnceValues(func() (export.Result, error) {
			return export.WriteSelection(path, file, matches)
		}),
	}
}

// run streams the original packets without holding the terminal event loop.
func (job *offlineExport) run() tea.Msg {
	result, err := job.write()
	return offlineExportMsg{job: job, result: result, err: err}
}

// finishOfflineExport accepts only the active request and reports exit failures to the caller.
func (m Model) finishOfflineExport(msg offlineExportMsg) (tea.Model, tea.Cmd) {
	job := m.offline.pending
	if job == nil || job != msg.job {
		return m, nil
	}
	m.offline.pending = nil
	if m.state == viewFinishingExport {
		m.shutdownErr = errors.Join(m.shutdownErr, msg.err)
		return m.quit()
	}
	m.reportExport(job.path, msg.result, msg.err)
	return m, nil
}
