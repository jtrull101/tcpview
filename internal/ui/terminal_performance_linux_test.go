//go:build performance

package ui

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

// scheduledSource gives the traffic generator exclusive ownership of channel closure.
type scheduledSource struct {
	frames chan store.Packet
	errors <-chan error
	cancel context.CancelFunc
}

// Packets delivers the scheduled workload to Bubble Tea's real capture pipeline.
func (s scheduledSource) Packets() <-chan store.Packet { return s.frames }

// Errors is closed because the producer reports decode failures directly to the test.
func (s scheduledSource) Errors() <-chan error { return s.errors }

// Close stops a blocked sender on early shutdown.
func (s scheduledSource) Close() error { s.cancel(); return nil }

// TestTerminalTargetRate measures scheduled input through the complete PTY response and final drain.
func TestTerminalTargetRate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), terminalTimeout)
	defer cancel()
	errs := make(chan error)
	close(errs)
	source := scheduledSource{frames: make(chan store.Packet, 1024), errors: errs, cancel: cancel}
	raw := payloadFrame(t)
	measureTerminal(t, source, store.ArchiveOptions{}, func(start time.Time, _ *store.Archive) <-chan error { return offerTCP(ctx, start, raw, source.frames) })
}

// measureTerminal drives the same capture, archive and PTY budgets for each frame source.
func measureTerminal(t *testing.T, source capture.Source, opts store.ArchiveOptions, offer func(time.Time, *store.Archive) <-chan error) {
	t.Helper()
	dir := t.TempDir()
	session := store.NewArchiveSession()
	opts.Dir, opts.Session, opts.Binary = dir, session, true
	writer, err := store.NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	})
	m := NewModelWithSource("eth0", source)
	m.EnableArchive(writer, session.Reader(dir))
	controller, reader, done := startTerminal(t, m)
	const pairs = refreshes / 2
	var help, live [pairs]time.Duration
	start := time.Now()
	decoded := offer(start, writer)
	for i := range pairs {
		for direction, marker := range []string{helpMarker, liveMarker} {
			arrival := start.Add(time.Duration(2*i+direction)*renderInterval + renderInterval/2)
			<-time.After(time.Until(arrival))
			if _, err := controller.WriteString("?"); err != nil {
				t.Fatal(err)
			}
			if err := awaitTerminalFrame(reader, marker); err != nil {
				t.Fatalf("response %d %s: %v", i, marker, err)
			}
			elapsed := time.Since(arrival)
			if direction == 0 {
				help[i] = elapsed
			} else {
				live[i] = elapsed
			}
		}
	}
	if err := <-decoded; err != nil {
		t.Fatal(err)
	}
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	result := <-done
	elapsed := time.Since(start)
	if result.err != nil {
		t.Fatal(result.err)
	}
	stats := result.model.pipeline.Progress()
	received := stats.Received + result.model.received
	slices.Sort(help[:])
	slices.Sort(live[:])
	const rank = (pairs*95 - 1) / 100
	t.Logf("%d frames, %.0f frames/s including shutdown, %d transitions per view, p95 help %v live %v, dropped %d failed %d pending %d", received, float64(received)/elapsed.Seconds(), pairs, help[rank], live[rank], stats.Dropped, stats.Failed, stats.Pending)
	if received != uint64(workloadFrames) || stats.Loss() != nil || stats.Pending != 0 || result.model.sourceErrors != 0 || elapsed > captureDuration || help[rank] >= renderInterval || live[rank] >= renderInterval {
		t.Fatalf("terminal target missed in %v: %+v", elapsed, stats)
	}
}
