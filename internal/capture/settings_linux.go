package capture

import (
	"errors"
	"time"

	"github.com/gopacket/gopacket/pcap"
)

const (
	defaultReadTimeout = 25 * time.Millisecond
	// Reserve headroom for scheduler stalls at 100 MiB/s.
	liveBufferBytes = 16 << 20
)

// openLive sets the kernel buffer before activating the Linux packet socket.
func openLive(opts Options) (*pcap.Handle, error) {
	h, err := pcap.NewInactiveHandle(opts.Iface)
	if err != nil {
		return nil, err
	}
	defer h.CleanUp()
	if err := errors.Join(
		h.SetSnapLen(int(opts.SnapLen)),
		h.SetPromisc(opts.Promiscuous),
		h.SetTimeout(opts.Timeout),
		h.SetBufferSize(liveBufferBytes),
	); err != nil {
		return nil, err
	}
	return h.Activate()
}
