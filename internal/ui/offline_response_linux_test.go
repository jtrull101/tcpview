//go:build integration && performance

package ui

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestOfflineTerminalResponse measures complete frames on a private read-only mount.
func TestOfflineTerminalResponse(t *testing.T) {
	t.Parallel()
	binary := offlineBinary(t)
	for _, tc := range []struct {
		name  string
		mixed bool
		write func(*testing.T, string, []store.Packet)
	}{
		{"pcapng", false, writeNGHistory}, {"pcap", false, writeClassicHistory},
		{"mixed-pcapng", true, writeNGHistory}, {"mixed-pcap", true, writeClassicHistory},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := tcpFrames(t, false)(0)
			if err != nil {
				t.Fatal(err)
			}
			frames := [2][]byte{raw, raw}
			if tc.mixed {
				frames[1] = offlineUDPFrame(t)
			}
			packets := make([]store.Packet, offlineHistoryCount)
			base := time.Unix(1700000000, 0)
			for i := range packets {
				frame := frames[i%len(frames)]
				packets[i] = store.Packet{Time: base.Add(time.Duration(i) * (time.Second / targetRate)), Raw: frame, Length: len(frame), Iface: "eth0"}
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "history."+tc.name)
			tc.write(t, path, packets)
			before := historyDigest(t, path)
			watchReadOnlyDirectory(t, dir)
			timeOfflineTerminal(t, binary, path, tc.mixed)
			if historyDigest(t, path) != before {
				t.Error("input changed during browsing")
			}
		})
	}
}

// timeOfflineTerminal measures post-index actions through the final cursor command of each view.
func timeOfflineTerminal(t *testing.T, binary, path string, mixed bool) {
	t.Helper()
	const indexTimeout = 3 * time.Minute
	ctx, cancel := context.WithTimeout(t.Context(), indexTimeout+terminalTimeout)
	defer cancel()
	controller, terminal := terminalPair(t)
	cmd := offlineCommand(ctx, binary, path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal, terminal, terminal
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "HOME="+filepath.Dir(path))
	r := bufio.NewReaderSize(controller, bufio.MaxScanTokenSize)
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if t.Failed() {
			cancel()
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("browser exit: %v", err)
		}
	}()
	if err := controller.SetReadDeadline(start.Add(indexTimeout)); err != nil {
		t.Fatal(err)
	}
	first := fmt.Sprintf("• 1 of %d matches", offlineHistoryCount)
	if err := awaitTerminalFrame(r, first); err != nil {
		t.Fatal(err)
	}
	t.Log("startup", time.Since(start))
	dashboard := fmt.Sprintf("Selection dashboard • %d frames", offlineHistoryCount)
	query := "src=10.0.0.0/24 dst=10.0.0.2 sport=1234 dport=443"
	if mixed {
		dashboard = fmt.Sprintf("%-10s %10d", store.ProtoUDP, offlineHistoryCount/2)
	} else {
		query += " proto=tcp"
	}
	const trials = 20
	steps := []struct {
		label, key, want string
		times            [trials]time.Duration
	}{
		{label: "right", key: "\x1b[C", want: fmt.Sprintf("• %d of %d matches", 1+targetRate*10, offlineHistoryCount)},
		{label: "left", key: "\x1b[D", want: first},
		{label: "detail", key: "\r", want: "tcpview - packet detail"},
		{label: "back", key: "q", want: first},
		{label: "dashboard", key: "d", want: dashboard},
		{label: "close", key: "q", want: first},
		{label: "query", key: "/", want: "enter apply"},
		{label: "empty", key: "\x15dport=80\r", want: "0 of 0 matches"},
		{label: "query2", key: "/", want: "enter apply"},
		{label: "filter", key: "\x15" + query + "\r", want: first},
	}
	for i := range trials {
		for j := range steps {
			step := &steps[j]
			if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
				t.Fatal(err)
			}
			begin := time.Now()
			if _, err := controller.WriteString(step.key); err != nil {
				t.Fatal(err)
			}
			if err := awaitTerminalFrame(r, step.want); err != nil {
				t.Fatalf("%s %d: %v", step.label, i, err)
			}
			step.times[i] = time.Since(begin)
		}
	}
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(err)
	}

	for _, step := range steps {
		p95 := historyP95(step.times[:])
		t.Logf("%s p95 %v", step.label, p95)
		if p95 >= renderInterval {
			t.Errorf("%s p95 %v exceeds budget %v", step.label, p95, renderInterval)
		}
	}
}

// offlineUDPFrame matches the TCP fixture endpoints and payload size for mixed selections.
func offlineUDPFrame(t *testing.T) []byte {
	t.Helper()
	eth := &layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}, EthernetType: layers.EthernetTypeIPv4}
	ip := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.IPv4(10, 0, 0, 1), DstIP: net.IPv4(10, 0, 0, 2)}
	udp := &layers.UDP{SrcPort: 1234, DstPort: 443}
	if err := udp.SetNetworkLayerForChecksum(ip); err != nil {
		t.Fatal(err)
	}
	buf := gopacket.NewSerializeBuffer()
	opts := gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}
	if err := gopacket.SerializeLayers(buf, opts, eth, ip, udp, gopacket.Payload(make([]byte, frameBytes))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
