//go:build loopback

package capture

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/gopacket/gopacket/pcap"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

const (
	loopbackDevice = "lo"
	readTimeout    = 50 * time.Millisecond
)

// TestIsolatedLoopback creates real kernel drops before starting the reader, then checks a fresh capture.
func TestIsolatedLoopback(t *testing.T) {
	t.Parallel()
	devices, err := net.Interfaces()
	if err != nil || len(devices) != 1 || devices[0].Name != loopbackDevice {
		t.Fatalf("requires isolated loopback: %v", err)
	}
	for _, name := range []string{"", "any", ".", "..", "../lo", "/", "lo"} {
		if err := hardwareAdapter(name); err == nil {
			t.Fatalf("accepted %q as a physical adapter", name)
		}
	}
	checkCounterSample(t, loopbackDevice)
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, listener.Close)
	dest := listener.LocalAddr().(*net.UDPAddr)
	sender, err := net.DialUDP("udp4", nil, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, sender.Close)
	const burst = 4096
	const payloadSize = 1024
	payload := make([]byte, payloadSize)
	handle := smallLoopbackBuffer(t, dest.Port)
	defer handle.Close()
	for range burst {
		if _, err := sender.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := handle.Stats()
	if err != nil || stats.PacketsDropped == 0 {
		t.Fatalf("expected kernel overflow, got %+v, %v", stats, err)
	}
	live := newLiveFromSource(handle, handle.LinkType(), loopbackDevice, handle.Close)
	defer testsupport.Cleanup(t, live.Close)
	checkLoopbackPacket(t, live, dest.Port)
	kernel, device, available := live.CaptureDrops()
	if !available || kernel != stats.PacketsDropped || device != stats.PacketsIfDropped {
		t.Fatalf("reported %d/%d available=%t, libpcap %+v", kernel, device, available, stats)
	}
	t.Logf("libpcap and UI source agree on %d kernel drops and %d interface drops", kernel, device)
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	fresh, err := NewLive(Options{Iface: loopbackDevice, Timeout: readTimeout})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, fresh.Close)
	if _, err := sender.Write(payload); err != nil {
		t.Fatal(err)
	}
	checkLoopbackPacket(t, fresh, dest.Port)
	if k, d, ok := fresh.CaptureDrops(); !ok || k != 0 || d != 0 {
		t.Fatalf("fresh counters %d/%d available=%t", k, d, ok)
	}
}

// smallLoopbackBuffer restricts libpcap to the fixture's UDP destination and a small receive buffer.
func smallLoopbackBuffer(t *testing.T, port int) *pcap.Handle {
	t.Helper()
	const bufferBytes = 64 << 10
	inactive, err := pcap.NewInactiveHandle(loopbackDevice)
	if err != nil {
		t.Fatal(err)
	}
	defer inactive.CleanUp()
	const snapLen = 2048
	if err := inactive.SetSnapLen(snapLen); err != nil {
		t.Fatal(err)
	}
	if err := inactive.SetBufferSize(bufferBytes); err != nil {
		t.Fatal(err)
	}
	if err := inactive.SetTimeout(readTimeout); err != nil {
		t.Fatal(err)
	}
	if err := inactive.SetImmediateMode(true); err != nil {
		t.Fatal(err)
	}
	h, err := inactive.Activate()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SetBPFFilter(fmt.Sprintf("udp dst port %d", port)); err != nil {
		h.Close()
		t.Fatal(err)
	}
	return h
}

// checkLoopbackPacket requires the expected decoded UDP frame within the capture deadline.
func checkLoopbackPacket(t *testing.T, live *Live, port int) {
	t.Helper()
	const deadline = 3 * time.Second
	select {
	case p, ok := <-live.Packets():
		if !ok || p.Proto != store.ProtoUDP || int(p.DstPort) != port {
			t.Fatal("missing expected UDP frame")
		}
	case err := <-live.Errors():
		t.Fatalf("reader failed: %v", err)
	case <-time.After(deadline):
		t.Fatal("no decoded loopback packet")
	}
}
