package capture

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcap"

	"github.com/jtrull101/tcpview/internal/store"
)

// Options configures a Live capture.
type Options struct {
	Iface       string
	Promiscuous bool
	SnapLen     int32         // 0 => sensible default
	Timeout     time.Duration // 0 => sensible default
}

// withDefaults fills unspecified capture settings.
func (o Options) withDefaults() Options {
	if o.SnapLen <= 0 {
		o.SnapLen = 262144
	}
	if o.Timeout <= 0 {
		o.Timeout = defaultReadTimeout
	}
	return o
}

// Live captures packets from a local network interface via libpcap. It
// implements Source. Opening one requires elevated privileges on most
// platforms (root or CAP_NET_RAW+CAP_NET_ADMIN on Linux).
type Live struct {
	iface     string
	packets   chan store.Packet
	errs      chan error
	done      chan struct{}
	closeOnce sync.Once
	closeFn   func()
	statsMu   sync.Mutex
	requested atomic.Bool
	sample    atomic.Pointer[pcap.Stats]
}

// NewLive opens iface for live capture and starts decoding in the
// background. Callers must call Close when done to release the pcap handle.
func NewLive(opts Options) (*Live, error) {
	if opts.Iface == "" {
		return nil, fmt.Errorf("capture: interface name required")
	}
	opts = opts.withDefaults()

	handle, err := openLive(opts)
	if err != nil {
		return nil, fmt.Errorf("capture: open %s: %w", opts.Iface, err)
	}

	return newLiveFromSource(handle, handle.LinkType(), opts.Iface, handle.Close), nil
}

// newLiveFromSource builds a Live around any gopacket.PacketDataSource,
// deliberately decoupled from *pcap.Handle specifically (gopacket.PacketSource
// accepts the narrower PacketDataSource interface - just ReadPacketData) so
// the read loop's logic is unit-testable against a fake source instead of a
// real libpcap handle, which needs CAP_NET_RAW/root to open. See
// live_source_test.go.
func newLiveFromSource(src gopacket.PacketDataSource, linkType layers.LinkType, iface string, closeFn func()) *Live {
	l := &Live{
		iface:   iface,
		packets: make(chan store.Packet, 1024),
		errs:    make(chan error, 64),
		done:    make(chan struct{}),
		closeFn: closeFn,
	}
	if provider, ok := src.(interface{ Stats() (*pcap.Stats, error) }); ok {
		l.requested.Store(true)
		src = &statsReader{source: src, live: l, stats: provider.Stats}
	}
	go l.loop(src, linkType)
	return l
}

// statsReader samples the handle on its packet reader goroutine between reads.
type statsReader struct {
	source gopacket.PacketDataSource
	live   *Live
	stats  func() (*pcap.Stats, error)
}

// ReadPacketData coalesces UI requests into one sample at a packet or read timeout.
func (r *statsReader) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	data, info, err := r.source.ReadPacketData()
	if r.live.requested.Swap(false) {
		r.sampleDrops()
	}
	return data, info, err
}

// sampleDrops serializes access with Close because libpcap stats require a valid handle.
func (r *statsReader) sampleDrops() {
	l := r.live
	l.statsMu.Lock()
	defer l.statsMu.Unlock()
	select {
	case <-l.done:
		return
	default:
	}
	stats, err := r.stats()
	if err != nil {
		stats = nil
	}
	l.sample.Store(stats)
}

// CaptureDrops returns the last handle counters and requests a refresh without waiting for I/O.
func (l *Live) CaptureDrops() (kernel, device int, available bool) {
	l.requested.Store(true)
	stats := l.sample.Load()
	if stats == nil {
		return 0, 0, false
	}
	return stats.PacketsDropped, stats.PacketsIfDropped, true
}

// loop reads decoded packets until done fires or the underlying source ends.
//
// Note: gopacket's own internal read loop (driven by NewPacketSource below)
// only stops retrying on a specific allowlist of "unrecoverable" errors
// (io.EOF, io.ErrUnexpectedEOF, a closed-file error, etc - see
// packetsToChannel in gopacket/packet.go); an error type it doesn't
// recognize gets retried in a tight loop indefinitely instead of surfacing.
// In practice real pcap errors (interface removed, etc) tend to match one
// of the recognized patterns, but this is a gopacket characteristic worth
// knowing about, not something this package papers over.
func (l *Live) loop(src gopacket.PacketDataSource, linkType layers.LinkType) {
	defer close(l.packets)
	defer close(l.errs)

	// ReadPacketData returns caller-owned bytes. Keep that allocation for
	// Raw even after later reads. A zero-copy source would reuse the buffer.
	packetSrc := gopacket.NewPacketSource(src, linkType, gopacket.WithNoCopy(true))
	// A saturated producer cannot observe handle closure while blocked on send.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pkts := packetSrc.PacketsCtx(ctx)
	for {
		select {
		case <-l.done:
			return
		case raw, ok := <-pkts:
			if !ok {
				return
			}
			p, err := Decode(raw, l.iface)
			if err != nil {
				select {
				case l.errs <- err:
				default: // errs is advisory; don't block capture on a slow/absent reader
				}
				continue
			}
			p.LinkType, p.HasLinkType = uint16(linkType), true
			select {
			case l.packets <- p:
			case <-l.done:
				return
			}
		}
	}
}

func (l *Live) Packets() <-chan store.Packet { return l.packets }
func (l *Live) Errors() <-chan error         { return l.errs }

// Close stops capture and prevents further statistics calls on the handle.
func (l *Live) Close() error {
	l.closeOnce.Do(func() {
		close(l.done)
		l.statsMu.Lock()
		defer l.statsMu.Unlock()
		if l.closeFn != nil {
			l.closeFn()
		}
	})
	return nil
}
