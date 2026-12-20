package store

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"reflect"
	"testing"
	"time"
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
			frame := archivePacket(time.Unix(42, 123).UTC(), "packet")
			frame.Raw = make([]byte, 1024)
			b.ReportAllocs()
			b.SetBytes(int64(len(frame.Raw)))
			for b.Loop() {
				if _, err := writer.encode(frame); err != nil {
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
	frame := archivePacket(time.Unix(42, 123).UTC(), "quote\"\n<escaped>")
	invalid := frame
	invalid.Time = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, packet := range []Packet{frame, invalid, {Time: frame.Time}, frame} {
		want, marshalErr := json.Marshal(packet)
		got, encodeErr := writer.encode(packet)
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
			record, err := encodeBinary(nil, frame)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := decodeBinary(record[binaryHeaderSize:], nil)
			if err != nil || !reflect.DeepEqual(got, frame) {
				t.Fatalf("address round trip %v to %v: %v", got.SrcIP, got.DstIP, err)
			}
		})
	}
}
