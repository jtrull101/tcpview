//go:build !linux

package capture

import (
	"time"

	"github.com/gopacket/gopacket/pcap"
)

const defaultReadTimeout = time.Second

// openLive retains the platform's native buffer defaults outside Linux.
func openLive(opts Options) (*pcap.Handle, error) {
	return pcap.OpenLive(opts.Iface, opts.SnapLen, opts.Promiscuous, opts.Timeout)
}
