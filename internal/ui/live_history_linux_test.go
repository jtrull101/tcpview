package ui

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// historyRequest timestamps the trigger so a slow prior read counts against response time.
type historyRequest struct {
	target    store.Packet
	requested time.Time
}

// liveHistory uses the same pipeline and session reader as the terminal model.
type liveHistory struct {
	requests chan historyRequest
	reports  chan liveReport
	pipeline *capture.Pipeline
	reader   *store.ArchiveReader
}

// liveReport records first availability separately from the terminal rendering gate.
type liveReport struct {
	reads    int
	previews []int
	p95      time.Duration
	err      error
}

// copiesOf counts exact wire matches among packets sharing the requested timestamp.
func copiesOf(frames []store.Packet, target store.Packet) int {
	count := 0
	for _, frame := range frames {
		if frame.Time.Equal(target.Time) && bytes.Equal(frame.Raw, target.Raw) {
			count++
		}
	}
	return count
}

// check verifies the complete result even when the preview already supplied the target.
func (h *liveHistory) check(expected int, budget time.Duration, since func(time.Time) time.Duration) liveReport {
	var report liveReport
	var durations []time.Duration
	var issues []error
	for request := range h.requests {
		target := request.target
		at := target.Time
		preview := copiesOf(h.pipeline.BufferedWindow(at, at), target)
		elapsed := since(request.requested)
		result := loadArchiveWindow(h.reader, h.pipeline, &at, at, at)().(archiveWindowMsg)
		if preview == 1 {
			report.previews = append(report.previews, report.reads)
		} else {
			elapsed = since(request.requested)
		}
		durations = append(durations, elapsed)
		found := copiesOf(result.pkts, target)
		if result.err != nil || preview > 1 || found != 1 {
			issues = append(issues, errors.Join(fmt.Errorf("live query %d preview %d complete %d", report.reads, preview, found), result.err))
		}
		report.reads++
	}
	if report.reads != expected {
		issues = append(issues, fmt.Errorf("got %d live queries, want %d", report.reads, expected))
	}
	if report.reads > 0 {
		slices.Sort(durations)
		report.p95 = durations[(report.reads*95-1)/100]
		if report.p95 >= budget {
			issues = append(issues, fmt.Errorf("live rewind p95 %s reached budget %s", report.p95, budget))
		}
	}
	report.err = errors.Join(issues...)
	return report
}

// TestLiveHistory verifies strict identity, inclusive deadlines and missing worker input.
func TestLiveHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		copies int
		lag    time.Duration
		want   string
	}{
		{"exact wire bytes", 1, 0, ""},
		{"same timestamp different payload", 0, 0, "complete 0"},
		{"duplicate wire bytes", 2, 0, "complete 2"},
		{"late request", 1, renderInterval, "reached budget"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, true)
			m.startPipeline()
			target := store.Packet{Time: time.Unix(1, 0), Raw: []byte{1}}
			m.ring.Add(store.Packet{Time: target.Time, Raw: []byte{2}})
			for range tc.copies {
				m.ring.Add(target)
			}
			h := liveHistory{requests: make(chan historyRequest, 1), pipeline: m.pipeline, reader: m.archiveReader}
			h.requests <- historyRequest{target: target, requested: target.Time}
			close(h.requests)
			result := h.check(1, renderInterval, func(time.Time) time.Duration { return tc.lag })
			if result.reads != 1 || (tc.want == "" && (result.err != nil || !slices.Equal(result.previews, []int{0}))) || (tc.want != "" && (result.err == nil || !strings.Contains(result.err.Error(), tc.want))) {
				t.Fatalf("report %+v want %q", result, tc.want)
			}
			if empty := h.check(1, renderInterval, time.Since); empty.err == nil {
				t.Fatal("accepted missing query")
			}
		})
	}
}

// TestLiveHistoryStall verifies a pending preview survives an independent writer stall and drain.
func TestLiveHistoryStall(t *testing.T) {
	t.Parallel()

	m, _ := archivedModelWithFormat(t, true)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	p := capture.NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
		close(entered)
		<-release
		return m.archive.WriteBatch(batch)
	})
	target := store.Packet{Time: time.Unix(1, 0), Raw: []byte{1}}
	h := liveHistory{requests: make(chan historyRequest, 1), reports: make(chan liveReport, 1), pipeline: p, reader: m.archiveReader}
	input := make(chan store.Packet, 2)
	input <- target
	input <- store.Packet{Time: target.Time.Add(time.Second)}
	close(input)
	previewed := make(chan struct{}, 1)
	scenario := chaos.Builder{Name: "blocked writer", Faults: []chaos.Fault{{Inject: func() {
		go func() { defer close(done); p.Run(input) }()
		<-entered
		h.requests <- historyRequest{target: target, requested: target.Time}
		close(h.requests)
	}, Remediate: func() { close(release); <-done }}},
		During: []func(*testing.T){func(t *testing.T) {
			go func() {
				h.reports <- h.check(1, renderInterval, func(time.Time) time.Duration {
					previewed <- struct{}{}
					return 0
				})
			}()
			<-previewed
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if result := <-h.reports; result.err != nil || !slices.Equal(result.previews, []int{0}) {
				t.Fatalf("report %+v", result)
			}
		}}}
	scenario.Build()(t)
}

// TestLiveHistoryRank distinguishes the nineteenth response from the slowest and checks disk-only timing.
func TestLiveHistoryRank(t *testing.T) {
	t.Parallel()
	const count = 20
	m, _ := archivedModelWithFormat(t, true)
	m.startPipeline()
	h := liveHistory{requests: make(chan historyRequest, count), pipeline: m.pipeline, reader: m.archiveReader}
	base := time.Unix(1, 0)
	for i := range count {
		at := base.Add(time.Duration(i) * time.Millisecond)
		frame := store.Packet{Time: at, Raw: []byte{byte(i)}}
		if i == 1 {
			m.ring.Add(frame)
		} else if err := m.archive.Write(frame); err != nil {
			t.Fatal(err)
		}
		h.requests <- historyRequest{target: frame, requested: at}
	}
	close(h.requests)
	var last time.Time
	report := h.check(count, renderInterval, func(requested time.Time) time.Duration {
		if requested != last {
			last = requested
			return 0
		}
		return count*time.Millisecond - requested.Sub(base)
	})
	if report.err != nil || report.p95 != 18*time.Millisecond || !slices.Equal(report.previews, []int{1}) {
		t.Fatalf("wrong rank or preview attribution: %+v", report)
	}
}

// TestLiveHistoryIntegrity rejects an incomplete or duplicated result after a successful preview.
func TestLiveHistoryIntegrity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		gap  bool
		want string
	}{
		{"duplicate across queue and disk", false, "preview 1 complete 2"},
		{"known archive loss", true, capture.ErrArchiveGap.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, true)
			m.startPipeline()
			target := store.Packet{Time: time.Unix(1, 0), Raw: []byte{1}}
			m.ring.Add(target)
			if tc.gap {
				m.archiveGaps.Record(target.Time)
			} else if err := m.archive.Write(target); err != nil {
				t.Fatal(err)
			}
			h := liveHistory{requests: make(chan historyRequest, 1), pipeline: m.pipeline, reader: m.archiveReader}
			h.requests <- historyRequest{target: target, requested: target.Time}
			close(h.requests)
			report := h.check(1, renderInterval, func(time.Time) time.Duration { return 0 })
			if report.err == nil || !strings.Contains(report.err.Error(), tc.want) {
				t.Fatalf("expected %q, got %+v", tc.want, report)
			}
		})
	}
}
