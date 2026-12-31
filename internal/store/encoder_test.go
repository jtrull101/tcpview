package store

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// BenchmarkArchiveEncoder isolates allocations from directory scans, the queue and disk writes.
func BenchmarkArchiveEncoder(b *testing.B) {
	for _, tc := range []struct {
		name   string
		binary bool
	}{
		{"JSONL", false},
		{"binary", true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			writer, err := NewArchive(ArchiveOptions{Dir: b.TempDir(), Binary: tc.binary})
			if err != nil {
				b.Fatal(err)
			}
			defer testsupport.Cleanup(b, writer.Close)
			frame := archivePacket(time.Unix(42, 123).UTC(), "packet")
			frame.Raw = make([]byte, 1024)
			b.ReportAllocs()
			b.SetBytes(int64(len(frame.Raw)))
			for b.Loop() {
				if _, err := writer.encode(&frame); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestArchiveEncoder verifies the JSONL stream after reuse and a failed timestamp conversion.
func TestArchiveEncoder(t *testing.T) {
	t.Parallel()
	writer, err := NewArchive(ArchiveOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	frame := archivePacket(time.Unix(42, 123).UTC(), "quote\"\n<escaped>")
	invalid := frame
	invalid.Time = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, packet := range []Packet{frame, invalid, {Time: frame.Time}, frame} {
		want, marshalErr := json.Marshal(packet)
		got, encodeErr := writer.encode(&packet)
		if !reflect.DeepEqual(writer.jsonInput, Packet{}) {
			t.Fatal("retained packet after encoding")
		}
		if (marshalErr == nil) != (encodeErr == nil) {
			t.Fatalf("marshal %v encode %v", marshalErr, encodeErr)
		}
		if marshalErr == nil && !bytes.Equal(got, append(want, '\n')) {
			t.Fatal("JSONL bytes changed")
		}
		if !reflect.DeepEqual(frame, archivePacket(frame.Time, "quote\"\n<escaped>")) {
			t.Fatal("modified input")
		}
	}
}

// TestArchiveMissingAddresses keeps non-IP traffic on the live path without changing JSONL bytes.
func TestArchiveMissingAddresses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		src, dst netip.Addr
	}{
		{"no source", netip.Addr{}, netip.MustParseAddr("192.0.2.1")},
		{"no destination", netip.MustParseAddr("2001:db8::1"), netip.Addr{}},
		{"neither", netip.Addr{}, netip.Addr{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := archivePacket(time.Unix(42, 123).UTC(), "")
			p.SrcIP, p.DstIP = tc.src, tc.dst
			p.Raw = make([]byte, 1024)
			p.Summary = p.String()
			want, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			got := appendLiveLine(nil, &p)
			if !bytes.Equal(got, append(want, '\n')) {
				t.Fatalf("live encoding of missing endpoints produced %d bytes, want %d", len(got), len(want)+1)
			}
			p.Summary = "\xff"
			if appendLiveLine(got[:0], &p) != nil {
				t.Fatal("invalid text bypassed standard encoding")
			}
		})
	}
}

// TestArchiveEncoderAddresses checks that address scratch space never aliases the other endpoint.
func TestArchiveEncoderAddresses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, dst string }{
		{"IPv4", "192.0.2.1", "198.51.100.2"},
		{"IPv6", "2001:db8::1", "2001:db8::2"},
		{"scoped", "fe80::1%eth0", "fe80::2%eth1"},
		{"mapped", "::ffff:192.0.2.1", "192.0.2.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frame := archivePacket(time.Unix(42, 123).UTC(), "address")
			frame.SrcIP, frame.DstIP = netip.MustParseAddr(tc.src), netip.MustParseAddr(tc.dst)
			record, err := encodeBinary(nil, &frame, false)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := new(binaryDecoder).decodeBinary(record[binaryHeaderSize:], nil)
			if err != nil || !reflect.DeepEqual(got, frame) {
				t.Fatalf("address round trip %v to %v: %v", got.SrcIP, got.DstIP, err)
			}
		})
	}
}

