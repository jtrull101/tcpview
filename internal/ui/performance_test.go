//go:build performance

package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const (
	sampleCount   = 2048
	batchFrames   = 512
	targetRate    = 100000
	drainDeadline = 5 * time.Second
	archiveBudget = 32 << 20
	segmentBudget = 4 << 20
	heapBudget    = 128 << 20
)

// TestRewindNavigationStress keeps the original per-terminal budget under CPU and allocation pressure.
func TestRewindNavigationStress(t *testing.T) {
	t.Parallel()
	const terminals = 32
	for i := range terminals {
		t.Run(fmt.Sprintf("terminal-%02d", i), func(t *testing.T) {
			t.Parallel()
			m, _ := update(t, NewModelWithSource("eth0", nil), tea.WindowSizeMsg{Width: 140, Height: 40})
			measureRewindRefresh(t, m)
		})
	}
}

// TestArchivePerformance contrasts writer-paced input with unrestricted bursts on the same filesystem.
func TestArchivePerformance(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		paced bool
	}{
		{"sustained", true}, {"burst", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			measureArchive(t, tc.paced)
		})
	}
}

// measureArchive samples the process heap and rendered responses while one pipeline persists evictions.
func measureArchive(t *testing.T, paced bool) {
	t.Helper()
	a, err := store.NewArchive(store.ArchiveOptions{Dir: t.TempDir(), MaxFileBytes: segmentBudget, MaxTotalBytes: archiveBudget})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	m := NewModelWithSource("eth0", newFakeSource())
	frame := samplePacket(1)
	frame.Time = time.Unix(1700000000, 0)
	frame.Length = frameBytes
	next := func() store.Packet {
		frame.Time = frame.Time.Add(time.Microsecond)
		frame.Raw = make([]byte, frameBytes)
		return frame
	}
	for range ringCapacity {
		m.ring.Add(next())
	}
	drained := make(chan struct{}, 1)
	var writes uint64
	m.pipeline = capture.NewPipeline(m.ring, func(batch []store.Packet) (uint64, error) {
		failed, err := a.WriteBatch(batch)
		writes += uint64(len(batch)) - failed
		if paced && err == nil && writes%batchFrames == 0 {
			drained <- struct{}{}
		}
		return failed, err
	})
	input := make(chan store.Packet)
	done := make(chan struct{})
	go func(p *capture.Pipeline) { defer close(done); p.Run(input) }(m.pipeline)
	defer func() {
		if input != nil {
			close(input)
			<-done
		}
	}()
	var latencies [sampleCount]time.Duration
	var peak uint64
	start := time.Now()
	for i := range sampleCount {
		for range batchFrames {
			input <- next()
		}
		before := time.Now()
		m, _ = update(t, m, tickMsg(before))
		m, _ = update(t, m, keyMsg("up"))
		view := m.View()
		latencies[i] = time.Since(before)
		if !strings.Contains(view, "received") || m.table.Cursor() != ringCapacity-2 {
			t.Fatalf("sample %d did not render navigation", i)
		}
		if paced {
			select {
			case <-drained:
			case <-time.After(drainDeadline):
				t.Fatalf("archive batch did not drain: %+v", m.pipeline.Progress())
			}
		}
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		peak = max(peak, stats.HeapAlloc)
	}
	finish := time.Now()
	close(input)
	<-done
	input = nil
	elapsed := time.Since(start)
	disk, err := a.TotalBytes()
	if err != nil {
		t.Fatal(err)
	}
	stats := m.pipeline.Progress()
	slices.Sort(latencies[:])
	p95, p99 := latencies[(sampleCount*95-1)/100], latencies[(sampleCount*99-1)/100]
	const count = sampleCount * batchFrames
	t.Logf("input %.0f frames/s drained %.0f writes/s written %d dropped %d heap %d disk %d p95 %v p99 %v elapsed %v", count/finish.Sub(start).Seconds(), float64(writes)/elapsed.Seconds(), writes, stats.Dropped, peak, disk, p95, p99, elapsed)
	if stats.Received != uint64(count) || stats.Pending != 0 || stats.Failed != 0 || writes+stats.Dropped != count || writes == 0 || paced && stats.Dropped != 0 {
		t.Errorf("accounting %+v writes %d", stats, writes)
	}
	if paced && float64(writes)/elapsed.Seconds() < targetRate {
		t.Error("below 100,000 archived frames per second")
	}
	if disk <= 0 || disk > archiveBudget || peak > heapBudget || p95 >= renderInterval || p99 > 2*renderInterval {
		t.Error("resource or latency budget exceeded")
	}
}

