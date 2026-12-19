//go:build performance

package ui

import (
	"context"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

const (
	sampleCount   = 2048
	batchFrames   = 512
	frameBytes    = 1024
	targetRate    = 100000
	drainDeadline = 5 * time.Second
	archiveBudget = 32 << 20
	segmentBudget = 4 << 20
	heapBudget    = 128 << 20
)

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
	defer a.Close()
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

// payloadFrame serializes a valid Ethernet/IPv4/TCP frame carrying exactly one KiB of application data.
func payloadFrame(t *testing.T) []byte {
	t.Helper()
	eth := &layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}, EthernetType: layers.EthernetTypeIPv4}
	ip := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: net.IPv4(10, 0, 0, 1), DstIP: net.IPv4(10, 0, 0, 2)}
	tcp := &layers.TCP{SrcPort: 1234, DstPort: 443, ACK: true}
	if err := tcp.SetNetworkLayerForChecksum(ip); err != nil {
		t.Fatal(err)
	}
	buf := gopacket.NewSerializeBuffer()
	opts := gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}
	if err := gopacket.SerializeLayers(buf, opts, eth, ip, tcp, gopacket.Payload(make([]byte, frameBytes))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestTargetRate schedules input independently of storage, with a separate UI event every render interval.
func TestTargetRate(t *testing.T) {
	t.Parallel()
	measureTargetRate(t, false)
}

// TestBinaryTargetRate applies the unchanged throughput and UI budgets to binary archives.
func TestBinaryTargetRate(t *testing.T) {
	t.Parallel()
	measureTargetRate(t, true)
}

// measureTargetRate includes decoding, archive drain and scheduled UI events.
func measureTargetRate(t *testing.T, binary bool) {
	t.Helper()
	const count = workloadFrames
	const duration = captureDuration
	raw := payloadFrame(t)
	dir := t.TempDir()
	session := store.NewArchiveSession()
	writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: session, Binary: binary})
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
	var committed int
	m.pipeline = capture.NewPipeline(m.ring, func(batch []store.Packet) (uint64, error) {
		started := time.Now()
		failed, err := archive.WriteBatch(batch)
		elapsed := time.Since(started)
		committed += len(batch)
		slowest = max(slowest, elapsed)
		if elapsed > renderInterval/4 {
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				t.Error(readErr)
			}
			t.Logf("slow batch at %d frames: %v, %d segments", committed, elapsed, len(entries))
		}
		return failed, err
	})
	input := make(chan store.Packet, 1024)
	done := make(chan struct{})
	go func(p *capture.Pipeline) { defer close(done); p.Run(input) }(m.pipeline)
	start := time.Now()
	decodeErr := offerTCP(t.Context(), start, raw, input)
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
	if m.ring.Len() != ringCapacity || committed+ringCapacity != count {
		t.Errorf("expected %d frames, got %d submitted to storage and %d resident", count, committed, m.ring.Len())
	}
	if err := m.resetRing(); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if err := <-decodeErr; err != nil {
		t.Fatal(err)
	}
	stats := m.pipeline.Progress()
	t.Logf("slowest batch %v, %d committed", slowest, committed)
	slices.Sort(responses[:])
	p95 := responses[(refreshes*95-1)/100]
	t.Logf("%d TCP frames, %d bytes/frame, %.0f frames/s including drain, p95 %v, elapsed %v, %+v", count, len(raw), float64(count)/elapsed.Seconds(), p95, elapsed, stats)
	if stats.Received != uint64(count) || stats.Loss() != nil || stats.Pending != 0 || elapsed > duration || p95 >= renderInterval {
		t.Fatal("capture target missed")
	}
}

// Offer 5% above the required rate to include scheduling and final drain in the budget.
const offeredRate = 105000
const captureDuration = 10 * time.Second
const frameGroup = 250
const workloadFrames = targetRate * int(captureDuration/time.Second)
const groupCadence = frameGroup * time.Second / offeredRate
const refreshes = int(time.Duration(workloadFrames/frameGroup) * groupCadence / renderInterval)

// offerTCP sends a fixed-rate sequence to a receiver that owns the input until EOF.
func offerTCP(ctx context.Context, start time.Time, raw []byte, input chan<- store.Packet) <-chan error {
	decodeErr := make(chan error, 1)
	go func() {
		defer close(input)
		defer close(decodeErr)
		// Absolute release times preserve offered load when the scheduler falls behind.
		for i := range workloadFrames / frameGroup {
			release := start.Add(time.Duration(i) * groupCadence)
			<-time.After(time.Until(release))
			for range frameGroup {
				frame := gopacket.NewPacket(raw, layers.LayerTypeEthernet, gopacket.Default)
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
