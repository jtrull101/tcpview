//go:build unix

package capture

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcap"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestOfflineReference compares indexed filtering and streamed exports against libpcap's BPF reader.
func TestOfflineReference(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, expression, bpf string
		count                 int
	}{
		{"HTTPS", "proto=tcp dport=443", "tcp dst port 443", 2},
		{"UDP", "proto=udp", "udp", 1},
		{"absent", "proto=tcp dport=22", "tcp dst port 22", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "reference.pcap")
			var data bytes.Buffer
			w := pcapgo.NewWriter(&data)
			if err := w.WriteFileHeader(65535, layers.LinkTypeEthernet); err != nil {
				t.Fatal(err)
			}
			for i, frame := range [][]byte{tcpPacket(t).Data(), udpPacket(t).Data(), tcpPacket(t).Data()} {
				info := gopacket.CaptureInfo{Timestamp: time.Unix(1700000000+int64(i), 123000), Length: len(frame) + i, CaptureLength: len(frame)}
				if err := w.WritePacket(info, frame); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			reference, err := pcap.OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reference.Close()
			if err := reference.SetBPFFilter(tc.bpf); err != nil {
				t.Fatal(err)
			}
			indexed, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, indexed.Close)
			query, err := filter.ParseExpression(tc.expression)
			if err != nil {
				t.Fatal(err)
			}
			var matches []int
			for i := range indexed.Len() {
				match := query.MatchesView(indexed.View(i))
				if match != query.Matches(indexed.Metadata(i)) {
					t.Fatalf("filter disagrees on record %d", i)
				}
				if match {
					matches = append(matches, i)
				}
			}
			output := filepath.Join(dir, "selected.pcapng")
			result, err := export.WriteSelection(output, indexed, matches)
			if err != nil || result.Packets != tc.count {
				t.Fatalf("export %v: %v", result, err)
			}
			actual, err := pcap.OpenOffline(output)
			if err != nil {
				t.Fatal(err)
			}
			defer actual.Close()
			if tc.count > 0 && actual.SnapLen() != reference.SnapLen() {
				t.Fatalf("snapshot length %d want %d", actual.SnapLen(), reference.SnapLen())
			}
			for i := range tc.count {
				want, expected, err := reference.ReadPacketData()
				if err != nil {
					t.Fatal(err)
				}
				got, info, err := actual.ReadPacketData()
				if err != nil || !bytes.Equal(got, want) || !info.Timestamp.Equal(expected.Timestamp) || info.Length != expected.Length || actual.LinkType() != reference.LinkType() {
					t.Fatalf("frame %d got %+v want %+v: %v", i, info, expected, err)
				}
			}
			for _, reader := range []*pcap.Handle{reference, actual} {
				if _, _, err := reader.ReadPacketData(); !errors.Is(err, io.EOF) {
					t.Fatalf("unexpected trailing frame: %v", err)
				}
			}
		})
	}
}
