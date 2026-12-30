//go:build performance

package ui

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

var requireRotational = flag.Bool("require-rotational", false, "require a kernel-reported rotational archive device for a full retention trial")
var bufferedArchiveQueue = flag.Bool("buffered-archive-queue", false, "measure 125,000 queued frames with a 128 MiB pending payload ceiling")
var largeArchiveQueue = flag.Bool("large-archive-queue", false, "measure the optional million-frame queue with a 1 GiB pending payload ceiling")

// Keep the same teardown margin for both workloads. The rate gate includes shutdown.
const workloadTimeout = captureDuration + 10*time.Second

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
	measureTCP(t, viewHelp)
}

// TestRewindTargetRate includes archive loading and row formatting in keyboard latency.
func TestRewindTargetRate(t *testing.T) {
	t.Parallel()
	measureTCP(t, rewindTrial)
}

// TestRecentTargetRate measures recent and live key responses under sustained capture.
func TestRecentTargetRate(t *testing.T) {
	t.Parallel()
	measureTCP(t, recentTrial)
}

// TestRecentJSONLReady waits for the archived rows, including JSON decoding and rendering.
func TestRecentJSONLReady(t *testing.T) {
	t.Parallel()
	measureTCPArchive(t, recentReadyTrial, store.ArchiveOptions{})
}

// TestRecentBinaryReady applies the same completion budget to the binary decoder.
func TestRecentBinaryReady(t *testing.T) {
	t.Parallel()
	measureTCP(t, recentReadyTrial)
}

const recentExportTrial viewState = -4
const recentReadyTrial viewState = -3
const recentTrial viewState = -2
const rewindTrial viewState = -1

const (
	rewindFrames = 50_000
	rewindPairs  = 20
)

// seedRewind uses a separate writer so historical packets cannot inflate capture counts.
func seedRewind(t *testing.T, opts store.ArchiveOptions) {
	t.Helper()
	raw, err := tcpFrames(t, false)(0)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	packet := samplePacket(234)
	packet.Raw, packet.Length = raw, len(raw)
	packet.Time = time.Now().Add(-rewindStep)
	frames := make([]store.Packet, rewindFrames)
	for i := range frames {
		frames[i] = packet
	}
	failed, err := writer.WriteBatch(frames)
	if err = errors.Join(err, writer.Close()); err != nil || failed != 0 || writer.Acknowledged() != rewindFrames {
		t.Fatalf("seed history: %d failures: %v", failed, err)
	}
}

// measureTCP offers the same TCP workload to both PTY scenarios.
func measureTCP(t *testing.T, overlay viewState) {
	t.Helper()
	measureTCPArchive(t, overlay, store.ArchiveOptions{Binary: true})
}

// measureTCPArchive uses the same paced TCP source for each storage format.
func measureTCPArchive(t *testing.T, overlay viewState, opts store.ArchiveOptions) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), workloadTimeout)
	defer cancel()
	errs := make(chan error)
	close(errs)
	source := scheduledSource{frames: make(chan store.Packet, 1024), errors: errs, cancel: cancel}
	frames := tcpFrames(t, false)
	measureTerminal(t, source, overlay, opts, nil, archiveVerification{}, func(start time.Time, _ *store.Archive) <-chan error {
		return offerTCP(ctx, start, frames, source.frames)
	})
}

// archiveVerification pairs the timed sync policy with its post-run disk check.
type archiveVerification struct {
	full   bool
	reopen func(*testing.T, *store.ArchiveReader, time.Time, time.Duration)
}

