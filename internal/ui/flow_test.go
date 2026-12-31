package ui

import (
	"bytes"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestFlowKey checks endpoint identity across address families and transport protocols.
func TestFlowKey(t *testing.T) {
	t.Parallel()
	ipv4 := netip.MustParseAddr("192.0.2.1")
	ipv6 := netip.MustParseAddr("2001:db8::1")
	for _, tc := range []struct {
		name     string
		proto    store.Proto
		src, dst netip.Addr
		want     bool
	}{
		{"TCP IPv4", store.ProtoTCP, ipv4, ipv4, true},
		{"UDP IPv6", store.ProtoUDP, ipv6, ipv6, true},
		{"missing source", store.ProtoUDP, netip.Addr{}, ipv4, false},
		{"missing destination", store.ProtoTCP, ipv6, netip.Addr{}, false},
		{"ICMP", store.ProtoICMP, ipv4, ipv4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := store.Packet{Proto: tc.proto, Iface: "eth0", SrcIP: tc.src, DstIP: tc.dst, DstPort: 53}
			k := direction(p.View())
			if k.supported() != tc.want || k.src.Addr() != tc.src || k.dst.Addr() != tc.dst || k.src.Port() != 0 || k.dst.Port() != 53 || k.iface != p.Iface || k.proto != p.Proto {
				t.Fatal(k)
			}
		})
	}
}

