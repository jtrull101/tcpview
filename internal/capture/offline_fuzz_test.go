package capture

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket/layers"
)

// FuzzOfflineRoundTrip generates valid PCAP records independently of the reader and writer.
func FuzzOfflineRoundTrip(f *testing.F) {
	const maxSeconds = ^uint32(0)
	for _, big := range []bool{false, true} {
		for _, nano := range []bool{false, true} {
			f.Add(big, nano, uint32(0), uint32(0), uint16(1), uint16(0))
			f.Add(big, nano, maxSeconds, uint32(time.Second-1), ^uint16(0), uint16(17))
		}
	}
	f.Fuzz(func(t *testing.T, big, nano bool, seconds, fraction uint32, size, omitted uint16) {
		const microMagic, nanoMagic = 0xa1b2c3d4, 0xa1b23c4d
		const major, minor = 2, 4
		var order binary.AppendByteOrder = binary.LittleEndian
		if big {
			order = binary.BigEndian
		}
		magic, unit := uint32(microMagic), time.Microsecond
		if nano {
			magic, unit = nanoMagic, time.Nanosecond
		}
		fraction %= uint32(time.Second / unit)
		captured := uint32(max(size, 1))
		wire := captured + uint32(omitted)
		data := order.AppendUint32(nil, magic)
		data = order.AppendUint16(data, major)
		data = order.AppendUint16(data, minor)
		data = order.AppendUint64(data, 0)
		data = order.AppendUint32(data, captured)
		data = order.AppendUint32(data, uint32(layers.LinkTypeEthernet))
		bodies := [][]byte{bytes.Repeat([]byte{1}, int(captured)), bytes.Repeat([]byte{2}, int(captured))}
		for _, body := range bodies {
			data = order.AppendUint32(data, seconds)
			data = order.AppendUint32(data, fraction)
			data = order.AppendUint32(data, captured)
			data = order.AppendUint32(data, wire)
			data = append(data, body...)
		}
		path := filepath.Join(t.TempDir(), "source.pcap")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		file, err := OpenOffline(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, data) {
				t.Fatalf("source changed: %v", err)
			}
		}()
		if file.Len() != len(bodies) {
			t.Fatalf("indexed %d packets", file.Len())
		}
		want := time.Unix(int64(seconds), int64(fraction)*int64(unit))
		for i, body := range bodies {
			p, err := file.Packet(i)
			if err != nil || !p.Time.Equal(want) || p.Length != int(wire) || p.SnapLength != captured || !bytes.Equal(p.Raw, body) {
				t.Fatalf("frame %d: time %v length %d snaplen %d error %v", i, p.Time, p.Length, p.SnapLength, err)
			}
		}
		checkOfflineExport(t, file, []int{1, 0})
	})
}