// measureTerminal drives the same capture, archive and PTY budgets for each frame source.
func measureTerminal(t *testing.T, source capture.Source, overlay viewState, opts store.ArchiveOptions, history *liveHistory, verify archiveVerification, offer func(time.Time, *store.Archive) <-chan error) {
	t.Helper()
	dir := opts.Dir
	if dir == "" {
		dir = t.TempDir()
	}
	session := store.NewArchiveSession()
	opts.Dir, opts.Session = dir, session
	if overlay == rewindTrial {
		seedRewind(t, opts)
	}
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
	var exports *snapshotExports
	if overlay == recentExportTrial {
		exports = &snapshotExports{dir: snapshotExportDir(t)}
		m.SetExportDir(exports.dir)
		overlay = recentReadyTrial
	}
	switch {
	case *bufferedArchiveQueue && *largeArchiveQueue:
		t.Fatal("choose only one archive queue profile")
	case *bufferedArchiveQueue:
		m.EnableArchiveBuffering()
		t.Log("buffered archive queue enabled")
	case *largeArchiveQueue:
		m.queueProfile = capture.LargeQueue
		t.Log("large archive queue enabled")
	}
	if history != nil {
		// Bind before Bubble Tea copies the model. The first frame still starts Run.
		m.startPipeline()
		history.pipeline, history.reader = m.pipeline, m.archiveReader
	}
	deadline := time.Now().Add(workloadTimeout)
	controller, reader, done := startTerminalWithin(t, m, workloadTimeout)
	const pairs = refreshes / 2
	var opened, live [pairs]time.Duration
	key, marker, name := "?", helpMarker, "help"
	first := renderInterval / 2
	if overlay == viewDetail {
		// Enter needs a populated table. Schedule after the first live render tick.
		first += renderInterval
		key, marker, name = "\r", "00000000  ", "detail"
	}
	if overlay == rewindTrial {
		first += renderInterval
		name = "rewind/help"
	}
	if overlay == recentTrial || overlay == recentReadyTrial {
		first += renderInterval
		key, marker, name = "r", "RECENT through ", "recent"
		if overlay == recentReadyTrial {
			marker, name = recentSnapshotMarker, "recent snapshot"
		}
	}
	var device deviceTrial
	var deviceErr error
	if verify.full {
		// Once the pipeline is live, its producer must start and close the
		// verified channel even if the device disappeared after preflight.
		sample, err := archiveDevice(dir, *requireRotational)
		if !*requireRotational && errors.Is(err, os.ErrNotExist) {
			t.Logf("storage medium unverified, device counters unavailable: %v", err)
		} else {
			device, deviceErr = sample, err
		}
	}
	start := time.Now()
	input := observeTerminalInput(controller, deadline, offer(start, writer))
	// The source's deferred cancellation also releases the verifier on an unrelated PTY failure.
	t.Cleanup(func() { <-input.done })
	var firstGap error
	var refusedExports error
	var incomplete int
	for i := range pairs {
		keys, markers := [2]string{key, key}, [2]string{marker, liveMarker}
		if overlay == recentTrial || overlay == recentReadyTrial {
			keys[1] = "L"
		}
		if overlay == rewindTrial && i < rewindPairs {
			// Finish before the live stream enters the ten-second historical window.
			keys = [2]string{"\x1b[D", "L"}
			markers[0] = fmt.Sprintf("tcpview - rewound: eth0  (%d packets shown)", rewindFrames)
		}
		for direction, response := range markers {
			arrival := start.Add(time.Duration(2*i+direction)*renderInterval + first)
			if err := input.waitUntil(arrival); err != nil {
				t.Fatal(terminalFailure(err, m.pipeline))
			}
			if _, err := controller.WriteString(keys[direction]); err != nil {
				t.Fatal(terminalFailure(input.interrupted(err), m.pipeline))
			}
			rows, err := awaitTableFrame(reader, response)
			if errors.Is(err, errIncompleteSnapshot) {
				// Drive the remaining workload and quit normally, but never time a preview as a snapshot.
				if firstGap == nil {
					firstGap = fmt.Errorf("response %d: %w", i, terminalFailure(err, m.pipeline))
				}
				incomplete++
				continue
			} else if err != nil {
				t.Fatalf("response %d %s: %v", i, response, terminalFailure(input.interrupted(err), m.pipeline))
			}
			elapsed := time.Since(arrival)
			if direction == 0 {
				opened[i] = elapsed
				if exports != nil && exportDue(i) {
					if err := exports.request(controller, reader, rows); err != nil {
						failure := fmt.Errorf("export after snapshot %d: %w", i, terminalFailure(input.interrupted(err), m.pipeline))
						if !errors.Is(err, errExportBusy) {
							t.Fatal(failure)
						}
						// A refusal ends a complete frame. Fail after draining and replaying the archive.
						refusedExports = errors.Join(refusedExports, failure)
					}
				}
			} else {
				live[i] = elapsed
			}
		}
	}
	// A failed history check still needs keyboard shutdown so the pipeline
	// cannot write into the temporary directory during teardown.
	verificationErr := errors.Join(input.finish(), deviceErr, refusedExports)
	if history != nil {
		select {
		case report := <-history.reports:
			t.Logf("live rewind %d queries, p95 preview %s, first availability %s, complete %s, preview queries %v", report.reads, report.previewP95, report.p95, report.completeP95, report.previews)
		default:
			t.Error("live rewind worker did not report before shutdown")
		}
	}
	delivered := time.Since(start)
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(errors.Join(verificationErr, err))
	}
	result := finishCaptureTerminal(controller, done)
	full := verify.full
	elapsed := time.Since(start)
	if full {
		var err error
		beforeSync := elapsed
		if exports != nil {
			verificationErr = errors.Join(verificationErr, syncArchive(exports.dir, syncArchivePath))
		}
		elapsed, err = timedArchiveEnd(start, dir, syncArchivePath, time.Now)
		t.Logf("final file and directory sync %s", elapsed-beforeSync)
		verificationErr = errors.Join(verificationErr, err)
		if device.dir != "" {
			report, reportErr := device.report(elapsed)
			if reportErr != nil {
				verificationErr = errors.Join(verificationErr, reportErr)
			} else {
				t.Log(report)
			}
		}
	}
	t.Logf("input and interactions %s, shutdown %s", delivered, elapsed-delivered)
	// Run independent disk checks after shutdown, even if a live gate fails.
	defer checkTerminalArchive(t, writer, opts, full)
	if verify.reopen != nil {
		reader := store.NewArchiveReader(dir)
		if exports != nil {
			defer exports.verify(t, reader)
		}
		defer verify.reopen(t, reader, start, elapsed)
	}
	failure := errors.Join(verificationErr, result.err)
	if result.model.pipeline == nil {
		t.Fatalf("missing capture pipeline: %v", failure)
	}
	stats := result.model.pipeline.Progress()
	t.Logf("archive peaks: %d pending frames, %d payload bytes", stats.PeakPending, stats.PeakPayloadBytes)
	received := stats.Received + result.model.received
	if incomplete != 0 {
		checkAcknowledged(t, writer, elapsed)
		t.Fatalf("%d of %d snapshots incomplete, p95 unavailable, %d frames received, %s: %v",
			incomplete, pairs, received, stats.LossCounts(), errors.Join(firstGap, failure))
	}
	if overlay == rewindTrial {
		const rewindRank = (rewindPairs*95 - 1) / 100
		slices.Sort(opened[:rewindPairs])
		slices.Sort(live[:rewindPairs])
		t.Logf("%d archived rows, %d pairs, p95 rewind %v return %v", rewindFrames, rewindPairs, opened[rewindRank], live[rewindRank])
		if opened[rewindRank] >= renderInterval || live[rewindRank] >= renderInterval {
			t.Error("rewind terminal latency target missed")
		}
	}
	slices.Sort(opened[:])
	slices.Sort(live[:])
	const rank = (pairs*95 - 1) / 100
	t.Logf("%d frames, %.0f frames/s including shutdown, %d transitions per view, p95 %s %v live %v, dropped %d failed %d pending %d", received, float64(received)/elapsed.Seconds(), pairs, name, opened[rank], live[rank], stats.Dropped, stats.Failed, stats.Pending)
	checkAcknowledged(t, writer, elapsed)
	if failure != nil {
		t.Fatal(failure)
	}
	if received != uint64(workloadFrames) || stats.Loss() != nil || stats.Pending != 0 || result.model.sourceErrors != 0 || elapsed > captureDuration || opened[rank] >= renderInterval || live[rank] >= renderInterval {
		t.Fatalf("terminal target missed in %v: %+v", elapsed, stats)
	}
}