// flowFixture repeats complete classic PCAP records from the pinned module without changing frame bytes.
func flowFixture(t testing.TB, name string, copies int) (Model, string) {
	t.Helper()
	root, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/gopacket/gopacket").Output()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), name))
	if err != nil {
		t.Fatal(err)
	}
	const header = 24
	path := filepath.Join(t.TempDir(), "fixture.pcap")
	if copies > 1 {
		body := bytes.Repeat(data[header:], copies)
		data = append(data[:header], body...)
	}
	if err := os.WriteFile(path, data, 0400); err != nil {
		t.Fatal(err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	return NewOfflineModel(name, file), path
}

// flowPress routes keys and delivers verified detail reads before the next interaction.
func flowPress(m *Model, keys ...string) {
	for _, key := range keys {
		next, cmd := m.Update(keyMsg(key))
		*m = next.(Model)
		if cmd != nil && m.offline.wanted != nil {
			ready, _ := m.Update(cmd())
			*m = ready.(Model)
		}
	}
}

// TestFlowNavigation checks file order, directional totals, export and restoration across pages.
func TestFlowNavigation(t *testing.T) {
	t.Parallel()
	const copies = 2000
	m, _ := flowFixture(t, "layers/testdata/bacnet-devobjref.pcap", copies)
	flowPress(&m, "end", "up", "f")
	if len(m.offline.matches) != 4*copies || m.offline.position != 4*copies-1 || !strings.Contains(m.View(), "Flow UDP 192.168.1.1:47808 → 192.168.1.100:47808 • 4000 frames / 400000 B • reverse 4000 frames / 236000 B") {
		t.Fatal(m.View())
	}
	flowPress(&m, "home", "enter")
	if m.state != viewDetail || m.selected.Length != 59 {
		t.Fatal("wrong first frame")
	}
	flowPress(&m, "x")
	dir := t.TempDir()
	m.SetExportDir(dir)
	completeOfflineExport(t, &m)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("export %v: %v", err, m.err)
	}
	exported, err := capture.OpenOffline(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, exported.Close)
	if exported.Len() != 4*copies {
		t.Fatal(exported.Len())
	}
	for i := range exported.Len() {
		if p := exported.Metadata(i); p.SrcPort != 47808 || p.DstPort != 47808 || p.Length != []int{59, 135, 59, 65}[i%4] {
			t.Fatalf("wrong export at %d", i)
		}
	}
	flowPress(&m, "f")
	if m.offline.position != 6*copies-2 || len(m.offline.matches) != 6*copies || m.offline.flow != nil {
		t.Fatal("lost original selection")
	}
	start := time.Now()
	for range 100 {
		flowPress(&m, "f", "f")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("100 flow selections exceeded ten seconds")
	}
}

// TestFlowFilter checks that applying a directional filter never widens the export scope.
func TestFlowFilter(t *testing.T) {
	t.Parallel()
	m, _ := flowFixture(t, "pcap/test_ethernet.pcap", 1)
	flowPress(&m, "f")
	if f := m.offline.flow; f == nil || f.forward.frames != 5 || f.reverse.frames != 5 {
		t.Fatal(f)
	}
	flowPress(&m, "/")
	m.filterBar.input.SetValue("dport=80")
	flowPress(&m, "enter")
	if m.offline.flow != nil {
		t.Fatal("stale flow after applying filter")
	}
	flowPress(&m, "f")
	if f := m.offline.flow; f == nil || f.forward.frames != 5 || f.reverse.frames != 0 || len(m.offline.matches) != 5 {
		t.Fatal(f)
	}
	if &m.offline.matches[0] != &m.offline.flow.parent[0] {
		t.Fatal("copied the complete filtered flow")
	}
}

// TestFlowRecovery verifies metadata-only navigation survives a stale file and detail recovers after repair.
func TestFlowRecovery(t *testing.T) {
	t.Parallel()
	m, path := flowFixture(t, "pcap/test_ethernet.pcap", 1)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	touch := func(at time.Time) func() {
		return func() {
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := chaos.Builder{Name: "changed capture", Faults: []chaos.Fault{{Inject: touch(info.ModTime().Add(time.Hour)), Remediate: touch(info.ModTime())}},
		During: []func(*testing.T){func(t *testing.T) {
			flowPress(&m, "f", "d")
			if !strings.Contains(m.View(), "SYN 1 • SYN-ACK 1 • FIN 2 • RST 0") {
				t.Fatal(m.View())
			}
			flowPress(&m, "x", "enter")
			if m.offline.flow == nil || m.state == viewDetail || m.err == nil {
				t.Fatal("stale frame opened")
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			flowPress(&m, "enter")
			if m.state != viewDetail || m.err != nil || m.offline.flow == nil {
				t.Fatal("detail failed after restore")
			}
		}},
	}.Build()
	run(t)
}

// TestOneSidedFlow uses a capture containing one TCP SYN and no reply.
func TestOneSidedFlow(t *testing.T) {
	t.Parallel()
	m, _ := flowFixture(t, "pcapgo/tests/epb.pcapng", 1)
	flowPress(&m, "f")
	if f := m.offline.flow; f == nil || f.forward.frames != 1 || f.reverse != (flowTotals{}) || len(m.offline.matches) != 1 {
		t.Fatal(f)
	}
}

// TestFlowInterfaceIdentity isolates identical endpoints even when labels and link types collide.
func TestFlowInterfaceIdentity(t *testing.T) {
	t.Parallel()
	fixture, _ := flowFixture(t, "pcap/test_ethernet.pcap", 1)
	packet, err := fixture.offline.file.Packet(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                 string
		sections, interfaces int
	}{
		{"same section", 1, 2}, {"reused index", 2, 1}, {"many interfaces", 32, 32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var data bytes.Buffer
			for range tc.sections {
				writeFlowSection(t, &data, packet, tc.interfaces)
			}
			dir := t.TempDir()
			original := filepath.Join(dir, "original.pcapng")
			if err := os.WriteFile(original, data.Bytes(), 0400); err != nil {
				t.Fatal(err)
			}
			file, err := capture.OpenOffline(original)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			m := NewOfflineModel("original", file)
			destination := filepath.Join(dir, "export.pcapng")
			if _, err := export.WriteSelection(destination, file, m.offline.matches); err != nil {
				t.Fatal(err)
			}
			reopened, err := capture.OpenOffline(destination)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, reopened.Close)
			for _, input := range []*capture.Offline{file, reopened} {
				model := NewOfflineModel("interfaces", input)
				if input.Len() != tc.sections*tc.interfaces*2 {
					t.Fatal(input.Len())
				}
				flowPress(&model, "end", "f")
				if len(model.offline.matches) != 2 || model.offline.matches[0] != input.Len()-2 || model.offline.position != 1 || input.Metadata(input.Len()-1).Iface != "eth0" {
					t.Errorf("reopened=%t selected %d of %d at %d", input == reopened, len(model.offline.matches), input.Len(), model.offline.position)
				}
			}
		})
	}
}

// writeFlowSection emits two copies of the same frame per identically named interface.
func writeFlowSection(t *testing.T, out *bytes.Buffer, packet store.Packet, count int) {
	t.Helper()
	iface := pcapgo.NgInterface{Name: "eth0", LinkType: layers.LinkTypeEthernet}
	w, err := pcapgo.NewNgWriterInterface(out, iface, pcapgo.DefaultNgWriterOptions)
	if err != nil {
		t.Fatal(err)
	}
	for index := range count {
		if index != 0 {
			if _, err := w.AddInterface(iface); err != nil {
				t.Fatal(err)
			}
		}
		info := gopacket.CaptureInfo{Timestamp: packet.Time, Length: packet.Length, CaptureLength: len(packet.Raw), InterfaceIndex: index}
		for range 2 {
			if err := w.WritePacket(info, packet.Raw); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
}

// TestFlowReuse checks repeat selections, cursor changes and filter invalidation.
func TestFlowReuse(t *testing.T) {
	t.Parallel()
	m, _ := flowFixture(t, "pcap/test_ethernet.pcap", 1)
	flowPress(&m, "f")
	first := m.offline.flow
	flowPress(&m, "down", "f", "f")
	if first == nil || m.offline.flow != first || m.offline.position != 0 {
		t.Fatal("repeated selection rebuilt or moved")
	}
	flowPress(&m, "f", "down", "f")
	if m.offline.flow == nil || m.offline.flow == first || m.offline.position != 1 {
		t.Fatal("selection reused across positions")
	}
	flowPress(&m, "f", "up", "f", "f", "/")
	m.filterBar.input.SetValue("dport=80")
	flowPress(&m, "enter", "f")
	if m.offline.flow == nil || len(m.offline.matches) != 5 || m.offline.flow.reverse.frames != 0 {
		t.Fatal("stale unfiltered flow")
	}
}

// TestParallelFlow checks both directions and file order across a split inside a conversation.
func TestParallelFlow(t *testing.T) {
	t.Parallel()
	const copies = 10923
	m, _ := flowFixture(t, "layers/testdata/bacnet-devobjref.pcap", copies)
	flowPress(&m, "end", "up", "f")
	f := m.offline.flow
	if f == nil || len(f.matches) != 4*copies || f.forward != (flowTotals{frames: 2 * copies, bytes: 200 * copies}) || f.reverse != (flowTotals{frames: 2 * copies, bytes: 118 * copies}) || m.offline.position != 4*copies-1 {
		t.Fatal("wrong bidirectional totals or selected row across the split")
	}
	for i, index := range f.matches {
		if i > 0 && index <= f.matches[i-1] {
			t.Fatalf("out of order at %d", i)
		}
	}
	flowPress(&m, "f")
	if m.offline.position != 6*copies-2 || len(m.offline.matches) != 6*copies {
		t.Fatal("parent selection changed")
	}
}

// BenchmarkFreshFlow alternates selected parent rows to force a new scan on every iteration.
func BenchmarkFreshFlow(b *testing.B) {
	const copies = 1 << 16
	const recordsPerCopy, selectedFromEnd = 6, 2
	m, _ := flowFixture(b, "layers/testdata/bacnet-devobjref.pcap", copies)
	offset := selectedFromEnd
	b.ReportAllocs()
	for b.Loop() {
		m.offline.position = len(m.offline.matches) - offset
		m.loadPage()
		flowPress(&m, "f")
		f := m.offline.flow
		if f == nil || f.forward != (flowTotals{frames: 2 * copies, bytes: 200 * copies}) || f.reverse != (flowTotals{frames: 2 * copies, bytes: 118 * copies}) {
			b.Fatal("wrong fresh flow totals")
		}
		flowPress(&m, "f")
		if offset == selectedFromEnd {
			offset += recordsPerCopy
		} else {
			offset = selectedFromEnd
		}
	}
}
