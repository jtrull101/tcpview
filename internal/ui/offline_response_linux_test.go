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

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestOfflineDetailTerminal holds the first reply through navigation, replacement, cancellation and exit.
func TestOfflineDetailTerminal(t *testing.T) {
	t.Parallel()
	m, _ := detailFixture(t)
	m, first := beginOfflineRead(t, m)
	var reply tea.Msg
	var next tea.Cmd
	test := chaos.Builder{
		Name: "late detail reply after terminal exit",
		Faults: []chaos.Fault{{
			Inject:    func() { reply = first() },
			Remediate: func() { m, next = update(t, m, reply) },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			const loading = "Loading packet"
			controller, reader, done := startTerminalAt(t, m, terminalTimeout, loading)
			key := exportKeyTimer(t, controller, reader)
			const samples = 20
			var movement, queued, cancel [samples]time.Duration
			for i := range samples {
				if i%2 == 0 {
					movement[i] = key("j", "2 of 2 matches")
				} else {
					movement[i] = key("k", "1 of 2 matches")
				}
				queued[i] = key("\r", loading)
				cancel[i] = key("q", "enter detail")
			}
			move95, queue95, cancel95 := historyP95(movement[:]), historyP95(queued[:]), historyP95(cancel[:])
			t.Logf("pending detail p95 movement %v, queued %v, cancel %v", move95, queue95, cancel95)
			if move95 >= renderInterval || queue95 >= renderInterval || cancel95 >= renderInterval {
				t.Error("pending detail blocked the terminal")
			}
			if _, err := controller.WriteString("q"); err != nil {
				t.Fatal(err)
			}
			result := finishCaptureTerminal(controller, done)
			if result.err != nil || !result.model.closed {
				t.Fatalf("terminal did not exit while waiting for detail: %v", result.err)
			}
			m = result.model
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if next != nil || !m.closed || m.state != viewLiveTail || m.selected.Raw != nil || m.err != nil {
				t.Fatal("late detail reopened a closed terminal")
			}
		}},
	}
	test.Build()(t)
}

// offlineTerminalTrial selects the file encoding, packet mix and keyboard workload.
type offlineTerminalTrial struct {
	name        string
	write       func(*testing.T, string, []store.Packet)
	destination int
	mixed       bool
	export      bool
}

// TestOfflineTerminalResponse measures complete frames on a private read-only mount.
func TestOfflineTerminalResponse(t *testing.T) {
	t.Parallel()
	binary := offlineBinary(t, *offlineExecutable)
	const regularDestination = 1 + targetRate*10
	for _, tc := range []offlineTerminalTrial{
		{name: "pcapng", write: writeNGHistory, destination: regularDestination},
		{name: "pcap", write: writeClassicHistory, destination: regularDestination},
		{name: "mixed-pcapng", write: writeNGHistory, destination: regularDestination, mixed: true},
		{name: "mixed-pcap", write: writeClassicHistory, destination: regularDestination, mixed: true},
		{name: "jump-pcap", write: writeResetHistory, destination: offlineHistoryCount},
		{name: "gap-pcapng", write: writeUntimedHistory, destination: offlineHistoryCount},
		{name: "export-pcap", write: writeClassicHistory, export: true},
		{name: "export-pcapng", write: writeNGHistory, export: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkTerminalClock(t, tc.name, tc.write)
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
			cwd := dir
			if tc.export {
				cwd = t.TempDir()
			}
			timeOfflineTerminal(t, binary, path, cwd, tc)
			if historyDigest(t, path) != before {
				t.Error("input changed during browsing")
			}
			if tc.export {
				checkTerminalExport(t, cwd, base, raw, offlineHistoryCount)
			}
		})
	}
}

// writeResetHistory resets the clock halfway through, leaving only the two endpoints ten seconds apart.
func writeResetHistory(t *testing.T, path string, packets []store.Packet) {
	t.Helper()
	base := packets[0].Time
	half := len(packets) / 2
	for i := 1; i < len(packets)-1; i++ {
		packets[i].Time = base.Add(time.Duration(1+i%half) * time.Microsecond)
	}
	packets[len(packets)-1].Time = base.Add(rewindStep)
	writeClassicHistory(t, path, packets)
}

// checkTerminalClock verifies the encoded clock independently of the terminal destination.
func checkTerminalClock(t *testing.T, name string, write func(*testing.T, string, []store.Packet)) {
	t.Helper()
	base := time.Unix(1700000000, 0)
	var want []time.Time
	switch name {
	case "jump-pcap":
		want = []time.Time{base, base.Add(2 * time.Microsecond), base.Add(3 * time.Microsecond), base.Add(time.Microsecond), base.Add(2 * time.Microsecond), base.Add(10 * time.Second)}
	case "gap-pcapng":
		want = []time.Time{base, {}, {}, {}, {}, base.Add(5 * time.Second)}
	default:
		return
	}
	packets := make([]store.Packet, len(want))
	for i := range packets {
		packets[i] = store.Packet{Time: base.Add(time.Duration(i) * time.Second), Raw: []byte{1}, Length: 1, Iface: "eth0"}
	}
	path := filepath.Join(t.TempDir(), name)
	write(t, path, packets)
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	if file.Chronological() || file.Len() != len(want) {
		t.Fatal("expected nonchronological fixture with all records")
	}
	for i, stamp := range want {
		got, present := file.Timestamp(i)
		if present == stamp.IsZero() || !got.Equal(stamp) {
			t.Fatalf("record %d time %v present %t want %v", i, got, present, stamp)
		}
	}
}

// timeOfflineTerminal measures post-index actions through the final cursor command of each view.
func timeOfflineTerminal(t *testing.T, binary, path, cwd string, trial offlineTerminalTrial) {
	t.Helper()
	const indexTimeout = 3 * time.Minute
	budget := indexTimeout + terminalTimeout
	if trial.export {
		budget += offlineExportBudget
	}
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	controller, terminal := terminalPair(t)
	cmd := offlineCommandIn(ctx, binary, path, cwd)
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
	if trial.export {
		timeTerminalExport(t, controller, r, cwd)
		return
	}
	dashboard := fmt.Sprintf("Selection dashboard • %d frames", offlineHistoryCount)
	query := "src=10.0.0.0/24 dst=10.0.0.2 sport=1234 dport=443"
	if trial.mixed {
		dashboard = fmt.Sprintf("%-10s %10d", store.ProtoUDP, offlineHistoryCount/2)
	} else {
		query += " proto=tcp"
	}
	const trials = 20
	steps := []struct {
		label, key, want string
		times            [trials]time.Duration
	}{
		{label: "right", key: "\x1b[C", want: fmt.Sprintf("• %d of %d matches", trial.destination, offlineHistoryCount)},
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
