package capture

import (
	"testing"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
)

// TestTCPObservations verifies independent flag counts and ignores incomplete headers.
func TestTCPObservations(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		tcp  layers.TCP
		want Diagnostics
	}{
		{"opening", layers.TCP{SYN: true}, Diagnostics{SYN: 1}},
		{"reply", layers.TCP{SYN: true, ACK: true}, Diagnostics{SYNACK: 1}},
		{"ack", layers.TCP{ACK: true}, Diagnostics{}},
		{"finish", layers.TCP{FIN: true, ACK: true}, Diagnostics{FIN: 1}},
		{"reset", layers.TCP{RST: true}, Diagnostics{RST: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			buf := gopacket.NewSerializeBuffer()
			if err := gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true}, &tc.tcp); err != nil {
				t.Fatal(err)
			}
			raw := gopacket.NewPacket(buf.Bytes(), layers.LayerTypeTCP, gopacket.Default)
			file := Offline{records: []record{{signals: observeSignals(raw)}}}
			if got := file.Diagnostics([]int{0}); got != tc.want {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
			const offsetByte = 12
			const invalidOffset = 4 << 4
			buf.Bytes()[offsetByte] = invalidOffset
			malformed := gopacket.NewPacket(buf.Bytes(), layers.LayerTypeTCP, gopacket.Default)
			if got := observeSignals(malformed); got != (frameSignals{}) {
				t.Fatalf("malformed flags %+v", got)
			}
		})
	}
}

// TestDNSObservations checks response classification and DNS truncation independently of capture length.
func TestDNSObservations(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		dns  layers.DNS
		want Diagnostics
	}{
		{"query", layers.DNS{}, Diagnostics{Queries: 1}},
		{"response", layers.DNS{QR: true}, Diagnostics{Responses: 1}},
		{"negative", layers.DNS{QR: true, ResponseCode: layers.DNSResponseCodeNXDomain}, Diagnostics{Responses: 1, NXDomain: 1}},
		{"server", layers.DNS{QR: true, ResponseCode: layers.DNSResponseCodeServFail}, Diagnostics{Responses: 1, ServFail: 1}},
		{"refused", layers.DNS{QR: true, ResponseCode: layers.DNSResponseCodeRefused}, Diagnostics{Responses: 1, OtherErrors: 1}},
		{"truncated", layers.DNS{QR: true, TC: true}, Diagnostics{Responses: 1, TruncatedDNS: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			buf := gopacket.NewSerializeBuffer()
			udp := layers.UDP{SrcPort: 53, DstPort: 53000}
			if err := gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true}, &udp, &tc.dns); err != nil {
				t.Fatal(err)
			}
			raw := gopacket.NewPacket(buf.Bytes(), layers.LayerTypeUDP, gopacket.Default)
			file := Offline{records: []record{{signals: observeSignals(raw)}, {signals: observeSignals(udpPacket(t))}}}
			if got := file.Diagnostics([]int{0, 1}); got != tc.want {
				t.Fatalf("got %+v want %+v: %v", got, tc.want, raw.ErrorLayer())
			}
		})
	}
}
