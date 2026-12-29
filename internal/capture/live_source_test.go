package capture

import (
	"bytes"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcap"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// fakePacketDataSource is a gopacket.PacketDataSource double standing in
// for a real *pcap.Handle, so Live's read loop is unit-testable without a
// libpcap handle (which needs CAP_NET_RAW/root to open) - mirrors the fake
// command runner approach used in internal/remote.
type fakePacketDataSource struct {
	mu      sync.Mutex
	packets [][]byte
	idx     int
	// afterErr is returned once packets is exhausted. io.EOF (the zero
	// value) means "clean end of stream", matching a finite pcap file.
	afterErr error
	// blockForever makes ReadPacketData block until blockRelease closes,
	// simulating a live interface with no more traffic right now.
	blockForever bool
	blockRelease chan struct{}
}

func (f *fakePacketDataSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	f.mu.Lock()
	if f.idx < len(f.packets) {
		d := f.packets[f.idx]
		f.idx++
		f.mu.Unlock()
		return d, gopacket.CaptureInfo{Timestamp: time.Now(), Length: len(d), CaptureLength: len(d)}, nil
	}
	block, release := f.blockForever, f.blockRelease
	err := f.afterErr
	f.mu.Unlock()

	if block {
		<-release
		return nil, gopacket.CaptureInfo{}, io.EOF
	}
	if err == nil {
		err = io.EOF
	}
	return nil, gopacket.CaptureInfo{}, err
}

func ethTCPFrame(t *testing.T) []byte {
	t.Helper()
	return serializeTCPBytes(t)
}

// --- positive ---

func TestLiveFromSource_DecodesAllPackets(t *testing.T) {
	t.Parallel()
	frame := ethTCPFrame(t)
	src := &fakePacketDataSource{packets: [][]byte{frame, frame, frame}}

	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	defer testsupport.Cleanup(t, l.Close)

	got := 0
	deadline := time.After(5 * time.Second)
	for got < 3 {
		select {
		case p, ok := <-l.Packets():
			if !ok {
				t.Fatalf("Packets() closed after %d/3 packets", got)
			}
			if p.Proto == "" {
				t.Fatal("decoded packet has empty Proto")
			}
			if !p.HasLinkType || p.LinkType != uint16(layers.LinkTypeEthernet) {
				t.Fatalf("packet link type = %d (known=%v), want Ethernet recorded for export", p.LinkType, p.HasLinkType)
			}
			got++
		case <-deadline:
			t.Fatalf("timed out after %d/3 packets", got)
		}
	}
}

func TestLiveFromSource_ErrorsChannelIsAccessible(t *testing.T) {
	t.Parallel()
	src := &fakePacketDataSource{}
	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	defer testsupport.Cleanup(t, l.Close)
	if l.Errors() == nil {
		t.Fatal("Errors() returned a nil channel")
	}
}

func TestLiveFromSource_CallsCloseFn(t *testing.T) {
	t.Parallel()
	src := &fakePacketDataSource{}
	called := make(chan struct{})
	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", func() { close(called) })

	if err := l.Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("closeFn was not called")
	}
}

// --- negative ---

