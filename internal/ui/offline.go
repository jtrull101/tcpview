package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/store"
)

const offlinePageSize = 256
const offlineHelp = "↑/↓ move • pgup/pgdown page • home/end first/last • ←/→ seek 10s\n/ filter • f toggle flow • d dashboard • enter detail • e export all matches • ? help • q quit"

// offlinePage borrows immutable rows and metadata from one page of the current selection.
type offlinePage struct {
	number    int
	table     packetTable
	displayed packetSelection
}

// offlineBrowser tracks the current position among matching file offsets.
type offlineBrowser struct {
	previous  *offlinePage
	dashboard string
	flow      *offlineFlow
	lastFlow  *offlineFlow
	file      *capture.Offline
	reading   *detailRequest
	wanted    *detailRequest
	matches   []int
	order     []int // Immutable file order shared across filters. No prior predicate results are cached.
	position  int
}

// NewOfflineModel borrows the caller's indexed file without starting capture or timers.
func NewOfflineModel(label string, file *capture.Offline) Model {
	m := NewModelWithSource(label, nil)
	m.offline.file = file
	m.indexMatches()
	m.offline.order = m.offline.matches
	return m
}

// indexMatches applies the active filter to every record, including those outside the page.
func (m *Model) indexMatches() {
	o := &m.offline
	o.matches = matchingOffsets(o.file, m.filterBar.active, o.order)
	o.flow = nil
	o.lastFlow = nil
	o.position = 0
	m.loadPage()
}

const maxFilterWorkers = 4

// filterWorkers limits concurrency for small selections and caps CPU use on large files.
func filterWorkers(count int) int {
	const recordsPerWorker = 1 << 16
	return min(maxFilterWorkers, 1+count/recordsPerWorker)
}

// matchingOffsets applies each filter to the whole file. A full previous selection already holds every position.
func matchingOffsets(file *capture.Offline, active filter.Filter, previous []int) []int {
	count := file.Len()
	if active.IsZero() {
		if len(previous) == count {
			return previous
		}
		offsets := make([]int, count)
		for i := range offsets {
			offsets[i] = i
		}
		return offsets
	}
	return scanOffsets(count, previous, func(_, start, end int, out *offsetPart) {
		matches := file.ViewMatcher(active.MatchesView)
		for i := start; i < end; i++ {
			if matches(i) {
				out.add(i)
			}
		}
	})
}

// offsetPart borrows a matching prefix until the first gap requires a private result.
type offsetPart struct {
	start, end        int
	sparseLimit       int
	allocate          func() []int
	original, matched []int
}

// add collects one match in input order. The caller visits each position at most once.
func (p *offsetPart) add(index int) {
	if p.original != nil && p.original[len(p.matched)] == index {
		p.matched = p.original[:len(p.matched)+1]
		return
	}
	if p.original != nil || len(p.matched) == cap(p.matched) {
		p.detach()
	}
	p.matched = append(p.matched, index)
}

// detach copies a prefix into sparse scratch space or the worker's full range when it fills.
func (p *offsetPart) detach() {
	var owned []int
	if len(p.matched) < p.sparseLimit {
		owned = make([]int, 0, p.sparseLimit)
	} else {
		owned = p.allocate()[p.start:p.start:p.end]
	}
	p.matched = append(owned, p.matched...)
	p.original = nil
}

// scanOffsets joins disjoint scans in input order. A previous selection of length count
// must be the whole input in scan order. It remains immutable for pending exports.
func scanOffsets(count int, previous []int, scan func(worker, start, end int, out *offsetPart)) []int {
	workers := filterWorkers(count)
	// Budget one bit per input row for each worker so a sparse cluster can fit in one range.
	sparseLimit := count / strconv.IntSize
	storage := sync.OnceValue(func() []int { return make([]int, count) })
	var parts [maxFilterWorkers][]int
	var group sync.WaitGroup
	for worker := range workers {
		start, end := worker*count/workers, (worker+1)*count/workers
		group.Go(func() {
			p := offsetPart{start: start, end: end, sparseLimit: sparseLimit, allocate: storage}
			if len(previous) == count {
				p.original = previous[start:end:end]
			}
			scan(worker, start, end, &p)
			parts[worker] = p.matched
		})
	}
	group.Wait()
	total := 0
	for _, part := range parts[:workers] {
		total += len(part)
	}
	if total == 0 {
		return nil
	}
	if total == count && len(previous) == count {
		return previous
	}
	// Each range contributes at most its length, so compacting cannot overwrite a later range.
	var matches []int
	if total <= sparseLimit {
		matches = make([]int, 0, total)
	} else {
		matches = storage()[:0]
	}
	for _, part := range parts[:workers] {
		matches = append(matches, part...)
	}
	return matches
}

// loadPage bounds rendering and drops any page saved before a filter or flow change.
func (m *Model) loadPage() {
	m.offline.previous = nil
	o := m.offline
	start := o.position / offlinePageSize * offlinePageSize
	end := min(start+offlinePageSize, len(o.matches))
	indices := o.matches[start:end]
	page := make([]store.Packet, len(indices))
	for i, index := range indices {
		page[i] = o.file.Metadata(index)
	}
	m.setRows(page)
}

