package capture

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket/layers"

	"github.com/jtrull101/tcpview/internal/testsupport"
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
		fractionLimit := uint32(time.Second / time.Microsecond)
		if nano {
			magic, unit = nanoMagic, time.Nanosecond
			fractionLimit = uint32(time.Second / time.Nanosecond)
		}
		fraction %= fractionLimit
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
		want := time.Unix(int64(seconds), int64(fraction)*int64(unit))
		checkOfflineRoundTrip(t, ".pcap", data, bodies, want, captured, wire)
	})
}

// FuzzOfflinePCAPNG verifies that a section boundary resets byte order and interface numbering.
func FuzzOfflinePCAPNG(f *testing.F) {
	for _, big := range []bool{false, true} {
		for _, size := range []uint16{1, 2, 3, 4, ^uint16(0)} {
			f.Add(big, ^uint32(0), uint32(999999), size, uint16(17))
		}
	}
	f.Fuzz(func(t *testing.T, big bool, seconds, fraction uint32, size, omitted uint16) {
		const micros = uint64(time.Second / time.Microsecond)
		ticks := uint64(seconds)*micros + uint64(fraction)%micros
		captured := uint32(max(size, 1))
		wire := captured + uint32(omitted)
		bodies := [][]byte{bytes.Repeat([]byte{1}, int(captured)), bytes.Repeat([]byte{2}, int(captured))}
		for _, minor := range []uint16{0, 2} {
			var data []byte
			bigEndian := big
			for _, body := range bodies {
				var order binary.AppendByteOrder = binary.LittleEndian
				if bigEndian {
					order = binary.BigEndian
				}
				data = appendOfflineSection(data, order, minor, ticks, wire, body)
				bigEndian = !bigEndian
			}
			checkOfflineRoundTrip(t, ".pcapng", data, bodies, time.Unix(int64(seconds), int64(fraction%uint32(micros))*int64(time.Microsecond)), captured, wire)
		}
	})
}

// appendOfflineSection builds a single-interface Ethernet fixture independently of the exporter.
func appendOfflineSection(data []byte, order binary.AppendByteOrder, minor uint16, ticks uint64, wire uint32, body []byte) []byte {
	const (
		section        = 0x0a0d0d0a
		byteOrderMagic = 0x1a2b3c4d
		sectionBytes   = 28
		unknownLength  = ^uint64(0)
		interfaceBlock = 1
		interfaceBytes = 20
		enhancedPacket = 6
		packetOverhead = 32
		alignment      = 4
	)
	data = order.AppendUint32(data, section)
	data = order.AppendUint32(data, sectionBytes)
	data = order.AppendUint32(data, byteOrderMagic)
	data = order.AppendUint16(data, 1)
	data = order.AppendUint16(data, minor)
	data = order.AppendUint64(data, unknownLength)
	data = order.AppendUint32(data, sectionBytes)
	data = order.AppendUint32(data, interfaceBlock)
	data = order.AppendUint32(data, interfaceBytes)
	data = order.AppendUint16(data, uint16(layers.LinkTypeEthernet))
	data = order.AppendUint16(data, 0)
	data = order.AppendUint32(data, testsupport.Uint32(len(body)))
	data = order.AppendUint32(data, interfaceBytes)
	padding := -len(body) & (alignment - 1)
	length := testsupport.Uint32(packetOverhead + len(body) + padding)
	data = order.AppendUint32(data, enhancedPacket)
	data = order.AppendUint32(data, length)
	data = order.AppendUint32(data, 0)
	data = order.AppendUint32(data, uint32(ticks>>32))
	data = order.AppendUint32(data, uint32(ticks&math.MaxUint32))
	data = order.AppendUint32(data, testsupport.Uint32(len(body)))
	data = order.AppendUint32(data, wire)
	data = append(data, body...)
	data = append(data, make([]byte, padding)...)
	return order.AppendUint32(data, length)
}

// checkOfflineRoundTrip validates frame metadata, reverse export order and source immutability.
func checkOfflineRoundTrip(t *testing.T, suffix string, data []byte, bodies [][]byte, want time.Time, captured, wire uint32) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source"+suffix)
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
	for i, body := range bodies {
		p, err := file.Packet(i)
		if err != nil || !p.Time.Equal(want) || p.Length != int(wire) || p.SnapLength != captured || !bytes.Equal(p.Raw, body) {
			t.Fatalf("frame %d: time %v length %d snaplen %d error %v", i, p.Time, p.Length, p.SnapLength, err)
		}
	}
	checkOfflineExport(t, file, []int{1, 0})
}