// tcpFrameSource returns a frame valid until the next call on the same source.
type tcpFrameSource func(uint64) ([]byte, error)

// tcpFrames serializes a fixed TCP fixture or independently reproducible bodies with fresh checksums.
func tcpFrames(t *testing.T, entropy bool) tcpFrameSource {
	t.Helper()
	eth := &layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}, EthernetType: layers.EthernetTypeIPv4}
	ip := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: net.IPv4(10, 0, 0, 1), DstIP: net.IPv4(10, 0, 0, 2)}
	tcp := &layers.TCP{SrcPort: 1234, DstPort: 443, ACK: true}
	if err := tcp.SetNetworkLayerForChecksum(ip); err != nil {
		t.Fatal(err)
	}
	buf := gopacket.NewSerializeBuffer()
	opts := gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}
	var body [frameBytes]byte
	serialize := func(sequence uint64) ([]byte, error) {
		if entropy {
			entropyUDP.fill(&body, sequence)
		}
		err := gopacket.SerializeLayers(buf, opts, eth, ip, tcp, gopacket.Payload(body[:]))
		return buf.Bytes(), err
	}
	if entropy {
		return serialize
	}
	raw, err := serialize(0)
	if err != nil {
		t.Fatal(err)
	}
	return func(uint64) ([]byte, error) { return raw, nil }
}

// TestTargetRate schedules input independently of storage, with a separate UI event every render interval.
func TestTargetRate(t *testing.T) {
	t.Parallel()
	measureTargetRate(t, t.TempDir(), false, store.ArchiveOptions{})
}

// TestBinaryTargetRate applies the unchanged throughput and UI budgets to binary archives.
func TestBinaryTargetRate(t *testing.T) {
	t.Parallel()
	measureTargetRate(t, t.TempDir(), false, store.ArchiveOptions{Binary: true})
}

// TestRetentionTargetRate requires a gapless retained suffix after sustained rotation.
func TestRetentionTargetRate(t *testing.T) {
	t.Parallel()
	measureTargetRate(t, t.TempDir(), false, store.ArchiveOptions{Binary: true, MaxFileBytes: segmentBudget, MaxTotalBytes: archiveBudget})
}

// TestEntropyRetentionTargetRate detects stale payloads even when every timestamp survives.
func TestEntropyRetentionTargetRate(t *testing.T) {
	t.Parallel()
	measureTargetRate(t, t.TempDir(), true, store.ArchiveOptions{Binary: true, MaxFileBytes: segmentBudget, MaxTotalBytes: archiveBudget})
}

// TestMixedRetentionTargetRate preserves neighboring exports during high-entropy rotation.
func TestMixedRetentionTargetRate(t *testing.T) {
	t.Parallel()
	const exports = 4096
	dir := t.TempDir()
	paths := make([]string, exports)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("tcpview-%06d.pcapng", i))
		if err := os.WriteFile(paths[i], nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, path := range paths {
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
				t.Fatalf("unrelated file changed %s: %v", path, err)
			}
		}
	})
	measureTargetRate(t, dir, true, store.ArchiveOptions{Binary: true, MaxFileBytes: segmentBudget, MaxTotalBytes: archiveBudget})
}

