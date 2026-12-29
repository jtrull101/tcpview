package ui

import (
	"errors"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

const loadingDetailHelp = "Loading packet • Esc, Enter or q cancel • Ctrl+C quit"

// detailRequest identifies one visit even when the same packet is selected again.
type detailRequest struct {
	file  *capture.Offline
	index int
}

// detailResultMsg binds a verified frame or read error to the initiating visit.
type detailResultMsg struct {
	request *detailRequest
	packet  store.Packet
	err     error
}

// read fetches one frame without holding the model or its match list.
func (job *detailRequest) read() tea.Msg {
	p, err := job.file.Packet(job.index)
	return detailResultMsg{request: job, packet: p, err: err}
}

// dispatchDetail leaves the latest selection queued while a previous disk read is in flight.
func (o *offlineBrowser) dispatchDetail() tea.Cmd {
	if o.reading != nil || o.wanted == nil {
		return nil
	}
	o.reading = o.wanted
	return o.reading.read
}

// finishDetail retires only the active request. A canceled result may release a newer request.
func (m *Model) finishDetail(msg detailResultMsg) tea.Cmd {
	o := &m.offline
	if o.reading == nil || o.reading != msg.request {
		return nil
	}
	o.reading = nil
	if o.wanted != msg.request {
		return o.dispatchDetail()
	}
	o.wanted = nil
	m.err = errors.Join(msg.err, m.exportFailure)
	if msg.err == nil {
		m.selected = msg.packet
		m.state = viewDetail
	}
	return nil
}
