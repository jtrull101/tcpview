//go:build loopback && performance

package ui

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// measuredLoopback forwards real captured frames after checking fixture identity and order.
type measuredLoopback struct {
	*capture.Live
	verified chan store.Packet
	samples  chan store.Packet
	live     *liveHistory
	pressure chan struct{}
	digest   chan []byte
}

// Packets returns only packets observed by the sequence checker.
func (m *measuredLoopback) Packets() <-chan store.Packet { return m.verified }

// TestDetailTargetRate verifies live row inspection through the PTY with the default archive.
func TestDetailTargetRate(t *testing.T) {
	t.Parallel()
	numberedUDP.runLoopback(t, viewDetail, store.ArchiveOptions{}, false)
}

// TestEntropyDetailTargetRate repeats the live workload with pseudorandom payloads.
func TestEntropyDetailTargetRate(t *testing.T) {
	t.Parallel()
	entropyUDP.runLoopback(t, viewDetail, store.ArchiveOptions{}, false)
}

// TestBinaryDetailTargetRate compares the same inspection workload with compact retention.
func TestBinaryDetailTargetRate(t *testing.T) {
	t.Parallel()
	numberedUDP.runLoopback(t, viewDetail, store.ArchiveOptions{Binary: true}, false)
}

// TestEntropyBinaryDetailTargetRate repeats the live workload with pseudorandom payloads.
func TestEntropyBinaryDetailTargetRate(t *testing.T) {
	t.Parallel()
	entropyUDP.runLoopback(t, viewDetail, store.ArchiveOptions{Binary: true}, false)
}

// TestDefaultTargetRate measures the same live workload with unmodified archive defaults.
func TestDefaultTargetRate(t *testing.T) {
	t.Parallel()
	numberedUDP.runLoopback(t, viewHelp, store.ArchiveOptions{}, false)
}

// TestLoopbackTargetRate confines synthetic UDP traffic to the namespace created by the Make target.
func TestLoopbackTargetRate(t *testing.T) {
	t.Parallel()
	numberedUDP.runLoopback(t, viewHelp, store.ArchiveOptions{Binary: true}, false)
}

const (
	historyStride = 75000
	segmentLimit  = 4 << 20
	historyLimit  = 128 << 20
)

// smallHistoryArchive forces frequent rotation and eviction for the original history workload.
func smallHistoryArchive() store.ArchiveOptions {
	return store.ArchiveOptions{Binary: true, MaxFileBytes: segmentLimit, MaxTotalBytes: historyLimit}
}

// TestHistoryTargetRate applies the same live budgets during repeated directory reads and eviction.
func TestHistoryTargetRate(t *testing.T) {
	t.Parallel()
	numberedUDP.runLoopback(t, viewHelp, smallHistoryArchive(), true)
}

// TestEntropyHistoryTargetRate repeats the live workload with pseudorandom payloads.
func TestEntropyHistoryTargetRate(t *testing.T) {
	t.Parallel()
	entropyUDP.runLoopback(t, viewHelp, smallHistoryArchive(), true)
}

// runLoopback confines the producer and capture handle to a private network namespace.
func (pattern udpPattern) runLoopback(t *testing.T, overlay viewState, opts store.ArchiveOptions, history bool) {
	t.Helper()
	pattern.runWithDiskLoad(t, overlay, opts, history, diskLoad{})
}

// diskLoad selects the optional competing writer and full-archive validation.
type diskLoad struct {
	competing *os.File
	full      bool
}