// measureTargetRate includes decoding, archive drain and scheduled UI events.
func measureTargetRate(t *testing.T, dir string, entropy bool, opts store.ArchiveOptions) {
	t.Helper()
	const count = workloadFrames
	const duration = captureDuration
	source := tcpFrames(t, entropy)
	raw, err := source(0)
	if err != nil {
		t.Fatal(err)
	}
	session := store.NewArchiveSession()
	opts.Dir, opts.Session = dir, session
	writer, err := store.NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	})
	m := NewModelWithSource("eth0", newFakeSource())
	m.EnableArchive(writer, session.Reader(dir))
	archive := m.archive
	var slowest time.Duration
	var submitted int
	m.pipeline = capture.NewPipeline(m.ring, func(batch []store.Packet) (uint64, error) {
		started := time.Now()
		failed, err := archive.WriteBatch(batch)
		elapsed := time.Since(started)
		submitted += len(batch)
		slowest = max(slowest, elapsed)
		if elapsed > renderInterval/4 {
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				t.Error(readErr)
			}
			t.Logf("slow batch at %d frames: %v, %d segments", submitted, elapsed, len(entries))
		}
		return failed, err
	})
	input := make(chan store.Packet, 1024)
	done := make(chan struct{})
	go func(p *capture.Pipeline) { defer close(done); p.Run(input) }(m.pipeline)
	start := time.Now()
	decodeErr := offerTCP(t.Context(), start, source, input)
	var responses [refreshes]time.Duration
	for i := range refreshes {
		arrival := start.Add(time.Duration(i)*renderInterval + renderInterval/2)
		<-time.After(time.Until(arrival))
		m, _ = update(t, m, tickMsg(arrival))
		m, _ = update(t, m, keyMsg("up"))
		view := m.View()
		responses[i] = time.Since(arrival)
		if (i+1)%int(time.Second/renderInterval) == 0 {
			t.Logf("second %d: %+v", (i+1)/int(time.Second/renderInterval), m.pipeline.Progress())
		}
		if !strings.Contains(view, "received") || m.table.Cursor() != ringCapacity-2 {
			t.Errorf("navigation failed on refresh %d", i)
		}
	}
	<-done
	if m.ring.Len() != ringCapacity || submitted+ringCapacity != count {
		t.Errorf("expected %d frames, got %d submitted to storage and %d resident", count, submitted, m.ring.Len())
	}
	if err := m.resetRing(); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	// A missed rate or a queue drop must not hide an independent retained-data failure.
	if opts.MaxTotalBytes != 0 {
		defer checkRetainedTCP(t, writer, session.Reader(dir), start, tcpFrames(t, entropy))
	}
	checkAcknowledged(t, writer, elapsed)
	if err := <-decodeErr; err != nil {
		t.Fatal(err)
	}
	stats := m.pipeline.Progress()
	t.Logf("slowest batch %v, %d submitted", slowest, submitted)
	slices.Sort(responses[:])
	p95 := responses[(refreshes*95-1)/100]
	t.Logf("%d TCP frames, %d bytes/frame, %.0f frames/s including drain, p95 %v, elapsed %v, %+v", count, len(raw), float64(count)/elapsed.Seconds(), p95, elapsed, stats)
	if stats.Received != uint64(count) || stats.Loss() != nil || stats.Pending != 0 || elapsed > duration || p95 >= renderInterval {
		t.Fatal("capture target missed")
	}
}

// checkAcknowledged counts the entire workload, including batches evicted before readback.
func checkAcknowledged(t *testing.T, writer *store.Archive, elapsed time.Duration) {
	t.Helper()
	acknowledged := writer.Acknowledged()
	t.Logf("archive acknowledged %d records, %.0f records/s including shutdown", acknowledged, float64(acknowledged)/elapsed.Seconds())
	if acknowledged != uint64(workloadFrames) {
		t.Errorf("archive count mismatch: got %d want %d", acknowledged, workloadFrames)
	}
}