func TestLiveFromSource_CleanEOFClosesChannelsWithoutError(t *testing.T) {
	t.Parallel()
	src := &fakePacketDataSource{} // empty, immediate EOF
	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	defer testsupport.Cleanup(t, l.Close)

	select {
	case _, ok := <-l.Packets():
		if ok {
			t.Fatal("expected Packets() to be closed on EOF, got a value instead")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Packets() to close on EOF")
	}
}

func TestLiveFromSource_ReadErrorClosesChannels(t *testing.T) {
	t.Parallel()
	// gopacket's packetsToChannel only stops retrying on a specific
	// allowlist of "unrecoverable" errors (io.ErrUnexpectedEOF among them) -
	// an arbitrary error type gets retried forever instead, which is a real
	// gopacket characteristic worth documenting here rather than a bug in
	// this package. Use a recognized one so this test actually exercises
	// the close-on-error path.
	src := &fakePacketDataSource{afterErr: io.ErrUnexpectedEOF}
	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	defer testsupport.Cleanup(t, l.Close)

	select {
	case _, ok := <-l.Packets():
		if ok {
			t.Fatal("expected Packets() to be closed on a read error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Packets() to close on a read error")
	}
}

func TestLiveFromSource_NilCloseFnDoesNotPanic(t *testing.T) {
	t.Parallel()
	src := &fakePacketDataSource{}
	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	if err := l.Close(); err != nil {
		t.Fatalf("Close() with nil closeFn error: %v", err)
	}
}

// --- load ---

func TestLiveFromSource_Load_ManyPackets(t *testing.T) {
	t.Parallel()
	frame := ethTCPFrame(t)
	const n = 20_000
	frames := make([][]byte, n)
	for i := range frames {
		frames[i] = frame
	}
	src := &fakePacketDataSource{packets: frames}
	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	defer testsupport.Cleanup(t, l.Close)

	got := 0
	deadline := time.After(30 * time.Second)
	for got < n {
		select {
		case _, ok := <-l.Packets():
			if !ok {
				t.Fatalf("Packets() closed early after %d/%d", got, n)
			}
			got++
		case <-deadline:
			t.Fatalf("timed out after %d/%d packets", got, n)
		}
	}
}

// --- stress ---

func TestLiveFromSource_Stress_CloseReturnsPromptlyEvenIfSourceIsBlocked(t *testing.T) {
	t.Parallel()
	src := &fakePacketDataSource{blockForever: true, blockRelease: make(chan struct{})}
	defer close(src.blockRelease) // avoid leaking the fake source's goroutine past the test

	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)

	// loop()'s own select races <-l.done against the packet channel, so
	// Close() must return promptly even though the underlying source never
	// unblocks on its own - real production additionally wires closeFn to
	// handle.Close() to unstick the OS-level read too, but the caller-facing
	// Close() shouldn't depend on that to avoid hanging.
	closeDone := make(chan struct{})
	go func() {
		testsupport.Cleanup(t, l.Close)
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Close() did not return promptly while the underlying source was blocked")
	}
}

// --- chaos ---

func TestLiveFromSource_Chaos_RapidOpenCloseCycles(t *testing.T) {
	t.Parallel()
	frame := ethTCPFrame(t)
	for i := 0; i < 100; i++ {
		src := &fakePacketDataSource{packets: [][]byte{frame}}
		l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
		if err := l.Close(); err != nil {
			t.Fatalf("iteration %d: Close() error: %v", i, err)
		}
		// Closing immediately after opening races the loop goroutine against
		// done being closed - just confirm no panic/hang across many cycles.
	}
}

func TestLiveFromSource_Chaos_GarbageDataDoesNotStallDecoding(t *testing.T) {
	t.Parallel()
	frame := ethTCPFrame(t)
	packets := [][]byte{
		{0x00}, // too short to decode meaningfully
		{},
		frame,
		{0xFF, 0xFF, 0xFF, 0xFF},
		frame,
	}
	src := &fakePacketDataSource{packets: packets}
	l := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	defer testsupport.Cleanup(t, l.Close)

	// Garbage frames should never reach Decode as an error (Decode only
	// errors on a literal nil gopacket.Packet - see decode.go) so every
	// entry, garbage or not, should surface as a packet; just confirm we
	// drain the full count without the loop stalling or panicking.
	got := 0
	deadline := time.After(5 * time.Second)
	for got < len(packets) {
		select {
		case _, ok := <-l.Packets():
			if !ok {
				t.Fatalf("Packets() closed early after %d/%d", got, len(packets))
			}
			got++
		case <-deadline:
			t.Fatalf("timed out after %d/%d packets", got, len(packets))
		}
	}
}

// countedSource exposes libpcap-compatible counters on an otherwise finite packet source.
type countedSource struct {
	*fakePacketDataSource
	calls atomic.Int64
}

// Stats counts handle queries and reports distinct loss values.
func (s *countedSource) Stats() (*pcap.Stats, error) {
	s.calls.Add(1)
	return &pcap.Stats{PacketsDropped: 9, PacketsIfDropped: 4}, nil
}

// TestLiveCaptureDrops checks the initial sample without a terminal or privileged device.
func TestLiveCaptureDrops(t *testing.T) {
	t.Parallel()
	const frames = 10000
	const decodeBudget = 5 * time.Second
	src := &countedSource{fakePacketDataSource: &fakePacketDataSource{packets: make([][]byte, frames)}}
	frame := ethTCPFrame(t)
	for i := range src.packets {
		src.packets[i] = frame
	}
	start := time.Now()
	live := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
	count := 0
	for range live.Packets() {
		count++
	}
	if elapsed := time.Since(start); elapsed > decodeBudget {
		t.Fatalf("decode took %v, budget %v", elapsed, decodeBudget)
	}
	kernel, device, ok := live.CaptureDrops()
	if count != frames || !ok || kernel != 9 || device != 4 || src.calls.Load() != 1 {
		t.Fatalf("frames=%d kernel=%d device=%d available=%v queries=%d", count, kernel, device, ok, src.calls.Load())
	}
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestDropSampling verifies coalescing, error recovery and safety after shutdown.
func TestDropSampling(t *testing.T) {
	t.Parallel()
	l := &Live{done: make(chan struct{})}
	var calls int
	reader := statsReader{live: l, source: &fakePacketDataSource{}, stats: func() (*pcap.Stats, error) {
		calls++
		if calls == 2 {
			return &pcap.Stats{PacketsDropped: 99}, errors.New("unavailable")
		}
		return &pcap.Stats{PacketsDropped: calls}, nil
	}}
	if _, _, ok := l.CaptureDrops(); ok {
		t.Fatal("no first sample yet")
	}
	const readers = 16
	var wg sync.WaitGroup
	for range readers {
		wg.Go(func() {
			for range 1000 {
				l.CaptureDrops()
			}
		})
	}
	wg.Wait()
	for _, tc := range []struct {
		kernel    int
		available bool
	}{{1, true}, {0, false}, {3, true}} {
		if _, _, err := reader.ReadPacketData(); !errors.Is(err, io.EOF) {
			t.Fatalf("read: %v", err)
		}
		k, d, ok := l.CaptureDrops()
		if k != tc.kernel || d != 0 || ok != tc.available {
			t.Fatalf("got %d %d %v, want %+v", k, d, ok, tc)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	reader.sampleDrops()
	if calls != 3 {
		t.Fatalf("got %d samples, want 3", calls)
	}
}

// TestLiveSaturatedShutdown requires the producer to exit even when neither queue drains.
func TestLiveSaturatedShutdown(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const burst = 4096
		frame := ethTCPFrame(t)
		src := &fakePacketDataSource{packets: make([][]byte, burst)}
		for i := range src.packets {
			src.packets[i] = frame
		}
		live := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
		synctest.Wait()
		if len(live.packets) != cap(live.packets) || src.idx == burst {
			t.Fatal("expected backpressure before end of input")
		}
		if err := live.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

// TestLiveFrameOwnership verifies that owned source bytes survive later reads and handle closure.
func TestLiveFrameOwnership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		payload []byte
	}{
		{"short", []byte("tcpview")},
		{"one KiB", bytes.Repeat([]byte{0x5a}, 1<<10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first := tcpWithPayload(t, tc.payload)
			next := tcpWithPayload(t, []byte("next"))
			source := &countedSource{fakePacketDataSource: &fakePacketDataSource{
				packets:      [][]byte{bytes.Clone(first), bytes.Clone(next)},
				blockForever: true, blockRelease: make(chan struct{}),
			}}
			var live *Live
			var saved store.Packet
			scenario := chaos.Builder{
				Name: "hold end of input after delivering both buffers",
				Faults: []chaos.Fault{{
					Inject: func() {
						live = newLiveFromSource(source, layers.LinkTypeEthernet, "eth0", nil)
						t.Cleanup(func() {
							if err := live.Close(); err != nil {
								t.Error(err)
							}
						})
					},
					Remediate: func() { close(source.blockRelease) },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					saved = <-live.Packets()
					if saved.Proto != store.ProtoTCP || saved.Time.IsZero() || saved.Length != len(first) || !bytes.Equal(saved.Raw, first) {
						t.Fatal("first live frame changed")
					}
					other := <-live.Packets()
					if !bytes.Equal(other.Raw, next) {
						t.Fatal("next live frame changed")
					}
					if &saved.Raw[0] != &source.packets[0][0] || &other.Raw[0] != &source.packets[1][0] {
						t.Fatal("copied an owned live frame")
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if _, ok := <-live.Packets(); ok {
						t.Fatal("unexpected frame after end of input")
					}
					if err := live.Close(); err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(saved.Raw, first) || source.calls.Load() != 1 {
						t.Fatal("lost frame or capture statistics at shutdown")
					}
				}},
			}
			scenario.Build()(t)
		})
	}
}

// benchmarkFrames models libpcap's independent allocation for every successful read.
type benchmarkFrames struct {
	frame []byte
	left  int
}

// ReadPacketData returns stable, caller-owned bytes until the benchmark finishes.
func (s *benchmarkFrames) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	if s.left == 0 {
		return nil, gopacket.CaptureInfo{}, io.EOF
	}
	s.left--
	return bytes.Clone(s.frame), gopacket.CaptureInfo{Timestamp: time.Now(), Length: len(s.frame), CaptureLength: len(s.frame)}, nil
}

// BenchmarkLiveDecode measures the path from an allocating packet source to a drained receiver.
func BenchmarkLiveDecode(b *testing.B) {
	for _, tc := range []struct {
		name    string
		payload []byte
	}{
		{"short", []byte("hello world")},
		{"one KiB", make([]byte, 1<<10)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			frame := tcpWithPayload(b, tc.payload)
			src := &benchmarkFrames{frame: frame, left: b.N}
			b.SetBytes(int64(len(frame)))
			b.ReportAllocs()
			b.ResetTimer()
			live := newLiveFromSource(src, layers.LinkTypeEthernet, "eth0", nil)
			got := 0
			for range live.Packets() {
				got++
			}
			if err := live.Close(); err != nil || got != b.N {
				b.Fatalf("decoded %d/%d frames: %v", got, b.N, err)
			}
		})
	}
}
