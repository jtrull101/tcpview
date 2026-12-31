package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// These values are part of the v1 file format, independent of the writer's constants.
const (
	summaryBit        = 0x04
	summaryInputLimit = 128
)

// binarySample encodes through the production format selector without requiring Linux writeback.
func binarySample(t *testing.T, p Packet, hdd bool) []byte {
	t.Helper()
	a := Archive{opts: ArchiveOptions{Binary: true, HDD: hdd}}
	out, err := a.encode(&p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestHDDSummaryFormat fixes both byte layouts and the v1 summary spelling.
func TestHDDSummaryFormat(t *testing.T) {
	t.Parallel()
	const (
		stamp           = "1970-01-01T00:00:42.000000123Z"
		summary         = stamp + " UDP 192.0.2.1:53 > 198.51.100.2:65535 len=1066"
		fields          = "\x1e" + stamp + "\x04\xc0\x00\x02\x01\x04\xc6\x33\x64\x02\x04eth0\x03UDP"
		portsLinkLength = "\x35\x00\xff\xff\x01\x00\xd4\x10"
		payload         = "\xaa\xbb\x00"
	)
	p := Packet{Time: time.Unix(42, 123).UTC(), Iface: "eth0", Proto: ProtoUDP,
		SrcIP: netip.MustParseAddr("192.0.2.1"), SrcPort: 53,
		DstIP: netip.MustParseAddr("198.51.100.2"), DstPort: 65535,
		Length: 1066, LinkType: 1, HasLinkType: true, Raw: []byte(payload), Summary: summary}
	for _, tc := range []struct {
		name  string
		hdd   bool
		text  string
		flags byte
	}{
		{"ordinary", false, summary, 0x01},
		{"HDD", true, "", 0x05},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := append([]byte(fields), testsupport.Uint8(len(tc.text)))
			body = append(body, tc.text...)
			body = append(body, portsLinkLength...)
			body = append(body, tc.flags)
			body = append(body, payload...)
			want := binary.LittleEndian.AppendUint32(nil, testsupport.Uint32(len(body)))
			want = binary.LittleEndian.AppendUint32(want, crc32.Checksum(body, crc32.MakeTable(crc32.Castagnoli)))
			want = append(want, "TCPVIEW\x01"...)
			want = append(want, body...)
			if got := binarySample(t, p, tc.hdd); !bytes.Equal(got, want) {
				t.Errorf("encoded %x want %x", got, want)
			}
			got, skipped, err := readBinary(bytes.NewReader(want))
			if err != nil || skipped != 0 || !reflect.DeepEqual(got, []Packet{p}) {
				t.Fatalf("decoded %#v skipped %d: %v", got, skipped, err)
			}
		})
	}
}

// TestHDDSummaryEligibility checks exact equality and requires fallback records to remain byte-identical.
func TestHDDSummaryEligibility(t *testing.T) {
	t.Parallel()
	const protocolLimit = summaryInputLimit - len("1970-01-01T00:00:42Z") - 8 // Two IPv4 addresses.
	for _, tc := range []struct {
		name    string
		prepare func(*Packet)
		change  func(*Packet)
		derived bool
	}{
		{"no link", nil, nil, true},
		{"scoped and mapped", func(p *Packet) {
			p.SrcIP = netip.MustParseAddr("fe80::1%en0")
			p.DstIP = netip.MustParseAddr("::ffff:192.0.2.1")
			p.DstPort = 0
		}, nil, true},
		{"no addresses or protocol", func(p *Packet) {
			p.Proto = ""
			p.SrcIP, p.DstIP = netip.Addr{}, netip.Addr{}
			p.Length = -1
		}, nil, true},
		{"timestamp spelling", func(p *Packet) { p.Time = p.Time.In(time.FixedZone("seconds", 30)) }, nil, true},
		{"limit", func(p *Packet) { p.Proto = Proto(strings.Repeat("p", protocolLimit)) }, nil, true},
		{"over limit", func(p *Packet) { p.Proto = Proto(strings.Repeat("p", protocolLimit+1)) }, nil, false},
		{"long zone", func(p *Packet) { p.DstIP = netip.MustParseAddr("fe80::1").WithZone(strings.Repeat("z", 4096)) }, nil, false},
		{"custom", nil, func(p *Packet) { p.Summary = "custom \x00\xff" }, false},
		{"empty", nil, func(p *Packet) { p.Summary = "" }, false},
		{"stale", nil, func(p *Packet) { p.Length++ }, false},
		{"same size", nil, func(p *Packet) { p.SrcPort++ }, false},
		{"metadata", nil, func(p *Packet) { p.MetadataOnly = true; p.Raw = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := archivePacket(time.Unix(42, 0).UTC(), "")
			if tc.prepare != nil {
				tc.prepare(&p)
			}
			p.Summary = p.String()
			if tc.change != nil {
				tc.change(&p)
			}
			plain := binarySample(t, p, false)
			compact := binarySample(t, p, true)
			flags := compact[len(compact)-len(p.Raw)-1]
			if (flags&summaryBit != 0) != tc.derived || bytes.Equal(plain, compact) == tc.derived {
				t.Fatalf("flags %02x plain %d HDD %d", flags, len(plain), len(compact))
			}
			got, skipped, err := readBinary(bytes.NewReader(append(plain, compact...)))
			if err != nil || skipped != 0 || len(got) != 2 || !reflect.DeepEqual(got[0], got[1]) || got[1].Summary != p.Summary {
				t.Fatalf("read %d skipped %d, want exact summary %q: %v", len(got), skipped, p.Summary, err)
			}
		})
	}
}