// checkRetainedTCP verifies disk usage and every frame recovered by a fresh session reader.
func checkRetainedTCP(t *testing.T, writer *store.Archive, reader *store.ArchiveReader, start time.Time, source tcpFrameSource) {
	t.Helper()
	size, err := writer.TotalBytes()
	if err != nil || size > archiveBudget || size < archiveBudget-segmentBudget {
		t.Fatalf("retained %d bytes: %v", size, err)
	}
	packets, err := reader.Range(start, start.Add(captureDuration))
	if err != nil || len(packets) <= ringCapacity || len(packets) >= workloadFrames {
		t.Fatalf("retained %d packets: %v", len(packets), err)
	}
	first := workloadFrames - len(packets)
	for i, p := range packets {
		raw, err := source(testsupport.Count(first + i))
		if err != nil {
			t.Fatal(err)
		}
		if !p.Time.Equal(frameTimestamp(start, first+i)) || !bytes.Equal(p.Raw, raw) {
			t.Fatalf("unexpected retained frame at sequence %d", first+i)
		}
	}
	t.Logf("reopened %d bytes, retained sequences %d through %d", size, first, workloadFrames-1)
}

// frameTimestamp assigns a unique capture time at the offered rate for replay verification.
func frameTimestamp(start time.Time, sequence int) time.Time {
	return start.Add(time.Duration(sequence) * time.Second / offeredRate)
}

// Offer 5% above the required rate to include scheduling and final drain in the budget.
const offeredRate = 105000
const frameGroup = 250
const workloadFrames = targetRate * int(captureDuration/time.Second)
const groupCadence = frameGroup * time.Second / offeredRate
const refreshes = int(time.Duration(workloadFrames/frameGroup) * groupCadence / renderInterval)

// offerTCP sends a fixed-rate sequence to a receiver that owns the input until EOF.
func offerTCP(ctx context.Context, start time.Time, source tcpFrameSource, input chan<- store.Packet) <-chan error {
	decodeErr := make(chan error, 1)
	go func() {
		defer close(input)
		defer close(decodeErr)
		// Absolute release times preserve offered load when the scheduler falls behind.
		for i := range workloadFrames / frameGroup {
			release := start.Add(time.Duration(i) * groupCadence)
			<-time.After(time.Until(release))
			for j := range frameGroup {
				raw, err := source(uint64(i*frameGroup + j))
				if err != nil {
					decodeErr <- err
					return
				}
				frame := gopacket.NewPacket(raw, layers.LayerTypeEthernet, gopacket.Default)
				frame.Metadata().Timestamp = frameTimestamp(start, i*frameGroup+j)
				packet, err := capture.Decode(frame, "eth0")
				if err != nil {
					decodeErr <- err
					return
				}
				packet.LinkType, packet.HasLinkType = uint16(layers.LinkTypeEthernet), true
				select {
				case input <- packet:
				case <-ctx.Done():
					decodeErr <- ctx.Err()
					return
				}
			}
		}
	}()
	return decodeErr
}

// TestTCPFrameSource checks independent sequence identity and valid checksums after buffer reuse.
func TestTCPFrameSource(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		entropy bool
	}{{"zero", false}, {"entropy", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source := tcpFrames(t, tc.entropy)
			var previous []byte
			for _, sequence := range []uint64{0, 1, uint64(workloadFrames - 1)} {
				raw, err := source(sequence)
				if err != nil {
					t.Fatal(err)
				}
				packet := gopacket.NewPacket(raw, layers.LayerTypeEthernet, gopacket.Default)
				ip := packet.Layer(layers.LayerTypeIPv4).(*layers.IPv4)
				tcp := packet.Layer(layers.LayerTypeTCP).(*layers.TCP)
				if err := tcp.SetNetworkLayerForChecksum(ip); err != nil {
					t.Fatal(err)
				}
				if err, result := tcp.VerifyChecksum(); err != nil || !result.Valid {
					t.Fatalf("checksum at %d: %+v %v", sequence, result, err)
				}
				if len(tcp.Payload) != frameBytes {
					t.Fatal(len(tcp.Payload))
				}
				if tc.entropy {
					const end = frameBytes - sequenceBytes
					body := tcp.Payload[:end]
					if binary.BigEndian.Uint64(tcp.Payload[end:]) != sequence || bytes.Equal(previous, body) {
						t.Fatalf("wrong payload at %d", sequence)
					}
					previous = body
				} else if !bytes.Equal(tcp.Payload, make([]byte, frameBytes)) {
					t.Fatal("fixed payload changed")
				}
			}
		})
	}
}

