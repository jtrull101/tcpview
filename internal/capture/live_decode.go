package capture

import (
	"net/netip"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/store"
)

// streamTCP leaves reassembly to the application, as gopacket's default TCP decoder does.
type streamTCP struct{ layers.TCP }

// NextLayerType keeps even a well-known port from treating a TCP segment as a whole datagram.
func (*streamTCP) NextLayerType() gopacket.LayerType { return gopacket.LayerTypePayload }

// liveDecoder holds reusable layers for one consumer. Only values copied into Packet survive a call.
type liveDecoder struct {
	parser  *gopacket.DecodingLayerParser
	decoded []gopacket.LayerType
	ip      layers.IPv4
	tcp     streamTCP
	udp     layers.UDP
}

// newLiveDecoder leaves other link types to the complete decoder.
func newLiveDecoder(link layers.LinkType) *liveDecoder {
	if link != layers.LinkTypeEthernet {
		return nil
	}
	d := new(liveDecoder)
	d.parser = gopacket.NewDecodingLayerParser(layers.LayerTypeEthernet,
		&layers.Ethernet{}, &d.ip, &d.tcp, &d.udp, new(gopacket.Payload))
	return d
}

// endpoints accepts only a single IPv4 transport header with optional opaque payload.
// A truncated frame or another protocol needs the general decoder's partial or nested layers.
func (d *liveDecoder) endpoints(p *store.Packet) bool {
	if d == nil {
		return false
	}
	if err := d.parser.DecodeLayers(p.Raw, &d.decoded); err != nil || d.parser.Truncated {
		return false
	}
	const transportIndex, headerCount = 2, 3
	switch len(d.decoded) {
	case headerCount:
	case headerCount + 1:
		if d.decoded[headerCount] != gopacket.LayerTypePayload {
			return false
		}
	default:
		return false
	}
	switch d.decoded[transportIndex] {
	case layers.LayerTypeTCP:
		p.Proto, p.SrcPort, p.DstPort = store.ProtoTCP, uint16(d.tcp.SrcPort), uint16(d.tcp.DstPort)
	case layers.LayerTypeUDP:
		p.Proto, p.SrcPort, p.DstPort = store.ProtoUDP, uint16(d.udp.SrcPort), uint16(d.udp.DstPort)
	default:
		return false
	}
	p.SrcIP = netip.AddrFrom4([4]byte(d.ip.SrcIP))
	p.DstIP = netip.AddrFrom4([4]byte(d.ip.DstIP))
	return true
}