// TestArchiveEncoderCompatibility requires byte-for-byte compatibility across live and unusual records.
func TestArchiveEncoderCompatibility(t *testing.T) {
	t.Parallel()
	live := archivePacket(time.Unix(42, 123).In(time.FixedZone("offset", -18000)), "")
	live.Raw = bytes.Repeat([]byte{0xfb, 0xff, 0x01, 0}, 256)
	live.HasLinkType = true
	live.LinkType = 1
	live.Summary = live.String()
	if appendLiveLine(nil, &live) == nil {
		t.Fatal("ordinary live packet fell back to standard encoding")
	}
	for _, tc := range []struct {
		name   string
		change func(*Packet)
	}{
		{"live", func(p *Packet) { p.InterfaceOffset = 11; p.SectionOffset = 7; p.SnapLength = 65535 }},
		{"metadata", func(p *Packet) { p.MetadataOnly = true; p.Raw = nil; p.Summary = "" }},
		{"empty", func(p *Packet) { p.Raw = []byte{}; p.LinkType = 0 }},
		{"invalid destination", func(p *Packet) { p.DstIP = netip.Addr{} }},
		{"invalid address", func(p *Packet) { p.SrcIP = netip.Addr{} }},
		{"IPv6", func(p *Packet) {
			p.SrcIP = netip.MustParseAddr("2001:db8::1")
			p.DstIP = netip.MustParseAddr("::ffff:192.0.2.1")
		}},
		{"source zone", func(p *Packet) { p.SrcIP = netip.MustParseAddr("fe80::1").WithZone("a&b") }},
		{"destination zone", func(p *Packet) { p.DstIP = netip.MustParseAddr("fe80::2").WithZone("a<b") }},
		{"limits", func(p *Packet) {
			p.Length = -1
			p.SrcPort = 0
			p.DstPort = 65535
			p.LinkType = 65535
			p.HasLinkType = false
			p.Raw = []byte{1, 2}
		}},
		{"escaped interface", func(p *Packet) { p.Iface = "a\"b" }},
		{"escaped protocol", func(p *Packet) { p.Proto = "\\test" }},
		{"control", func(p *Packet) { p.Summary = "\x1f" }},
		{"space", func(p *Packet) { p.Summary = " " }},
		{"unicode", func(p *Packet) { p.Summary = "a\u2028b" }},
		{"first non-ASCII", func(p *Packet) { p.Summary = "\x80" }},
		{"invalid UTF-8", func(p *Packet) { p.Summary = "\xff" }},
		{"html", func(p *Packet) { p.Summary = "<tag>&" }},
		{"ampersand", func(p *Packet) { p.Summary = "a&b" }},
		{"arrows", func(p *Packet) { p.Summary = ">>a>" }},
		{"invalid time", func(p *Packet) { p.Time = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := NewArchive(ArchiveOptions{Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			p := live
			tc.change(&p)
			for _, v := range []Packet{live, p, {}, live} {
				want, expectedErr := json.Marshal(v)
				got, err := a.encode(&v)
				if (err != nil) != (expectedErr != nil) || err == nil && !bytes.Equal(got, append(want, '\n')) {
					t.Fatalf("got %q (%v) want %q (%v)", got, err, want, expectedErr)
				}
			}
		})
	}
}

// FuzzArchiveEncoder compares every accepted fast-path record with the standard JSON wire format.
func FuzzArchiveEncoder(f *testing.F) {
	f.Add("eth0", "TCP", "two blocks and tail", []byte("abcdefghijklmn"), int64(42), uint16(1), true, false)
	f.Add("eth0", "TCP", "a > b", []byte{1, 2, 3}, int64(42), uint16(1), true, false)
	f.Add("", "UDP", "", []byte{}, int64(-1), uint16(0), false, true)
	f.Fuzz(func(t *testing.T, iface, proto, summary string, raw []byte, seconds int64, link uint16, known, metadata bool) {
		p := archivePacket(time.Unix(seconds, 123).UTC(), summary)
		p.Iface, p.Proto, p.Raw, p.LinkType, p.HasLinkType, p.MetadataOnly = iface, Proto(proto), raw, link, known, metadata
		if got := appendLiveLine(nil, &p); got != nil {
			want, err := json.Marshal(p)
			if err != nil || !bytes.Equal(got, append(want, '\n')) {
				t.Fatalf("JSON mismatch for %d-byte record: %v", len(got), err)
			}
		}
	})
}

// TestArchiveEncoderPayload covers both halves of every 24-bit group and all padding lengths.
func TestArchiveEncoderPayload(t *testing.T) {
	t.Parallel()
	const combinations = 1 << 12
	// Pair each high half with its complement so swapped halves cannot match.
	var groups []byte
	for high := range combinations {
		low := combinations - 1 - high
		// The middle byte combines the low nibble of high and the top nibble of low.
		groups = append(groups, byte(high>>4), testsupport.Uint8((high&0xf)<<4|low>>8), testsupport.Uint8(low&math.MaxUint8))
		pair := groups[len(groups)-3:]
		if int(pair[0])<<4|int(pair[1])>>4 != high || int(pair[1]&0xf)<<8|int(pair[2]) != low {
			t.Fatalf("wrong fixture halves for %d and %d: %x", high, low, pair)
		}
	}
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"empty", nil}, {"one byte", []byte{255}}, {"two bytes", []byte{0, 255}},
		{"one group", []byte{0, 127, 255}}, {"all pairs", groups},
		{"one padding byte", groups[1:]}, {"two padding bytes", groups[2:]},
		{"large frame", bytes.Repeat(groups, 128)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const prefix = "payload:"
			want := base64.StdEncoding.AppendEncode([]byte(prefix), tc.raw)
			reuse := make([]byte, len(prefix), len(want))
			copy(reuse, prefix)
			for _, dst := range [][]byte{reuse, []byte(prefix)} {
				got := appendPayload(dst, tc.raw)
				if !bytes.Equal(got, want) {
					t.Fatalf("wrong Base64 for %d bytes at capacity %d", len(tc.raw), cap(dst))
				}
			}
			if got := appendPayload(reuse, tc.raw); &got[0] != &reuse[0] {
				t.Fatal("allocated despite exact capacity")
			}
		})
	}
}

// TestArchiveEncoderBlocks verifies maximal six-byte consumption without reading past the input.
func TestArchiveEncoderBlocks(t *testing.T) {
	t.Parallel()
	input := []byte("abcdefghijklmnopqrst")
	for _, tc := range []struct {
		name           string
		size, consumed int
	}{
		{"empty", 0, 0}, {"short read", 7, 0}, {"one read", 8, 6}, {"one spare byte", 9, 6},
		{"before second read", 13, 6}, {"two reads", 14, 12}, {"three reads", 20, 18},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := input[:tc.size:tc.size]
			encoded, tail := appendPayloadBlocks(nil, raw)
			want := base64.StdEncoding.AppendEncode(nil, raw[:tc.consumed])
			if !bytes.Equal(encoded, want) || !bytes.Equal(tail, raw[tc.consumed:]) {
				t.Fatalf("encoded %q with remainder %q, want %q with %q", encoded, tail, want, raw[tc.consumed:])
			}
		})
	}
}