// runWithDiskLoad optionally drives an independent file on the archive filesystem.
func (pattern udpPattern) runWithDiskLoad(t *testing.T, overlay viewState, opts store.ArchiveOptions, history bool, load diskLoad) {
	competing := load.competing
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) != 1 || interfaces[0].Name != "lo" || interfaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatalf("requires private loopback: %v", err)
	}
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, listener.Close)
	dest := listener.LocalAddr().(*net.UDPAddr)
	sender, err := net.DialUDP("udp4", nil, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, sender.Close)
	live, err := capture.NewLive(capture.Options{Iface: "lo", Promiscuous: true})
	if err != nil {
		t.Fatal(err)
	}
	// Report independent source counters even if terminal or archive checks fail.
	defer func() {
		if err := live.Close(); err != nil {
			t.Error(err)
		}
		kernel, device, available := live.CaptureDrops()
		t.Logf("last sampled libpcap drops kernel %d device %d available %t", kernel, device, available)
		if !available || kernel != 0 || device != 0 {
			t.Fatal("live loss counters unavailable or nonzero")
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), workloadTimeout)
	defer cancel()
	source := &measuredLoopback{Live: live, verified: make(chan store.Packet, 1024)}
	// Drain the receiving socket independently of libpcap.
	go func() {
		var buf [frameBytes]byte
		for {
			if _, err := listener.Read(buf[:]); err != nil {
				return
			}
		}
	}()
	if history {
		source.samples = make(chan store.Packet, workloadFrames/historyStride+1)
		source.live = &liveHistory{requests: make(chan historyRequest, cap(source.samples)), reports: make(chan liveReport, 1)}
	}
	verify := archiveVerification{full: load.full, reopen: pattern.checkLoopbackArchive}
	if load.full {
		source.digest = make(chan []byte, 1)
		verify.reopen = func(t *testing.T, reader *store.ArchiveReader, start time.Time, elapsed time.Duration) {
			var expected []byte
			select {
			case expected = <-source.digest:
			default:
				t.Error("missing live record digest")
			}
			pattern.checkFullArchive(t, reader, start, elapsed, expected)
		}
	}
	measureTerminal(t, source, overlay, opts, source.live, verify, func(start time.Time, writer *store.Archive) <-chan error {
		result := make(chan error, 1)
		sent := make(chan error, 1)
		var checked, rewound chan error
		if history {
			rewound = make(chan error, 1)
			go func() {
				report := source.live.check((workloadFrames-1)/historyStride, renderInterval, time.Since)
				source.live.reports <- report
				rewound <- report.err
			}()
			checked = make(chan error, 1)
			go func() {
				probe := historyProbe{full: load.full, stride: historyStride, progress: source.live.pipeline.Progress}
				checked <- probe.checkHistory(writer, source.samples, (workloadFrames-1)/historyStride, terminalArchiveLimit(opts))
			}()
		}
		// Leave the teardown margin for terminal shutdown even if Sync stalls.
		deadline, stop := context.WithDeadline(ctx, start.Add(captureDuration))
		var progress syncProgress
		var synced chan error
		if competing != nil {
			// A whole run fits even when the first sync fails or blocks.
			source.pressure = make(chan struct{}, historySamples)
			synced = make(chan error, 1)
			go func() {
				synced <- progress.syncTraffic(deadline, competing, source.pressure, make([]byte, trafficBlock))
			}()
		}
		sendCtx, stopSending := context.WithCancel(ctx)
		go func() {
			defer close(sent)
			sent <- pattern.sendLoopback(sendCtx, sender, start)
		}()
		go func() {
			defer close(source.verified)
			err := source.verify(ctx, dest.Port, sent, pattern)
			stopSending()
			// If verification returned first, stop the scheduled sender and collect its outstanding result.
			err = errors.Join(err, <-sent)
			verifiedAt := time.Since(start)
			syncedAtInput := progress.completed.Load()
			var atInput capture.Progress
			if history {
				atInput = source.live.pipeline.Progress()
			}
			defer stop()
			// Signal every worker before waiting for any result.
			if competing != nil {
				close(source.pressure)
			}
			if history {
				close(source.samples)
				close(source.live.requests)
				if failure := awaitLoadWorker(deadline, rewound); failure != nil {
					err = errors.Join(err, fmt.Errorf("live rewind: %w", failure))
				}
				if failure := awaitLoadWorker(deadline, checked); failure != nil {
					err = errors.Join(err, fmt.Errorf("history verification: %w", failure))
				}
			}
			if competing != nil {
				if failure := awaitLoadWorker(deadline, synced); failure != nil {
					err = errors.Join(err, fmt.Errorf("competing disk sync: %w", failure))
				}
				t.Logf("competing I/O time in returned calls: write %v, sync %v", time.Duration(progress.writeNanos.Load()), time.Duration(progress.syncNanos.Load()))
				completed := progress.completed.Load()
				if completed != uint64(historySamples) {
					err = errors.Join(err, fmt.Errorf("completed %d competing syncs, want %d", completed, historySamples))
				}
				if history {
					after := source.live.pipeline.Progress()
					t.Logf("input verification ended at %v, worker wait ended at %v, archive pending %d to %d, dropped %d to %d, competing syncs %d to %d of %d",
						verifiedAt, time.Since(start), atInput.Pending, after.Pending, atInput.Dropped, after.Dropped, syncedAtInput, completed, historySamples)
				}
			}
			result <- err
		}()
		return result
	})
}

