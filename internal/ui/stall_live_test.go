//go:build performance

package ui

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const (
	recoveryFrames     = 5 * targetRate
	recoveryCheckpoint = 4 * offeredRate
	recoveryLookback   = 75_000
)

// TestLiveStallRecovery keeps arrivals on the original schedule after the writer resumes.
func TestLiveStallRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: tc.binary, Session: store.NewArchiveSession()})
			if err != nil {
				t.Fatal(err)
			}
			recoverLiveWriter(t, writer)
			count, err := entropyUDP.verifyRetainedUDP(store.NewArchiveReader(dir), stalledDatagram(0).Time, stalledDatagram(recoveryFrames-1).Time, recoveryFrames)
			if err != nil || count != recoveryFrames {
				t.Fatalf("reopened %d of %d: %v", count, recoveryFrames, err)
			}
		})
	}
}

// checkRecoverySnapshot reads only archived bytes while the producer continues independently.
func checkRecoverySnapshot(writer *store.Archive) error {
	const target = recoveryCheckpoint - recoveryLookback
	want := stalledDatagram(target)
	read, count := writer.HistoricalReader().SnapshotWithCount()
	rows, err := read(want.Time, want.Time)
	if err != nil {
		return err
	}
	if count <= target || count >= recoveryFrames || len(rows) != 1 || !bytes.Equal(rows[0].Raw, want.Raw) {
		return fmt.Errorf("target %d with %d acknowledged returned %d rows or wrong data", target, count, len(rows))
	}
	return nil
}

// recoverLiveWriter releases the archive after one second of arrivals and checks its online recovery.
func recoverLiveWriter(t *testing.T, writer *store.Archive) {
	t.Helper()
	release := make(chan struct{})
	input := make(chan store.Packet)
	done := make(chan struct{})
	history := make(chan error, 1)
	var released time.Time
	var backlogTime time.Duration
	written := 0
	pipeline := new(capture.ArchiveGaps).Pipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
		<-release
		failed, err := writer.WriteBatch(batch)
		written += len(batch)
		// The final handoff before release is still in the live ring.
		if written >= offeredRate-1 && backlogTime == 0 {
			backlogTime = time.Since(released)
		}
		return failed, err
	}, capture.BufferedQueue)
	go func() { defer close(done); pipeline.Run(input) }()
	start := time.Now()
	// Absolute group deadlines preserve the offered rate during and after the fault.
	offer := func(from, to int) {
		for i := from; i < to; i += frameGroup {
			<-time.After(time.Until(frameTimestamp(start, i)))
			for j := range frameGroup {
				input <- stalledDatagram(i + j)
			}
		}
	}
	var elapsed time.Duration
	var historyErr, closeErr error
	scenario := chaos.Builder{
		Name: "capture continues during disk recovery",
		Faults: []chaos.Fault{{
			Inject: func() { offer(0, offeredRate) },
			Remediate: func() {
				released = time.Now()
				close(release)
				offer(offeredRate, recoveryCheckpoint)
				go func() { history <- checkRecoverySnapshot(writer) }()
				offer(recoveryCheckpoint, recoveryFrames)
				select {
				case historyErr = <-history:
				default:
					t.Error("disk rewind incomplete before final handoff")
					historyErr = <-history
				}
				// Evict the last payload from the one-record live ring.
				input <- stalledDatagram(recoveryFrames)
				close(input)
				<-done
				closeErr = writer.Close()
				elapsed = time.Since(start)
			},
		}},
		During: []func(*testing.T){func(t *testing.T) {
			stats := pipeline.Progress()
			// One frame is live and the receiver may still be accepting the last handoff.
			if stats.Pending < offeredRate-2 || stats.Pending >= offeredRate || stats.Loss() != nil || writer.Acknowledged() != 0 {
				t.Fatalf("blocked archive: %+v", stats)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			stats := pipeline.Progress()
			rate := float64(recoveryFrames) / elapsed.Seconds()
			t.Logf("%d peak pending, initial backlog acknowledged in %v, %.0f frames/s through shutdown", stats.PeakPending, backlogTime, rate)
			if historyErr != nil || closeErr != nil || stats.Loss() != nil || stats.Pending != 0 || writer.Acknowledged() != recoveryFrames || rate < targetRate {
				t.Fatalf("history %v close %v acknowledged %d progress %+v", historyErr, closeErr, writer.Acknowledged(), stats)
			}
		}},
	}
	scenario.Build()(t)
}