// terminalArchiveLimit checks the documented retention budget independently of the writer.
func terminalArchiveLimit(opts store.ArchiveOptions) int64 {
	const defaultCap = 1 << 30
	if opts.MaxTotalBytes == 0 {
		return defaultCap
	}
	return opts.MaxTotalBytes
}

// checkTerminalArchive checks rotation and disk usage independently of the writer's counters.
func checkTerminalArchive(t *testing.T, writer *store.Archive, opts store.ArchiveOptions, full bool) {
	const defaultSegment = 32 << 20
	limit, segmentSize := terminalArchiveLimit(opts), opts.MaxFileBytes
	if segmentSize == 0 {
		segmentSize = defaultSegment
		if opts.HDD {
			const hddSegment = 129 << 20
			segmentSize = hddSegment
		}
	}
	extension := ".jsonl"
	if opts.Binary {
		extension = ".tv1"
	}
	segments, err := os.ReadDir(opts.Dir)
	if err != nil || len(segments) < 2 {
		t.Fatalf("expected rotated archive files, got %d: %v", len(segments), err)
	}
	var diskBytes int64
	for _, segment := range segments {
		info, err := segment.Info()
		if err != nil || !info.Mode().IsRegular() || filepath.Ext(segment.Name()) != extension {
			t.Fatalf("unexpected archive entry %q: %v", segment.Name(), err)
		}
		diskBytes += info.Size()
	}
	minimum := limit - segmentSize
	if full {
		minimum = int64(workloadFrames) * frameBytes
	}
	size, err := writer.TotalBytes()
	if err != nil || size != diskBytes || size > limit || size < minimum {
		t.Fatalf("archive reports %d bytes, disk has %d: %v", size, diskBytes, err)
	}
	t.Logf("retained %d bytes in %d %s segments", size, len(segments), extension)
}
