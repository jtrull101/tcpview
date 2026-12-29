// Package store holds the capture-engine-agnostic packet representation and
// the in-memory/on-disk structures that retain it for live viewing and
// rewind. Nothing in this package imports gopacket/pcap or the TUI, so it is
// fully unit-testable against synthetic Packet values.
package store

import (
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"time"
)

// Proto identifies the protocol of a captured packet at the granularity the
// UI and filters care about.
type Proto string

const (
	ProtoTCP    Proto = "TCP"
	ProtoUDP    Proto = "UDP"
	ProtoICMP   Proto = "ICMP"
	ProtoICMPv6 Proto = "ICMPv6"
	ProtoARP    Proto = "ARP"
	ProtoOther  Proto = "OTHER"
)

// Packet is one observed network packet, decoded down to the fields tcpview
// displays and filters on. SrcIP/DstIP are the zero netip.Addr when not
// applicable (e.g. ARP has no IP-layer addresses).
//
// Raw holds the original link-layer frame bytes, when the capture source
// provided them (both capture.Decode and remote's SSH source populate it).
// Both archive formats retain these bytes for inspection and pcapng
// export. Packets without raw bytes still support display and filtering.
type Packet struct {
	Time    time.Time
	Iface   string
	SrcIP   netip.Addr
	DstIP   netip.Addr
	SrcPort uint16
	DstPort uint16
	Proto   Proto
	Length  int
	Summary string
	Raw     []byte

	// InterfaceOffset identifies the original PCAPNG interface description within one
	// offline file. Live and classic PCAP records leave it zero.
	InterfaceOffset int64 `json:"-"`
	// SectionOffset preserves the implicit interface for PCAPNG simple packets.
	// SnapLength preserves the declared PCAP or PCAPNG capture limit on export.
	SectionOffset int64  `json:"-"`
	SnapLength    uint32 `json:"-"`

	// LinkType is the pcap LINKTYPE_* value Raw was captured with (1 =
	// Ethernet, 113 = Linux "cooked" capture as used by the "any" device,
	// 0 = BSD loopback, ...), meaningful only when HasLinkType is set:
	// Packets from archives written before this field existed, or built
	// by hand, don't carry one. Export needs it to label each frame
	// correctly, since one capture session can span several link types.
	LinkType    uint16 `json:",omitempty"`
	HasLinkType bool   `json:",omitempty"`
	// MetadataOnly identifies history intentionally saved without frame bytes.
	MetadataOnly bool `json:",omitempty"`
	// ExplicitTime preserves a PCAPNG timestamp even when its value equals Go's zero instant.
	ExplicitTime bool `json:"-"`
}

// ValidatePayload rejects frame bytes on a record that promises metadata only.
func (p *Packet) ValidatePayload() error {
	if p.MetadataOnly && len(p.Raw) != 0 {
		return fmt.Errorf("metadata-only packet contains frame bytes: %w", os.ErrInvalid)
	}
	return nil
}

// HasTime distinguishes a timed packet at the zero instant from a missing timestamp.
func (p *Packet) HasTime() bool { return !p.Time.IsZero() || p.ExplicitTime }

// Valid reports whether p looks like a populated Packet rather than a zero
// value. Used defensively at store/archive boundaries to catch bugs early
// instead of silently retaining garbage.
func (p Packet) Valid() bool {
	return !p.Time.IsZero()
}

// Ordinary summaries fit on the stack. Long zone names may grow the buffer.
const summaryCapacity = 192

// String renders a single-line, tcpdump-ish summary, used as a fallback
// display and in tests/log output.
func (p Packet) String() string {
	var scratch [summaryCapacity]byte
	text := p.Time.AppendFormat(scratch[:0], time.RFC3339Nano)
	return string(p.appendSummaryV1(text))
}

// appendSummaryV1 completes the stored timestamp using the version-one archive spelling.
func (p *Packet) appendSummaryV1(text []byte) []byte {
	proto := p.Proto
	if proto == "" {
		proto = ProtoOther
	}
	text = append(text, ' ')
	text = append(text, proto...)
	text = appendEndpoint(append(text, ' '), p.SrcIP, p.SrcPort)
	text = appendEndpoint(append(text, " > "...), p.DstIP, p.DstPort)
	text = append(text, " len="...)
	return strconv.AppendInt(text, int64(p.Length), 10)
}

// appendEndpoint preserves unbracketed IPv6 and omits ports for missing addresses.
func appendEndpoint(dst []byte, addr netip.Addr, port uint16) []byte {
	if !addr.IsValid() {
		return append(dst, '?')
	}
	dst = addr.AppendTo(dst)
	if port == 0 {
		return dst
	}
	return strconv.AppendUint(append(dst, ':'), uint64(port), 10)
}

// PacketView provides read-only access to filter fields while the underlying packet stays immutable.
type PacketView struct{ packet *Packet }

// View borrows filter fields without copying the packet or exposing a mutable pointer.
func (p *Packet) View() PacketView { return PacketView{packet: p} }

// Iface returns the capture interface.
func (v PacketView) Iface() string { return v.packet.Iface }

// Proto returns the decoded protocol.
func (v PacketView) Proto() Proto { return v.packet.Proto }

// SrcIP returns the source address.
func (v PacketView) SrcIP() netip.Addr { return v.packet.SrcIP }

// DstIP returns the destination address.
func (v PacketView) DstIP() netip.Addr { return v.packet.DstIP }

// SrcPort returns the source port.
func (v PacketView) SrcPort() uint16 { return v.packet.SrcPort }

// DstPort returns the destination port.
func (v PacketView) DstPort() uint16 { return v.packet.DstPort }

// InterfaceOffset distinguishes PCAPNG interface descriptions with the same name.
func (v PacketView) InterfaceOffset() int64 { return v.packet.InterfaceOffset }

// Length returns the original wire length, including uncaptured bytes.
func (v PacketView) Length() int { return v.packet.Length }
