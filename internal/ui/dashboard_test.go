package ui

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestDashboardTotals checks mixed protocols, clock jumps and missing timestamps.
func TestDashboardTotals(t *testing.T) {
	t.Parallel()
	var s capture.Summary
	at := time.Unix(1700000000, 0)
	for _, row := range []struct {
		at           time.Time
		proto        store.Proto
		wire, stored int
	}{
		{time.Time{}, store.ProtoUDP, 120, 60},
		{at.Add(time.Second), store.ProtoTCP, 64, 64},
		{at, store.ProtoTCP, 100, 50},
		{at.Add(3 * time.Second), store.ProtoUDP, 80, 80},
	} {
		s.Observe(store.Packet{Time: row.at, Proto: row.proto, Length: row.wire}, row.stored)
	}
	view := strings.Join(strings.Fields(dashboardView(s)), " ")
	for _, want := range []string{"4 frames", "364 wire bytes • 254 captured bytes", "2 truncated • 1 without timestamps", "Start 2023-11-14T22:13:20Z • span 3s", "TCP 2 164 114 1 UDP 2 200 140 1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
}

// TestDashboardSelection checks repeated full-file, flow, filter and empty summaries across pages.
func TestDashboardSelection(t *testing.T) {
	t.Parallel()
	m, _ := flowFixture(t, "layers/testdata/bacnet-devobjref.pcap", 2000)
	flowPress(&m, "end", "up")
	start := time.Now()
	for range 100 {
		flowPress(&m, "d")
		if m.state != viewDashboard || !strings.Contains(m.View(), "12000 frames") || !strings.Contains(m.View(), "924000 wire bytes") {
			t.Fatal(m.View())
		}
		flowPress(&m, "x")
		if m.state != viewLiveTail || m.offline.position != 11998 {
			t.Fatal("selection changed")
		}
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("100 dashboards took %s", elapsed)
	}
	flowPress(&m, "f", "d")
	if !strings.Contains(m.View(), "8000 frames") || !strings.Contains(m.View(), "636000 captured bytes") {
		t.Fatal(m.View())
	}
	flowPress(&m, "x")
	if m.offline.flow == nil || m.offline.position != 7999 {
		t.Fatal("lost selected flow")
	}
	for _, tc := range []struct{ query, want string }{{"dport=51000", "4000 frames"}, {"proto=tcp", "0 frames"}} {
		flowPress(&m, "/")
		m.filterBar.input.SetValue(tc.query)
		flowPress(&m, "enter", "d")
		if !strings.Contains(m.View(), tc.want) || strings.Contains(m.View(), "Start ") != (len(m.offline.matches) > 0) {
			t.Fatal(m.View())
		}
		flowPress(&m, "x")
	}
}

// TestDashboardTruncation verifies original lengths survive a short capture and transient file changes.
func TestDashboardTruncation(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	w := pcapgo.NewWriter(&buf)
	if err := w.WriteFileHeader(64, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	if err := w.WritePacket(gopacket.CaptureInfo{Timestamp: time.Unix(1700000000, 0), Length: 1500, CaptureLength: 64}, make([]byte, 64)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "partial.pcap")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	m := NewOfflineModel("partial", file)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	touch := func(at time.Time) func() {
		return func() {
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := chaos.Builder{Name: "stale indexed capture", Faults: []chaos.Fault{{Inject: touch(info.ModTime().Add(time.Hour)), Remediate: touch(info.ModTime())}},
		During: []func(*testing.T){func(t *testing.T) {
			flowPress(&m, "d")
			if !strings.Contains(m.View(), "1500 wire bytes • 64 captured bytes\n1 truncated") {
				t.Fatal(m.View())
			}
			flowPress(&m, "x", "enter")
			if m.err == nil {
				t.Fatal("changed file detail opened")
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			flowPress(&m, "enter")
			if m.err != nil || len(m.selected.Raw) != 64 {
				t.Fatal("frame did not recover")
			}
		}},
	}.Build()
	run(t)
}

// TestDashboardSignals compares TCP and DNS counts from independent captures and filtered traces.
func TestDashboardSignals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, path, filter, want string
		copies                   int
	}{
		{"conversation", "pcap/test_ethernet.pcap", "", "SYN 1 • SYN-ACK 1 • FIN 2 • RST 0", 1},
		{"client only", "pcap/test_ethernet.pcap", "dport=80", "SYN 1 • SYN-ACK 0 • FIN 1 • RST 0", 1},
		{"lone SYN", "pcapgo/tests/epb.pcapng", "", "SYN 1 • SYN-ACK 0 • FIN 0 • RST 0", 1},
		{"queries", "pcap/test_dns.pcap", "", "UDP DNS • 10000 queries • 0 responses • TC 0", 1000},
		{"no replies", "pcap/test_dns.pcap", "sport=53", "UDP DNS • 0 queries • 0 responses • TC 0", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := flowFixture(t, tc.path, tc.copies)
			flowPress(&m, "/")
			m.filterBar.input.SetValue(tc.filter)
			flowPress(&m, "enter", "d")
			if !strings.Contains(m.View(), tc.want) {
				t.Fatalf("want %q in %s", tc.want, m.View())
			}
		})
	}
}

// TestDNSDashboardExchange checks paired UDP messages and header truncation independently of capture truncation.
func TestDNSDashboardExchange(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	w := pcapgo.NewWriter(&buf)
	if err := w.WriteFileHeader(65535, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	client, server := net.IPv4(192, 0, 2, 1), net.IPv4(192, 0, 2, 2)
	const clientPort, serverPort = 53000, 53
	for id, code := range []layers.DNSResponseCode{layers.DNSResponseCodeNoErr, layers.DNSResponseCodeNXDomain, layers.DNSResponseCodeServFail, layers.DNSResponseCodeRefused} {
		for _, reply := range []bool{false, true} {
			eth := layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}, EthernetType: layers.EthernetTypeIPv4}
			ip := layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: client, DstIP: server}
			udp := layers.UDP{SrcPort: clientPort, DstPort: serverPort}
			dns := layers.DNS{ID: uint16(id), QR: reply, Questions: []layers.DNSQuestion{{Name: []byte("example.invalid"), Type: layers.DNSTypeA, Class: layers.DNSClassIN}}}
			if reply {
				ip.SrcIP, ip.DstIP = server, client
				udp.SrcPort, udp.DstPort = serverPort, clientPort
				dns.ResponseCode = code
				dns.TC = code == layers.DNSResponseCodeNoErr
			}
			if err := udp.SetNetworkLayerForChecksum(&ip); err != nil {
				t.Fatal(err)
			}
			b := gopacket.NewSerializeBuffer()
			if err := gopacket.SerializeLayers(b, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, &eth, &ip, &udp, &dns); err != nil {
				t.Fatal(err)
			}
			size := len(b.Bytes())
			if err := w.WritePacket(gopacket.CaptureInfo{Timestamp: time.Unix(1700000000, int64(id)), Length: size, CaptureLength: size}, b.Bytes()); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := filepath.Join(t.TempDir(), "dns.pcap")
	if err := os.WriteFile(path, buf.Bytes(), 0400); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	m := NewOfflineModel("dns", file)
	flowPress(&m, "f", "d")
	for _, want := range []string{"0 truncated •", "UDP DNS • 4 queries • 4 responses • TC 1", "DNS errors • NXDOMAIN 1 • SERVFAIL 1 • other 1"} {
		if !strings.Contains(m.View(), want) {
			t.Fatalf("missing %q in %s", want, m.View())
		}
	}
}