// checkLoopbackArchive validates the retained suffix independently of full-stream acknowledgment.
func (pattern udpPattern) checkLoopbackArchive(t *testing.T, reader *store.ArchiveReader, started time.Time, elapsed time.Duration) {
	count, err := pattern.verifyRetainedUDP(reader, started, retainedEnd(started, captureDuration, elapsed), uint64(workloadFrames))
	if err != nil || count <= ringCapacity || count >= workloadFrames {
		t.Fatalf("retained %d datagrams: %v", count, err)
	}
	t.Logf("reopened sequences %d through %d", workloadFrames-count, workloadFrames-1)
}

// sendLoopback places each sequence number at the tail of the payload for link-independent validation.
func (pattern udpPattern) sendLoopback(ctx context.Context, sender *net.UDPConn, start time.Time) error {
	var payload [frameBytes]byte
	for group := range workloadFrames / frameGroup {
		release := start.Add(time.Duration(group) * groupCadence)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(release)):
		}
		for i := range frameGroup {
			pattern.fill(&payload, uint64(group*frameGroup+i))
			if _, err := sender.Write(payload[:]); err != nil {
				return err
			}
		}
	}
	return nil
}

// verify requires one frame per datagram, preserving order from the first to the last.
func (m *measuredLoopback) verify(ctx context.Context, port int, sent <-chan error, pattern udpPattern) (result error) {
	var live recordDigest
	if m.digest != nil {
		live = newRecordDigest()
		defer func() { m.digest <- live.sum.Sum(nil) }()
	}
	var payloadErr error
	var previous store.Packet
	i := 0
	defer func() {
		result = captureOutcome(i, workloadFrames, result)
	}()
	for i < workloadFrames {
		select {
		case <-ctx.Done():
			return fmt.Errorf("captured %d: %w", i, ctx.Err())
		case err := <-sent:
			if err != nil {
				return err
			}
			sent = nil
		case p, ok := <-m.Live.Packets():
			if !ok || p.Proto != store.ProtoUDP || int(p.DstPort) != port || len(p.Raw) < frameBytes {
				return fmt.Errorf("unexpected capture at %d", i)
			}
			payload := p.Raw[len(p.Raw)-frameBytes:]
			seq := binary.BigEndian.Uint64(payload[frameBytes-sequenceBytes:])
			if seq != testsupport.Count(i) {
				kernel, device, available := m.CaptureDrops()
				return fmt.Errorf("expected sequence %d got %d, kernel %d device %d available %t", i, seq, kernel, device, available)
			}
			// Continue draining after a mismatch so the archive and PTY still see the full load.
			if !pattern.matches(payload, seq) && payloadErr == nil {
				payloadErr = fmt.Errorf("unexpected live payload at sequence %d", seq)
			}
			if m.digest != nil {
				if err := live.add(p); err != nil {
					return err
				}
			}
			select {
			case m.verified <- p:
			case <-ctx.Done():
				return ctx.Err()
			}
			if m.samples != nil && i%historyStride == 0 {
				if m.pressure != nil {
					m.pressure <- struct{}{}
				}
				if i > 0 {
					m.live.requests <- historyRequest{target: previous, requested: time.Now()}
				}
				previous = p
				m.samples <- p
			}
			i++
		}
	}
	if sent != nil {
		return errors.Join(payloadErr, <-sent)
	}
	return payloadErr
}

// checkFullArchive requires the complete ordered payload sequence after the timed barriers.
func (pattern udpPattern) checkFullArchive(t *testing.T, reader *store.ArchiveReader, started time.Time, elapsed time.Duration, expected []byte) {
	count, err := pattern.verifyFullUDP(reader, started, retainedEnd(started, captureDuration, elapsed), workloadFrames, expected)
	if err != nil {
		t.Fatalf("reopened %d of %d frames: %v", count, workloadFrames, err)
	}
	t.Logf("reopened all %d frames", count)
}
