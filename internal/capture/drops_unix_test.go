//go:build unix

package capture

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcap"
	"github.com/gopacket/gopacket/pcapgo"
)

// TestOfflineDropStats exercises a real libpcap handle without capturing host traffic.
func TestOfflineDropStats(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "synthetic.pcap")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := pcapgo.NewWriter(f)
	const snapLen = 65535
	if err := w.WriteFileHeader(snapLen, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	frame := ethTCPFrame(t)
	info := gopacket.CaptureInfo{Timestamp: time.Unix(1700000000, 0), Length: len(frame), CaptureLength: len(frame)}
	if err := w.WritePacket(info, frame); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	handle, err := pcap.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	live := newLiveFromSource(handle, handle.LinkType(), "offline", handle.Close)
	t.Cleanup(func() {
		if err := live.Close(); err != nil {
			t.Error(err)
		}
	})
	p, ok := <-live.Packets()
	if !ok || p.Length != len(frame) {
		t.Fatal("missing synthetic frame")
	}
	if _, _, ok := live.CaptureDrops(); ok {
		t.Fatal("offline capture reported live statistics")
	}
	if _, ok := <-live.Packets(); ok {
		t.Fatal("unexpected extra frame")
	}
}
