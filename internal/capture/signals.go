package capture

import (
	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
)

// dnsEvent distinguishes a decoded query from each observed response class.
type dnsEvent uint8

const (
	noDNS dnsEvent = iota
	queryDNS
	successDNS
	missingDNS
	failureDNS
	otherErrorDNS
)

// frameSignals contains only scalar observations so the decoder buffer can be reused.
type frameSignals struct {
	syn, ack, fin, reset bool
	dns                  dnsEvent
	truncated            bool
}

// observeSignals ignores failed decodes because even incomplete TCP headers can expose flags.
func observeSignals(raw gopacket.Packet) frameSignals {
	if raw.ErrorLayer() != nil {
		return frameSignals{}
	}
	switch transport := raw.TransportLayer().(type) {
	case *layers.TCP:
		return frameSignals{syn: transport.SYN, ack: transport.ACK, fin: transport.FIN, reset: transport.RST}
	case *layers.UDP:
		if dns, ok := raw.Layer(layers.LayerTypeDNS).(*layers.DNS); ok {
			return frameSignals{dns: classifyDNS(dns), truncated: dns.TC}
		}
	}
	return frameSignals{}
}

// classifyDNS uses the response code only when the DNS reply bit is set.
func classifyDNS(dns *layers.DNS) dnsEvent {
	if !dns.QR {
		return queryDNS
	}
	switch dns.ResponseCode {
	case layers.DNSResponseCodeNoErr:
		return successDNS
	case layers.DNSResponseCodeNXDomain:
		return missingDNS
	case layers.DNSResponseCodeServFail:
		return failureDNS
	default:
		return otherErrorDNS
	}
}

// Diagnostics counts observed flags and messages without inferring missing traffic.
type Diagnostics struct {
	SYN          int `json:"syn"`
	SYNACK       int `json:"syn_ack"`
	FIN          int `json:"fin"`
	RST          int `json:"rst"`
	Queries      int `json:"dns_queries"`
	Responses    int `json:"dns_responses"`
	NXDomain     int `json:"dns_nxdomain"`
	ServFail     int `json:"dns_servfail"`
	OtherErrors  int `json:"dns_other_errors"`
	TruncatedDNS int `json:"dns_truncated"`
}

// Diagnostics summarizes the supplied file indices without reading any raw frames.
func (o *Offline) Diagnostics(indices []int) Diagnostics {
	var d Diagnostics
	for _, i := range indices {
		d.observe(o.recordAt(i).signals)
	}
	return d
}

// observe counts the flags and decoded DNS event for one indexed frame.
func (d *Diagnostics) observe(s frameSignals) {
	if s.syn {
		if s.ack {
			d.SYNACK++
		} else {
			d.SYN++
		}
	}
	if s.fin {
		d.FIN++
	}
	if s.reset {
		d.RST++
	}
	if s.truncated {
		d.TruncatedDNS++
	}
	switch s.dns {
	case noDNS:
		return
	case queryDNS:
		d.Queries++
		return
	case missingDNS:
		d.NXDomain++
	case failureDNS:
		d.ServFail++
	case otherErrorDNS:
		d.OtherErrors++
	}
	d.Responses++
}

// merge combines independent observations from disjoint index ranges.
func (d *Diagnostics) merge(other Diagnostics) {
	d.SYN += other.SYN
	d.SYNACK += other.SYNACK
	d.FIN += other.FIN
	d.RST += other.RST
	d.Queries += other.Queries
	d.Responses += other.Responses
	d.NXDomain += other.NXDomain
	d.ServFail += other.ServFail
	d.OtherErrors += other.OtherErrors
	d.TruncatedDNS += other.TruncatedDNS
}
