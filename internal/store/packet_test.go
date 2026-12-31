package store

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

// --- positive ---

func TestPacket_Valid_PopulatedPacketIsValid(t *testing.T) {
	t.Parallel()
	p := pkt(time.Now(), "x")
	if !p.Valid() {
		t.Fatal("Valid() = false for a populated packet")
	}
}

func TestPacket_String_IncludesAddressesPortsAndProto(t *testing.T) {
	t.Parallel()
	p := pkt(time.Now(), "x")
	s := p.String()
	for _, want := range []string{"10.0.0.1:1234", "10.0.0.2:443", string(ProtoTCP), "len=60"} {
		if !strings.Contains(s, want) {
			t.Fatalf("String() = %q, missing %q", s, want)
		}
	}
}

func TestPacket_String_OmitsPortWhenZero(t *testing.T) {
	t.Parallel()
	p := pkt(time.Now(), "x")
	p.SrcPort = 0
	p.DstPort = 0
	s := p.String()
	if strings.Contains(s, "10.0.0.1:0") || strings.Contains(s, "10.0.0.2:0") {
		t.Fatalf("String() = %q, should omit :0 ports", s)
	}
}

func TestPacket_String_DefaultsEmptyProtoToOther(t *testing.T) {
	t.Parallel()
	p := pkt(time.Now(), "x")
	p.Proto = ""
	s := p.String()
	if !strings.Contains(s, string(ProtoOther)) {
		t.Fatalf("String() = %q, want it to fall back to %q for empty Proto", s, ProtoOther)
	}
}

// --- negative ---

func TestPacket_Valid_ZeroValueIsInvalid(t *testing.T) {
	t.Parallel()
	var p Packet
	if p.Valid() {
		t.Fatal("Valid() = true for a zero-value Packet")
	}
}

func TestPacket_String_HandlesMissingIPs(t *testing.T) {
	t.Parallel()
	p := Packet{Time: time.Now(), Proto: ProtoARP, Length: 28}
	s := p.String()
	if !strings.Contains(s, "? > ?") {
		t.Fatalf("String() = %q, want '?' placeholders for unset IPs", s)
	}
}

// --- chaos ---

func TestPacket_String_DoesNotPanicOnExtremeValues(t *testing.T) {
	t.Parallel()
	cases := []Packet{
		{}, // zero value
		{Time: time.Now(), SrcIP: netip.Addr{}, DstIP: netip.Addr{}, Length: -1},
		{Time: time.Now(), SrcIP: netip.MustParseAddr("::1"), DstIP: netip.MustParseAddr("::1"), SrcPort: 65535, DstPort: 65535, Length: 1 << 20},
	}
	for i, p := range cases {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("String() panicked on case %d: %v", i, rec)
				}
			}()
			_ = p.String()
		}()
	}
}

// BenchmarkPacketSummary measures the summary generated for each decoded frame.
func BenchmarkPacketSummary(b *testing.B) {
	for _, tc := range []struct{ name, src, dst string }{
		{"IPv4", "192.0.2.1", "198.51.100.2"},
		{"IPv6", "2001:db8::1", "fe80::1%eth0"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			packet := Packet{Time: time.Unix(42, 123).UTC(), SrcIP: netip.MustParseAddr(tc.src), DstIP: netip.MustParseAddr(tc.dst), SrcPort: 65535, DstPort: 443, Proto: ProtoUDP, Length: 1066}
			for b.Loop() {
				_ = packet.String()
			}
		})
	}
}

// TestPacketSummary preserves the stored text across endpoint and timestamp boundaries.
func TestPacketSummary(t *testing.T) {
	t.Parallel()
	const offset = 5*60*60 + 30*60
	stamp := time.Unix(42, 123).In(time.FixedZone("local", offset))
	zone := strings.Repeat("z", 512)
	for _, tc := range []struct {
		name   string
		packet Packet
		want   string
	}{
		{"missing addresses ignore ports", Packet{SrcPort: 1, DstPort: 65535, Length: -1}, "0001-01-01T00:00:00Z OTHER ? > ? len=-1"},
		{"zero source port", Packet{Time: stamp, Proto: ProtoUDP, SrcIP: netip.MustParseAddr("192.0.2.1"), DstIP: netip.MustParseAddr("198.51.100.2"), DstPort: 65535, Length: 1066}, "1970-01-01T05:30:42.000000123+05:30 UDP 192.0.2.1 > 198.51.100.2:65535 len=1066"},
		{"mapped and scoped", Packet{Time: time.Unix(0, 0).UTC(), Proto: ProtoTCP, SrcIP: netip.MustParseAddr("::ffff:192.0.2.1"), SrcPort: 1, DstIP: netip.MustParseAddr("fe80::1%" + zone)}, "1970-01-01T00:00:00Z TCP ::ffff:192.0.2.1:1 > fe80::1%" + zone + " len=0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.packet.String(); got != tc.want {
				t.Fatalf("summary %q want %q", got, tc.want)
			}
		})
	}
}

// TestPacketTimePresence covers implicit, explicit and absent clock readings.
func TestPacketTimePresence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		packet Packet
		want   bool
	}{
		{"absent", Packet{}, false},
		{"year one", Packet{ExplicitTime: true}, true},
		{"epoch", Packet{Time: time.Unix(0, 0)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.packet.HasTime(); got != tc.want {
				t.Fatalf("time present %v want %v", got, tc.want)
			}
		})
	}
}

// TestPacketView verifies the borrowed fields preserve direction, address family and absent values.
func TestPacketView(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		packet Packet
	}{
		{"absent", Packet{}},
		{"IPv4 TCP", Packet{Iface: "eth0", Length: 1024, InterfaceOffset: 48, Proto: ProtoTCP, SrcIP: netip.MustParseAddr("192.0.2.1"), DstIP: netip.MustParseAddr("192.0.2.2"), SrcPort: 1234, DstPort: 443}},
		{"IPv6 UDP", Packet{Iface: "eth1", Proto: ProtoUDP, SrcIP: netip.MustParseAddr("2001:db8::2"), DstIP: netip.MustParseAddr("2001:db8::1"), SrcPort: 53, DstPort: 4567}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := tc.packet
			v := p.View()
			if v.Length() != p.Length || v.InterfaceOffset() != p.InterfaceOffset || v.Iface() != p.Iface || v.Proto() != p.Proto || v.SrcIP() != p.SrcIP || v.DstIP() != p.DstIP || v.SrcPort() != p.SrcPort || v.DstPort() != p.DstPort {
				t.Fatalf("view %s %s %s:%d to %s:%d differs from %+v", v.Iface(), v.Proto(), v.SrcIP(), v.SrcPort(), v.DstIP(), v.DstPort(), p)
			}
		})
	}
}
