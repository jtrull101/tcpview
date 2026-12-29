package capture

import (
	"bytes"
	"encoding/binary"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/store"
)

// liveDatagram supplies a second address pair and ports without an application layer.
func liveDatagram(t testing.TB) []byte {
	t.Helper()
	const unassigned = 62001
	return liveUDPFrame(t, unassigned, gopacket.Payload(bytes.Repeat([]byte{0x53}, 1<<10)))
}

// liveTunnel puts a TCP frame inside a VXLAN datagram with different outer endpoints.
func liveTunnel(t testing.TB) []byte {
	t.Helper()
	const vxlanPort = 4789
	tunnel := &layers.VXLAN{ValidIDFlag: true, VNI: 42}
	return liveUDPFrame(t, vxlanPort, tunnel, gopacket.Payload(tcpWithPayload(t, []byte("inner"))))
}

// liveUDPFrame serializes the transport and all encapsulated layers with a real checksum.
func liveUDPFrame(t testing.TB, port layers.UDPPort, body ...gopacket.SerializableLayer) []byte {
	t.Helper()
	eth := &layers.Ethernet{SrcMAC: macB, DstMAC: macA, EthernetType: layers.EthernetTypeIPv4}
	ip := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolUDP,
		SrcIP: net.IPv4(192, 0, 2, 1), DstIP: net.IPv4(192, 0, 2, 2)}
	udp := &layers.UDP{SrcPort: 62000, DstPort: port}
	if err := udp.SetNetworkLayerForChecksum(ip); err != nil {
		t.Fatal(err)
	}
	headers := []gopacket.SerializableLayer{eth, ip, udp}
	return serialize(t, append(headers, body...)...)
}

// liveNestedIP changes both endpoints in a second IPv4 header, with or without TCP.
func liveNestedIP(t testing.TB, withTCP bool) []byte {
	t.Helper()
	eth := &layers.Ethernet{SrcMAC: macB, DstMAC: macA, EthernetType: layers.EthernetTypeIPv4}
	outer := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolIPv4,
		SrcIP: net.IPv4(192, 0, 2, 1), DstIP: net.IPv4(192, 0, 2, 2)}
	inner := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolTCP,
		SrcIP: net.IPv4(198, 51, 100, 1), DstIP: net.IPv4(198, 51, 100, 2)}
	if !withTCP {
		return serialize(t, eth, outer, inner)
	}
	tcp := &layers.TCP{SrcPort: 60111, DstPort: 443, SYN: true}
	if err := tcp.SetNetworkLayerForChecksum(inner); err != nil {
		t.Fatal(err)
	}
	return serialize(t, eth, outer, inner, tcp)
}

// checkLiveFields compares one lazy decode with the complete independent packet decoder.
func checkLiveFields(t *testing.T, decoder *liveDecoder, packet gopacket.Packet, link layers.LinkType) store.Packet {
	t.Helper()
	general := gopacket.NewPacket(packet.Data(), link, gopacket.Default)
	general.Metadata().CaptureInfo = packet.Metadata().CaptureInfo
	want, err := Decode(general, "eth0")
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodePacket(packet, "eth0", decoder)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("live metadata differs: %v, want %v, error %v", got, want, err)
	}
	return got
}

// TestLiveLayerReuse counts full decoder entries and checks the original packet fields.
func TestLiveLayerReuse(t *testing.T) {
	t.Parallel()
	const ethernet, ipv4Header, tcpHeader = 14, 20, 20
	const fragmentBits = ethernet + 6
	tcp := tcpPacket(t).Data()
	fragment := bytes.Clone(tcp)
	binary.BigEndian.PutUint16(fragment[fragmentBits:], 1)
	for _, tc := range []struct {
		name      string
		link      layers.LinkType
		data      []byte
		wantCalls int
	}{
		{"TCP", layers.LinkTypeEthernet, tcp, 0},
		{"TCP without payload", layers.LinkTypeEthernet, tcpWithPayload(t, nil), 0},
		{"short payload", layers.LinkTypeEthernet, tcp[:ethernet+ipv4Header+tcpHeader+1], 1},
		{"tunneled TCP", layers.LinkTypeEthernet, liveTunnel(t), 1},
		{"IP in IP", layers.LinkTypeEthernet, liveNestedIP(t, false), 1},
		{"TCP in IP in IP", layers.LinkTypeEthernet, liveNestedIP(t, true), 1},
		{"DNS", layers.LinkTypeEthernet, udpPacket(t).Data(), 1},
		{"UDP", layers.LinkTypeEthernet, liveDatagram(t), 0},
		{"IPv6", layers.LinkTypeEthernet, tcpIPv6Packet(t).Data(), 1},
		{"ARP", layers.LinkTypeEthernet, arpPacket(t).Data(), 1},
		{"ICMP", layers.LinkTypeEthernet, icmpPacket(t).Data(), 1},
		{"fragment", layers.LinkTypeEthernet, fragment, 1},
		{"short", layers.LinkTypeEthernet, tcp[:ethernet-1], 1},
		{"raw IP", layers.LinkTypeRaw, tcp[ethernet:], 1},
		{"wrong link", layers.LinkTypeRaw, tcp, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			first := gopacket.DecodeFunc(func(data []byte, b gopacket.PacketBuilder) error {
				calls++
				return tc.link.Decode(data, b)
			})
			source := &fakePacketDataSource{packets: [][]byte{tc.data}}
			raw, err := livePacketSource(source, first).NextPacket()
			if err != nil {
				t.Fatal(err)
			}
			if calls != 0 {
				t.Errorf("eager live decoder calls %d", calls)
			}
			raw.Metadata().Length += 10
			p := checkLiveFields(t, newLiveDecoder(tc.link), raw, tc.link)
			if calls != tc.wantCalls {
				t.Fatalf("general decoder calls %d, want %d", calls, tc.wantCalls)
			}
			if &p.Raw[0] != &tc.data[0] {
				t.Fatal("lost source allocation")
			}
		})
	}
}

// TestLiveSwitchLayers compares every truncation and its immediate recovery using one decoder.
func TestLiveSwitchLayers(t *testing.T) {
	t.Parallel()
	tcp, udp := tcpPacket(t).Data(), liveDatagram(t)
	decoder := newLiveDecoder(layers.LinkTypeEthernet)
	for _, data := range [][]byte{tcp, udp, udpPacket(t).Data(), tcpIPv6Packet(t).Data()} {
		for end := 0; end <= len(data); end++ {
			for _, buf := range [][]byte{data[:end], tcp, udp} {
				packet := gopacket.NewPacket(buf, layers.LinkTypeEthernet, gopacket.DecodeOptions{Lazy: true, NoCopy: true})
				packet.Metadata().Timestamp = time.Unix(1700000000, int64(end))
				checkLiveFields(t, decoder, packet, layers.LinkTypeEthernet)
			}
		}
	}
}