// TestHDDSummaryCorruption rejects contradictory summaries even outside the selected time range.
func TestHDDSummaryCorruption(t *testing.T) {
	t.Parallel()
	stamp := time.Unix(42, 0).UTC()
	for _, tc := range []struct {
		name       string
		alter      func(*Packet)
		crcFailure bool
	}{
		{"metadata", func(p *Packet) { p.MetadataOnly = true }, false},
		{"literal", func(p *Packet) { p.Summary = "hidden" }, false},
		{"over limit", func(p *Packet) { p.Proto = Proto(strings.Repeat("p", summaryInputLimit)) }, false},
		{"checksum", func(*Packet) {}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := Packet{Time: stamp}
			tc.alter(&p)
			record := binarySample(t, p, false)
			record[len(record)-1] |= summaryBit
			if !tc.crcFailure {
				binary.LittleEndian.PutUint32(record[checksumOffset:], crc32.Checksum(record[binaryHeaderSize:], checksumTable))
			}
			next := archivePacket(stamp.Add(time.Second), "")
			next.Summary = next.String()
			stream := append(record, binarySample(t, next, true)...)
			for _, window := range []*packetWindow{nil, {from: next.Time, to: next.Time}} {
				got, skipped, err := decodeBinarySection(bytes.NewReader(stream), "", nil, window)
				var corrupt *CorruptLinesError
				if !errors.As(err, &corrupt) || corrupt.Lines != 1 || skipped != 1 || !reflect.DeepEqual(got, []Packet{next}) {
					t.Fatalf("returned %d skipped %d: %v", len(got), skipped, err)
				}
			}
		})
	}
}

// FuzzBinarySummary compares literal and compact decoding across zones, custom text and lengths.
func FuzzBinarySummary(f *testing.F) {
	f.Add(int16(30), int32(1066), "UDP", "en0", "")
	f.Add(int16(-18000), int32(0), "", "", "custom")
	f.Add(int16(0), int32(-1), "TCP", strings.Repeat("z", summaryInputLimit), "")
	f.Fuzz(func(t *testing.T, offset int16, length int32, proto, zone, suffix string) {
		p := archivePacket(time.Unix(42, 123).In(time.FixedZone("", int(offset))), "")
		p.Length, p.Proto = int(length), Proto(proto)
		p.DstIP = netip.MustParseAddr("fe80::1").WithZone(zone)
		p.Summary = p.String() + suffix
		plain := binarySample(t, p, false)
		compact := binarySample(t, p, true)
		var decoder binaryDecoder
		want, match, err := decoder.decodeBinary(plain[binaryHeaderSize:], nil)
		if err != nil || !match || want.Summary != p.Summary {
			t.Fatalf("literal record lost its summary: %v", err)
		}
		got, match, err := decoder.decodeBinary(compact[binaryHeaderSize:], nil)
		if err != nil || !match || !reflect.DeepEqual(got, want) {
			t.Fatalf("compact record disagrees with literal record: %v", err)
		}
	})
}