// TestRewindPreviewLoad measures key-to-View while the first archive write holds up a full queue.
func TestRewindPreviewLoad(t *testing.T) {
	t.Parallel()
	measureRewindPreview(t, capture.DefaultQueue, capture.ArchiveQueueCapacity)
}

// TestBufferedRewindPreviewLoad checks navigation at the intermediate HDD queue limit.
func TestBufferedRewindPreviewLoad(t *testing.T) {
	t.Parallel()
	const capacity = 125_000
	measureRewindPreview(t, capture.BufferedQueue, capacity)
}

// TestLargeRewindPreviewLoad checks a full million-frame backlog through the rendered model.
func TestLargeRewindPreviewLoad(t *testing.T) {
	t.Parallel()
	const capacity = 1_000_000
	measureRewindPreview(t, capture.LargeQueue, capacity)
}

// measureRewindPreview keeps the write outstanding through every key and checks the final drain.
func measureRewindPreview(t *testing.T, profile capture.QueueProfile, capacity int) {
	t.Helper()
	m, _ := archivedModelWithFormat(t, true)
	m.ring = store.NewRing(1, 0)
	release, entered, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	input := make(chan store.Packet)
	first := true
	archive := m.archive
	pipeline := new(capture.ArchiveGaps).Pipeline(m.ring, func(batch []store.Packet) (uint64, error) {
		if first {
			first = false
			close(entered)
			<-release
		}
		return archive.WriteBatch(batch)
	}, profile)
	m.pipeline = pipeline
	frame := samplePacket(1)
	frame.Raw = make([]byte, frameBytes)
	frame.Time = time.Now().Add(-rewindStep)
	const trials = 20
	queued := capacity + 1
	scenario := chaos.Builder{
		Name: "blocked disk at capacity",
		Faults: []chaos.Fault{{Inject: func() {
			go func() { defer close(done); pipeline.Run(input) }()
			input <- frame
			input <- frame
			<-entered
			for range capacity - 1 {
				input <- frame
			}
			// Move the last matching frame into the final free queue slot.
			input <- samplePacket(2)
			close(input)
		}, Remediate: func() { close(release); <-done }}},
		During: []func(*testing.T){func(t *testing.T) {
			var durations [trials]time.Duration
			marker := fmt.Sprintf("(%d packets shown)", queued)
			for i := range trials {
				if profile != capture.DefaultQueue {
					// Anchor repeated scrubs to the fixture even if setup outlasts the rewind window.
					m.timeline = timelineState{active: true, at: frame.Time.Add(rewindStep)}
				}
				start := time.Now()
				m, _ = update(t, m, keyMsg("left"))
				view := m.View()
				durations[i] = time.Since(start)
				if !strings.Contains(view, marker) || !strings.Contains(view, "loading history") {
					t.Fatalf("incomplete preview: %s", view)
				}
				m, _ = update(t, m, keyMsg("L"))
			}
			slices.Sort(durations[:])
			const rank = (trials*95 - 1) / 100
			t.Logf("%d queued frames, key through View p95 %v", queued, durations[rank])
			if durations[rank] >= renderInterval {
				t.Fatal("preview latency exceeded budget")
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if stats := pipeline.Progress(); stats.Dropped != 0 || stats.Pending != 0 || stats.Failed != 0 || archive.Acknowledged() != testsupport.Count(queued) {
				t.Fatalf("unexpected drain: %+v, acknowledged %d", stats, archive.Acknowledged())
			}
		}},
	}
	scenario.Build()(t)
}