// seek skips untimed matches and falls back to the last timed match in file order.
// Starting without a timestamp moves to the nearest timed match in that direction.
func (o offlineBrowser) seek(forward bool) int {
	step := -1
	if forward {
		step = 1
	}
	at, timed := o.file.Timestamp(o.matches[o.position])
	// Filter and flow selections retain file order, including ties.
	if o.file.Chronological() {
		count := len(o.matches)
		if forward {
			first := sort.Search(count, func(i int) bool {
				stamp, _ := o.file.Timestamp(o.matches[i])
				return stamp.Sub(at) >= rewindStep
			})
			return min(first, count-1)
		}
		// Find the first timestamp strictly after the target, then take its predecessor.
		after := sort.Search(count, func(i int) bool {
			stamp, _ := o.file.Timestamp(o.matches[i])
			return at.Sub(stamp) < rewindStep
		})
		return max(0, after-1)
	}
	fallbackStart := o.position
	i := o.position
	for {
		next := i + step
		if next < 0 || next >= len(o.matches) {
			// A skipped block may end on an untimed selection. Only resolve
			// that fallback if no later block contained a qualifying match.
			for j := fallbackStart; j != o.position; j -= step {
				if _, present := o.file.Timestamp(o.matches[j]); present {
					return j
				}
			}
			return o.position
		}
		i = next
		if block, complete := o.file.TimestampBlock(o.matches[i]); complete {
			if block.Untimed {
				i = o.blockEdge(block, forward)
				continue
			}
			if timed && shortOfTarget(block, at, forward) {
				fallbackStart = o.blockEdge(block, forward)
				i = fallbackStart
				continue
			}
		}
		candidate, present := o.file.Timestamp(o.matches[i])
		if !present {
			continue
		}
		if !timed {
			return i
		}
		fallbackStart = i
		delta := candidate.Sub(at)
		if !forward {
			delta = at.Sub(candidate)
		}
		if delta >= rewindStep {
			return i
		}
	}
}

// shortOfTarget reports whether every timed frame falls short of the requested seek.
func shortOfTarget(block capture.TimedBlock, at time.Time, forward bool) bool {
	if forward {
		return block.Latest.Sub(at) < rewindStep
	}
	return at.Sub(block.Earliest) < rewindStep
}

// blockEdge returns the last selected position in a completed block in seek order.
func (o offlineBrowser) blockEdge(block capture.TimedBlock, forward bool) int {
	if forward {
		return sort.SearchInts(o.matches, block.End) - 1
	}
	return sort.SearchInts(o.matches, block.Start)
}

// moveOffline reuses only the immediately preceding page. Cursor changes detach the old table.
func (m *Model) moveOffline(pos int) {
	o := &m.offline
	prior, next := o.position/offlinePageSize, pos/offlinePageSize
	o.position = pos
	cursor := pos % offlinePageSize
	if prior != next {
		leaving := &offlinePage{number: prior, table: m.table, displayed: m.displayed}
		if saved := o.previous; saved != nil && saved.number == next {
			m.table, m.displayed = saved.table, saved.displayed
		} else {
			m.loadPage()
		}
		o.previous = leaving
		if m.table.Cursor() == cursor {
			return
		}
	}
	m.table.edit()
	m.table.showPage(m.table.Rows(), cursor)
}

// handleOfflineKey navigates the filtered file independently of the live ring.
func (m Model) handleOfflineKey(key string) (tea.Model, tea.Cmd) {
	o := &m.offline
	if key == "d" {
		o.dashboard = o.summarize()
		m.state = viewDashboard
		return m, nil
	}
	if len(o.matches) == 0 {
		return m, nil
	}
	last := len(o.matches) - 1
	pos := o.position
	switch key {
	case "f":
		m.toggleFlow()
		return m, nil
	case "enter":
		m.err = m.exportFailure
		o.wanted = &detailRequest{file: o.file, index: o.matches[pos]}
		cmd := o.dispatchDetail()
		return m, cmd
	case "up", "k":
		pos--
	case "down", "j":
		pos++
	case "pgup":
		pos -= offlinePageSize
	case "pgdown":
		pos += offlinePageSize
	case "home", "g":
		pos = 0
	case "end", "G":
		pos = last
	case "left":
		pos = o.seek(false)
	case "right":
		pos = o.seek(true)
	default:
		return m, nil
	}
	pos = max(0, min(pos, last))
	if pos == o.position {
		return m, nil
	}
	m.moveOffline(pos)
	return m, nil
}

// viewOffline distinguishes filtered position from the total file size.
func (m Model) viewOffline() string {
	o := m.offline
	var b strings.Builder
	fmt.Fprintf(&b, "tcpview offline %s • %d of %d matches • %d total\n", m.label, min(o.position+1, len(o.matches)), len(o.matches), o.file.Len())
	if o.flow != nil {
		b.WriteString(o.flow.summary())
	}
	b.WriteString(m.table.View())
	if !m.filterBar.editing {
		help := offlineHelp
		if o.wanted != nil {
			help = loadingDetailHelp
		}
		fmt.Fprintf(&b, "\n%s", help)
	}
	fmt.Fprintf(&b, "\n%s%s", m.filterBar.view(), m.statusText())
	if m.err != nil {
		fmt.Fprintf(&b, "\n%v", m.err)
	}
	return b.String()
}
