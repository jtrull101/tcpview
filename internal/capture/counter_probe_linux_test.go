//go:build loopback || nicstats

package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gopacket/gopacket/pcap"
	"golang.org/x/sys/unix"
)

// hardwareAdapter rejects aggregate selectors and interfaces without a backing device.
func hardwareAdapter(name string) error {
	if name == "" || name == "any" || name == "." || name == ".." || strings.Contains(name, "/") {
		return fmt.Errorf("expected one physical interface name, got %q", name)
	}
	info, err := os.Stat(filepath.Join("/sys/class/net", name, "device"))
	if err != nil {
		return fmt.Errorf("cannot verify backing device for %q: %w", name, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid backing device for %q", name)
	}
	return nil
}

// checkCounterSample opens a non-promiscuous handle and never starts a packet reader.
func checkCounterSample(t *testing.T, name string) {
	t.Helper()
	const minimumSnapshot = 1
	handle, err := openLive(Options{Iface: name, SnapLen: minimumSnapshot}.withDefaults())
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	rejectAll := []pcap.BPFInstruction{{Code: unix.BPF_RET | unix.BPF_K, K: 0}}
	if err := handle.SetBPFInstructionFilter(rejectAll); err != nil {
		t.Fatal(err)
	}
	live := &Live{done: make(chan struct{})}
	var observed pcap.Stats
	reader := statsReader{live: live, stats: func() (*pcap.Stats, error) {
		stats, err := handle.Stats()
		if err != nil {
			return nil, err
		}
		observed = *stats
		return stats, nil
	}}
	reader.sampleDrops()
	kernel, device, available := live.CaptureDrops()
	if !available || kernel != observed.PacketsDropped || device != observed.PacketsIfDropped {
		t.Fatalf("reported %d/%d available=%t, libpcap %+v", kernel, device, available, observed)
	}
	t.Logf("%s sample matched libpcap: kernel %d, interface %d", name, kernel, device)
}
