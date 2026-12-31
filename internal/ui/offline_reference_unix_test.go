//go:build unix

package ui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gopacket/gopacket/pcap"
	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestOfflineReferenceWorkflow drives keyboard actions against the pinned module's independent captures.
func TestOfflineReferenceWorkflow(t *testing.T) {
	t.Parallel()
	root, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/gopacket/gopacket").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, query, bpf          string
		total, count, forward, backward int
	}{
		{"HTTP", "pcap/test_ethernet.pcap", "proto=tcp dport=80", "tcp dst port 80", 10, 5, 4, 0},
		{"UDP timestamps", "layers/testdata/bacnet-devobjref.pcap", "proto=udp", "udp", 6, 6, 3, 2},
		{"big endian", "pcapgo/tests/be/test001.pcapng", "proto=udp dport=67", "udp dst port 67", 4, 2, 1, 0},
		{"little endian", "pcapgo/tests/le/test001.pcapng", "proto=udp dport=67", "udp dst port 67", 4, 2, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			original, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), tc.path))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "source")
			if err := os.WriteFile(path, original, 0400); err != nil {
				t.Fatal(err)
			}
			file, err := capture.OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			m := NewOfflineModel("fixture", file)
			press := func(key string) { flowPress(&m, key) }
			press("/")
			m.filterBar.input.SetValue(tc.query)
			press("enter")
			if file.Len() != tc.total || len(m.offline.matches) != tc.count {
				t.Fatalf("total %d matches %v", file.Len(), m.offline.matches)
			}
			for _, step := range []struct {
				key  string
				want int
			}{{"right", tc.forward}, {"left", tc.backward}, {"home", 0}} {
				press(step.key)
				if m.offline.position != step.want {
					t.Fatalf("%s moved to %d, want %d", step.key, m.offline.position, step.want)
				}
			}
			dir := t.TempDir()
			m.SetExportDir(dir)
			completeOfflineExport(t, &m)
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || m.err != nil {
				t.Fatalf("export %v: %v", err, m.err)
			}
			reference := openReference(t, path)
			if err := reference.SetBPFFilter(tc.bpf); err != nil {
				t.Fatal(err)
			}
			exported := openReference(t, filepath.Join(dir, entries[0].Name()))
			for i := range tc.count {
				want, info, err := reference.ReadPacketData()
				if err != nil {
					t.Fatal(err)
				}
				press("enter")
				if m.state != viewDetail || !bytes.Equal(m.selected.Raw, want) || !m.selected.Time.Equal(info.Timestamp) || m.selected.Length != info.Length {
					t.Fatalf("detail differs at frame %d: %v", i, m.err)
				}
				got, actual, err := exported.ReadPacketData()
				if err != nil || !bytes.Equal(got, want) || !actual.Timestamp.Equal(info.Timestamp) || actual.Length != info.Length || reference.LinkType() != exported.LinkType() {
					t.Fatalf("export differs at frame %d: %v", i, err)
				}
				press("x")
				press("down")
			}
			for _, reader := range []*pcap.Handle{reference, exported} {
				if _, _, err := reader.ReadPacketData(); !errors.Is(err, io.EOF) {
					t.Fatalf("expected EOF, got %v", err)
				}
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(original, after) {
				t.Fatalf("input changed: %v", err)
			}
		})
	}
}

// openReference registers libpcap cleanup even when a frame assertion fails.
func openReference(t *testing.T, path string) *pcap.Handle {
	t.Helper()
	reader, err := pcap.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reader.Close)
	return reader
}
