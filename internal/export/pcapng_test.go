package export

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

func exportPacket(t time.Time, raw string) store.Packet {
	return store.Packet{
		Time:    t,
		Iface:   "eth0",
		SrcIP:   netip.MustParseAddr("10.0.0.1"),
		DstIP:   netip.MustParseAddr("10.0.0.2"),
		SrcPort: 1234,
		DstPort: 443,
		Proto:   store.ProtoTCP,
		Length:  len(raw),
		Raw:     []byte(raw),
	}
}

func readBackPcapNG(t *testing.T, path string) [][]byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer testsupport.Cleanup(t, f.Close)

	r, err := pcapgo.NewNgReader(f, pcapgo.DefaultNgReaderOptions)
	if err != nil {
		t.Fatalf("pcapgo.NewNgReader: %v", err)
	}

	var out [][]byte
	for {
		data, _, err := r.ReadPacketData()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("export read: %v", err)
		}
		cp := make([]byte, len(data))
		copy(cp, data)
		out = append(out, cp)
	}
	return out
}

// --- positive ---

func TestWritePcapNG_RoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "out.pcapng")
	base := time.Now()
	pkts := []store.Packet{
		exportPacket(base, "frame-one"),
		exportPacket(base.Add(time.Second), "frame-two"),
		exportPacket(base.Add(2*time.Second), "frame-three"),
	}

	res, err := WritePcapNG(path, pkts)
	if err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	if n := res.Packets; n != len(pkts) {
		t.Fatalf("WritePcapNG wrote %d packets, want %d", n, len(pkts))
	}

	got := readBackPcapNG(t, path)
	if len(got) != len(pkts) {
		t.Fatalf("read back %d packets, want %d", len(got), len(pkts))
	}
	for i, data := range got {
		if string(data) != string(pkts[i].Raw) {
			t.Fatalf("packet %d = %q, want %q", i, data, pkts[i].Raw)
		}
	}
}

func TestWritePcapNG_CreatesValidPcapFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "valid.pcapng")
	if _, err := WritePcapNG(path, []store.Packet{exportPacket(time.Now(), "x")}); err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer testsupport.Cleanup(t, f.Close)
	if _, err := pcapgo.NewNgReader(f, pcapgo.DefaultNgReaderOptions); err != nil {
		t.Fatalf("resulting file is not a valid pcapng file: %v", err)
	}
}

// --- negative ---

func TestWritePcapNG_SkipsPacketsWithoutRawBytes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "out.pcapng")
	base := time.Now()
	withRaw := exportPacket(base, "has-raw")
	noRaw := exportPacket(base.Add(time.Second), "")
	noRaw.Raw = nil

	res, err := WritePcapNG(path, []store.Packet{withRaw, noRaw, withRaw})
	if err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	if n := res.Packets; n != 2 {
		t.Fatalf("WritePcapNG wrote %d packets, want 2 (one skipped for missing Raw)", n)
	}
}

func TestWritePcapNG_EmptySliceWritesHeaderOnly(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "empty.pcapng")
	res, err := WritePcapNG(path, nil)
	if err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	if n := res.Packets; n != 0 {
		t.Fatalf("WritePcapNG wrote %d packets, want 0", n)
	}
	got := readBackPcapNG(t, path)
	if len(got) != 0 {
		t.Fatalf("read back %d packets from an empty export, want 0", len(got))
	}
}

func TestWritePcapNG_UncreatablePathErrors(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("running as root - permission denial doesn't apply")
	}
	path := filepath.Join(t.TempDir(), "does-not-exist", "out.pcapng")
	if _, err := WritePcapNG(path, nil); err == nil {
		t.Fatal("WritePcapNG into a nonexistent directory returned no error")
	}
}

func TestWritePcapNG_LengthFallsBackToRawLenWhenSmaller(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "lenfallback.pcapng")
	p := exportPacket(time.Now(), "longer-than-length-field-says")
	p.Length = 1 // deliberately smaller than len(p.Raw)

	if _, err := WritePcapNG(path, []store.Packet{p}); err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	got := readBackPcapNG(t, path)
	if len(got) != 1 || len(got[0]) != len(p.Raw) {
		t.Fatalf("read back %v, want one packet of length %d", got, len(p.Raw))
	}
}

// --- load ---

func TestWritePcapNG_Load_ManyPacketsFast(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "many.pcapng")
	const n = 20_000
	base := time.Now()
	pkts := make([]store.Packet, n)
	for i := range pkts {
		pkts[i] = exportPacket(base.Add(time.Duration(i)*time.Microsecond), "payload")
	}

	res, err := WritePcapNG(path, pkts)
	if err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	if written := res.Packets; written != n {
		t.Fatalf("wrote %d, want %d", written, n)
	}
}

// --- stress ---

func TestWritePcapNG_Stress_LargeRawPayload(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "large.pcapng")
	p := exportPacket(time.Now(), "")
	p.Raw = make([]byte, 65000)
	for i := range p.Raw {
		p.Raw[i] = byte(i)
	}
	p.Length = len(p.Raw)

	res, err := WritePcapNG(path, []store.Packet{p})
	if err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	if n := res.Packets; n != 1 {
		t.Fatalf("wrote %d packets, want 1", n)
	}
	got := readBackPcapNG(t, path)
	if len(got) != 1 || len(got[0]) != len(p.Raw) {
		t.Fatalf("read back len=%d packets, want 1 packet of length %d", len(got), len(p.Raw))
	}
}

// --- chaos ---

func TestWritePcapNG_Chaos_RandomPacketsRoundTripWithoutPanicking(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "chaos.pcapng")
	rng := testsupport.NewSamples(21)
	base := time.Now()

	pkts := make([]store.Packet, 200)
	var want [][]byte
	for i := range pkts {
		p := exportPacket(base.Add(time.Duration(i)*time.Millisecond), "")
		size := rng.Index(1500)
		p.Raw = make([]byte, size)
		rng.Fill(p.Raw)
		p.Length = size
		if rng.Index(4) == 0 {
			p.Raw = nil // mix in some unexportable packets
		}
		if len(p.Raw) != 0 {
			want = append(want, bytes.Clone(p.Raw))
		}
		pkts[i] = p
	}

	func() {
		defer func() {
			if rec := recover(); rec != nil {
				t.Fatalf("WritePcapNG panicked: %v", rec)
			}
		}()
		result, err := WritePcapNG(path, pkts)
		if err != nil {
			t.Fatalf("WritePcapNG error: %v", err)
		}
		got := readBackPcapNG(t, path)
		if result.Packets != len(want) || len(got) != len(want) {
			t.Fatalf("wrong generated export: reported %d, reopened %d, want %d", result.Packets, len(got), len(want))
		}
		for i := range want {
			if !bytes.Equal(got[i], want[i]) {
				t.Fatalf("wrong generated export at packet %d", i)
			}
		}
	}()
}

// --- link types ---

// readBackFrames returns every frame in the pcapng file at path along
// with the link type of the interface block it was written under.
type frame struct {
	data     []byte
	linkType layers.LinkType
	iface    string
}

func readBackFrames(t *testing.T, path string) []frame {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer testsupport.Cleanup(t, f.Close)
	// gopacket's reader (like libpcap) drops frames whose link type
	// differs from the first interface's unless told otherwise; Wireshark
	// reads mixed link types, which is what this option mirrors.
	r, err := pcapgo.NewNgReader(f, pcapgo.NgReaderOptions{WantMixedLinkType: true})
	if err != nil {
		t.Fatalf("NewNgReader: %v", err)
	}
	var out []frame
	for {
		data, ci, err := r.ReadPacketData()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("export read: %v", err)
		}
		intf, err := r.Interface(ci.InterfaceIndex)
		if err != nil {
			t.Fatalf("interface %d: %v", ci.InterfaceIndex, err)
		}
		out = append(out, frame{data: append([]byte(nil), data...), linkType: intf.LinkType, iface: intf.Name})
	}
	return out
}

func withLinkType(p store.Packet, iface string, lt layers.LinkType) store.Packet {
	p.Iface, p.LinkType, p.HasLinkType = iface, uint16(lt), true
	return p
}

func TestWritePcapNG_EachFrameKeepsItsOwnLinkType(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mixed.pcapng")
	base := time.Now()
	pkts := []store.Packet{
		withLinkType(exportPacket(base, "eth-frame"), "eth0", layers.LinkTypeEthernet),
		withLinkType(exportPacket(base.Add(time.Second), "sll-frame"), "any", layers.LinkTypeLinuxSLL),
		withLinkType(exportPacket(base.Add(2*time.Second), "null-frame"), "lo0", layers.LinkTypeNull),
		withLinkType(exportPacket(base.Add(3*time.Second), "eth-again"), "eth0", layers.LinkTypeEthernet),
	}
	res, err := WritePcapNG(path, pkts)
	if err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	if res.LinkTypes != 3 {
		t.Fatalf("Result.LinkTypes = %d, want 3", res.LinkTypes)
	}

	got := readBackFrames(t, path)
	want := []frame{
		{[]byte("eth-frame"), layers.LinkTypeEthernet, "eth0"},
		{[]byte("sll-frame"), layers.LinkTypeLinuxSLL, "any"},
		{[]byte("null-frame"), layers.LinkTypeNull, "lo0"},
		{[]byte("eth-again"), layers.LinkTypeEthernet, "eth0"},
	}
	if len(got) != len(want) {
		t.Fatalf("read back %d frames, want %d", len(got), len(want))
	}
	for i := range want {
		if string(got[i].data) != string(want[i].data) || got[i].linkType != want[i].linkType || got[i].iface != want[i].iface {
			t.Errorf("frame %d = %q/%v/%s, want %q/%v/%s", i, got[i].data, got[i].linkType, got[i].iface, want[i].data, want[i].linkType, want[i].iface)
		}
	}
}

func TestWritePcapNG_AnyDeviceFrameDecodesAsLinuxSLL(t *testing.T) {
	t.Parallel()
	// A real Linux cooked-capture frame, as the "any" device produces:
	// SLL header, then IPv4/UDP to 127.0.0.1:5353.
	ip := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: []byte{127, 0, 0, 1}, DstIP: []byte{127, 0, 0, 1}}
	udp := &layers.UDP{SrcPort: 40000, DstPort: 5353}
	_ = udp.SetNetworkLayerForChecksum(ip)
	buf := gopacket.NewSerializeBuffer()
	if err := gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ip, udp, gopacket.Payload("hi")); err != nil {
		t.Fatalf("serialize: %v", err)
	}
	// gopacket can't serialize SLL, so build its 16-byte header by hand:
	// packet type (host), ARPHRD_LOOPBACK, address length, 8 address
	// bytes, then the EtherType of what follows (IPv4).
	sll := []byte{0, 0, 0x03, 0x04, 0, 6, 0, 0, 0, 0, 0, 0, 0, 0, 0x08, 0x00}
	p := withLinkType(exportPacket(time.Now(), ""), "any", layers.LinkTypeLinuxSLL)
	p.Raw = append(sll, buf.Bytes()...)
	p.Length = len(p.Raw)

	path := filepath.Join(t.TempDir(), "any.pcapng")
	if _, err := WritePcapNG(path, []store.Packet{p}); err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	got := readBackFrames(t, path)
	if len(got) != 1 {
		t.Fatalf("read back %d frames, want 1", len(got))
	}
	decoded := gopacket.NewPacket(got[0].data, got[0].linkType, gopacket.Default)
	u, _ := decoded.Layer(layers.LayerTypeUDP).(*layers.UDP)
	if u == nil || u.DstPort != 5353 {
		t.Fatalf("re-decoding the export with its recorded link type gave %v, want the UDP/5353 datagram", decoded)
	}
}

func TestWritePcapNG_PacketsWithoutLinkTypeFallBackToEthernet(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "legacy.pcapng")
	if _, err := WritePcapNG(path, []store.Packet{exportPacket(time.Now(), "old-archive")}); err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	if got := readBackFrames(t, path); len(got) != 1 || got[0].linkType != layers.LinkTypeEthernet {
		t.Fatalf("frames = %+v, want one Ethernet frame", got)
	}
}

func TestWritePcapNG_Stress_ManyDistinctInterfaces(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "many-ifaces.pcapng")
	base := time.Now()
	var pkts []store.Packet
	for i := 0; i < 300; i++ {
		lt := layers.LinkTypeEthernet
		if i%2 == 1 {
			lt = layers.LinkTypeLinuxSLL
		}
		pkts = append(pkts, withLinkType(exportPacket(base.Add(time.Duration(i)*time.Millisecond), fmt.Sprintf("f%d", i)), fmt.Sprintf("veth%d", i%100), lt))
	}
	if _, err := WritePcapNG(path, pkts); err != nil {
		t.Fatalf("WritePcapNG error: %v", err)
	}
	got := readBackFrames(t, path)
	if len(got) != len(pkts) {
		t.Fatalf("read back %d frames, want %d", len(got), len(pkts))
	}
	for i, fr := range got {
		if fr.iface != pkts[i].Iface || uint16(fr.linkType) != pkts[i].LinkType {
			t.Fatalf("frame %d tagged %s/%v, want %s/%v", i, fr.iface, fr.linkType, pkts[i].Iface, layers.LinkType(pkts[i].LinkType))
		}
	}
}

// TestExportPrivateCreation checks both file permissions and preservation of an existing capture.
func TestExportPrivateCreation(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "capture.pcapng")
	if _, err := WritePcapNG(path, nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("permissions %o, want 0600", info.Mode().Perm())
	}
	if _, err := WritePcapNG(path, []store.Packet{exportPacket(time.Now(), "new")}); !errors.Is(err, os.ErrExist) {
		t.Errorf("collision error %v, want file exists", err)
	}
	after, err := os.Stat(path)
	if err != nil || after.Size() != info.Size() {
		t.Fatal("existing capture changed")
	}
}

// TestExportLoad checks throughput and packet counts across consecutive full live views.
func TestExportLoad(t *testing.T) {
	t.Parallel()
	const (
		views  = 100
		frames = 1000
		budget = 10 * time.Second
	)
	dir := t.TempDir()
	packets := make([]store.Packet, frames)
	base := time.Unix(1000, 0)
	for i := range packets {
		packets[i] = exportPacket(base.Add(time.Duration(i)*time.Millisecond), "synthetic frame")
	}
	start := time.Now()
	for i := range views {
		path := filepath.Join(dir, fmt.Sprintf("%d.pcapng", i))
		result, err := WritePcapNG(path, packets)
		if err != nil || result.Packets != frames {
			t.Fatalf("view %d exported %d packets: %v", i, result.Packets, err)
		}
	}
	if elapsed := time.Since(start); elapsed > budget {
		t.Fatalf("%d frames took %v, budget %v", views*frames, elapsed, budget)
	}
}

// selectionFixture models a read error occurring after the first exported frame.
type selectionFixture struct {
	packets []store.Packet
	failure error
}

// Metadata provides interface information independently of frame reads.
func (f selectionFixture) Metadata(i int) store.Packet { return f.packets[i] }

// Packet injects an interruption on the second source frame.
func (f selectionFixture) Packet(i int) (store.Packet, error) {
	if i == 1 && f.failure != nil {
		return store.Packet{}, f.failure
	}
	return f.packets[i], nil
}

// TestWriteSelection checks selected order, interface fidelity and cleanup on interruption.
func TestWriteSelection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "selection")
	at := time.Unix(1, 0)
	source := selectionFixture{packets: []store.Packet{
		withLinkType(exportPacket(at, "a"), "a", layers.LinkTypeEthernet),
		withLinkType(exportPacket(at, "b"), "b", layers.LinkTypeLinuxSLL),
		exportPacket(at, "c"),
	}}
	interrupted := selectionFixture{packets: source.packets, failure: os.ErrClosed}
	result, err := WriteSelection(path, interrupted, []int{2, 1})
	if !errors.Is(err, os.ErrClosed) || result.Packets != 1 {
		t.Fatalf("partial %v %v", result, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial destination: %v", err)
	}
	result, err = WriteSelection(path, source, []int{1, 0})
	if err != nil || result.Packets != 2 || result.LinkTypes != 2 {
		t.Fatalf("selection %v %v", result, err)
	}
	frames := readBackFrames(t, path)
	if len(frames) != 2 || string(frames[0].data) != "b" || string(frames[1].data) != "a" {
		t.Fatal(frames)
	}
}

// TestExportInterfaceIdentity distinguishes IDBs with identical names and link types.
func TestExportInterfaceIdentity(t *testing.T) {
	t.Parallel()
	first := store.Packet{Iface: "eth0", InterfaceOffset: 28}
	second := first
	second.InterfaceOffset = 48
	if keyOf(first) == keyOf(second) {
		t.Fatal("merged distinct interface descriptions")
	}
}

// TestExportEmptySelectionData checks that an empty lazy record still leaves a readable header.
func TestExportEmptySelectionData(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "empty")
	result, err := WriteSelection(path, selectionFixture{packets: []store.Packet{{}}}, []int{0})
	if err != nil || result.Packets != 0 || len(readBackPcapNG(t, path)) != 0 {
		t.Fatalf("empty selection %v: %v", result, err)
	}
}

// TestExportBlockLength covers the complete unsigned PCAPNG length range.
func TestExportBlockLength(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		n     int64
		valid bool
	}{
		{"negative", -1, false}, {"zero", 0, true}, {"largest", math.MaxUint32, true}, {"overflow", math.MaxUint32 + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := blockLength(tc.n)
			if (err == nil) != tc.valid || tc.valid && int64(got) != tc.n {
				t.Fatal(got, err)
			}
		})
	}
}

// TestExportDirectoryPath rejects a missing file name before staging an export.
func TestExportDirectoryPath(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{"/", "//"} {
		t.Run(fmt.Sprintf("%d separators", len(suffix)), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := dir + filepath.FromSlash(suffix)
			if _, err := WritePcapNG(path, nil); !errors.Is(err, os.ErrInvalid) {
				t.Errorf("directory accepted as output: %v", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatalf("unexpected child or leaked stage: %v, %v", files, err)
			}
		})
	}
}

// TestWriteSimple checks byte order, padding and both block lengths against a known encoding.
func TestWriteSimple(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := writeSimple(&out, 128, 3, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), []byte{3, 0, 0, 0, 20, 0, 0, 0, 128, 0, 0, 0, 1, 2, 3, 0, 20, 0, 0, 0}) {
		t.Fatal(out.Bytes())
	}
	if err := writeSimple(io.Discard, -1, 0, nil); err == nil {
		t.Fatal("negative length accepted")
	}
}

// TestExportUntimedSections verifies selection order, interface scope and timestamp presence.
func TestExportUntimedSections(t *testing.T) {
	t.Parallel()
	first := exportPacket(time.Unix(1, 0), "first")
	first.Iface = "timed"
	second := exportPacket(time.Time{}, "second")
	third := exportPacket(time.Time{}, "third")
	third.Iface = "another"
	third.SectionOffset = 128
	path := filepath.Join(t.TempDir(), "simple")
	packets := []store.Packet{first, second, first, third}
	if _, err := WritePcapNG(path, packets); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, f.Close)
	transitions := 0
	opts := pcapgo.DefaultNgReaderOptions
	opts.SectionEndCallback = func([]pcapgo.NgInterface, pcapgo.NgSectionInfo) { transitions++ }
	reader, err := pcapgo.NewNgReader(f, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range packets {
		data, ci, err := reader.ReadPacketData()
		if err != nil || !ci.Timestamp.Equal(p.Time) || !bytes.Equal(data, p.Raw) {
			t.Fatalf("packet %d: %v %v", i, ci, err)
		}
		iface, err := reader.Interface(ci.InterfaceIndex)
		if err != nil || iface.Name != p.Iface {
			t.Fatal(iface, err)
		}
	}
	if transitions != 1 {
		t.Fatalf("section transitions %d want one", transitions)
	}
	third.SectionOffset = 0
	invalid := filepath.Join(t.TempDir(), "invalid")
	if _, err := WritePcapNG(invalid, []store.Packet{second, third}); err == nil {
		t.Fatal("two untimed interfaces in one section")
	}
	if _, err := os.Stat(invalid); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial capture retained")
	}
}

// TestExportUntimedOutage injects a failed destination and verifies a fresh export can drain.
func TestExportUntimedOutage(t *testing.T) {
	t.Parallel()
	const count = 20000
	const deadline = 10 * time.Second
	packet := exportPacket(time.Time{}, "payload")
	packet.Length = 1500
	packet.SnapLength = uint32(len("payload"))
	sink := io.Discard
	run := chaos.Builder{Name: "closed untimed output", Faults: []chaos.Fault{{
		Inject: func() {
			r, w := io.Pipe()
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}
			sink = w
			t.Cleanup(func() { testsupport.Cleanup(t, w.Close) })
		},
		Remediate: func() { sink = io.Discard },
	}}, During: []func(*testing.T){func(t *testing.T) {
		stream := sectionWriter{output: sink}
		if err := stream.write(packet, sectionPlan{reserve: true, untimed: keyOf(packet)}); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("expected closed pipe, got %v", err)
		}
	}}, After: []func(*testing.T){func(t *testing.T) {
		stream := sectionWriter{output: sink}
		start := time.Now()
		for range count {
			if err := stream.write(packet, sectionPlan{reserve: true, untimed: keyOf(packet)}); err != nil {
				t.Fatal(err)
			}
		}
		if time.Since(start) > deadline {
			t.Fatal("untimed export exceeded load budget")
		}
	}}}.Build()
	run(t)
}

// TestExportEnhancedBounds checks alignment and field representability without allocating multi-gigabyte slices.
func TestExportEnhancedBounds(t *testing.T) {
	t.Parallel()
	const maxWire = int64(math.MaxUint32)
	const maxPayload = 4_294_967_260 // Last whole word with room for the 32-byte envelope.
	for _, tc := range []struct {
		name           string
		wire, captured int64
		snap           uint32
		valid          bool
	}{
		{"first payload byte", 1, 1, 0, true},
		{"declared limit", maxWire, 7, 7, true},
		{"over declared limit", maxWire, 8, 7, false},
		{"largest original", maxWire, 1, 0, true},
		{"first unrepresentable original", maxWire + 1, 1, 1, false},
		{"largest aligned packet", maxWire, maxPayload, 0, true},
		{"three padding bytes", maxWire, maxPayload - 3, 0, true},
		{"padding crosses block limit", maxWire, maxPayload + 1, 0, false},
		{"body alone fits", maxWire, maxWire, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := validateEnhancedLengths(tc.wire, tc.captured, tc.snap); (err == nil) != tc.valid {
				t.Fatalf("wire %d captured %d limit %d validity %t: %v", tc.wire, tc.captured, tc.snap, tc.valid, err)
			}
		})
	}
}

// TestExportEnhancedRecovery rejects lengths that would wrap or violate the selected interface.
func TestExportEnhancedRecovery(t *testing.T) {
	t.Parallel()
	const data = "word"
	const snap = uint32(len(data))
	const largest = int64(math.MaxUint32)
	for _, tc := range []struct {
		name        string
		invalidWire int64
		invalidSnap uint32
		want        string
	}{
		{"original length one over", largest + 1, snap, "length outside PCAPNG range"},
		{"wrapped length would look valid", largest + 1 + int64(snap), 0, "length outside PCAPNG range"},
		{"capture exceeds snapshot", largest, snap - 1, "captured frame exceeds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frame := exportPacket(time.Unix(1, 0), data)
			frame.Length = int(largest)
			frame.SnapLength = snap
			frames := []store.Packet{exportPacket(time.Unix(0, 0), "first"), frame}
			dir := t.TempDir()
			path := filepath.Join(dir, "frames.pcapng")
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{Inject: func() {
					frames[1].Length = int(tc.invalidWire)
					frames[1].SnapLength = tc.invalidSnap
				}, Remediate: func() { frames[1] = frame }}},
				During: []func(*testing.T){func(t *testing.T) {
					if _, err := WritePcapNG(path, frames); err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Errorf("invalid enhanced length returned %v", err)
					}
					if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
						t.Fatalf("invalid export left files %v: %v", files, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if _, err := WritePcapNG(path, frames); err != nil {
						t.Fatal(err)
					}
					file, err := os.Open(path)
					if err != nil {
						t.Fatal(err)
					}
					defer testsupport.Cleanup(t, file.Close)
					reader, err := pcapgo.NewNgReader(file, pcapgo.DefaultNgReaderOptions)
					if err != nil {
						t.Fatal(err)
					}
					for _, want := range frames {
						raw, ci, err := reader.ReadPacketData()
						if err != nil || !bytes.Equal(raw, want.Raw) || ci.Length != want.Length || ci.CaptureLength != len(want.Raw) {
							t.Fatalf("wrong recovered lengths %d/%d: %v", ci.Length, ci.CaptureLength, err)
						}
					}
				}},
			}
			run.Build()(t)
		})
	}
}

// TestExportUntimedMismatch rejects lengths that would make readers consume padding as data.
func TestExportUntimedMismatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		snap uint32
	}{{"unlimited", 0}, {"too short", 2}, {"too long", 4}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := exportPacket(time.Time{}, "abc")
			p.Length = 64
			p.SnapLength = tc.snap
			if _, err := WritePcapNG(filepath.Join(t.TempDir(), "invalid"), []store.Packet{p}); err == nil {
				t.Fatal("inconsistent simple packet accepted")
			}
		})
	}
}

// TestExportSync fails the data barrier after the complete stream reaches the private staging file.
func TestExportSync(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		timestamp time.Time
		count     int
	}{
		{"timed", time.Unix(1, 0), 1},
		{"untimed", time.Time{}, 1},
		{"batched timed", time.Unix(1, 0), 1000},
		{"batched untimed", time.Time{}, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "capture.pcapng")
			packet := exportPacket(tc.timestamp, "staged frame")
			fault := errors.New("late write failure")
			var injected error
			attempt := func(t *testing.T) error {
				t.Helper()
				calls := 0
				barrier := func(stage *os.File) error {
					calls++
					if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("published before data sync: %v", err)
					}
					entries, err := os.ReadDir(dir)
					if err != nil || len(entries) != 1 {
						t.Fatalf("missing private stage: %v %v", entries, err)
					}
					data, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
					if err != nil || bytes.Count(data, packet.Raw) != tc.count {
						t.Fatalf("data sync before final flush: found %d payloads, want %d: %v", bytes.Count(data, packet.Raw), tc.count, err)
					}
					if injected != nil {
						return injected
					}
					return stage.Sync()
				}
				_, err := writeFrames(path, barrier, tc.count, func(int) (store.Packet, bool) { return packet, true }, func(int) (store.Packet, error) { return packet, nil })
				if calls != 1 {
					t.Fatalf("expected one data sync, got %d", calls)
				}
				return err
			}
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { injected = fault },
					Remediate: func() { injected = nil },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					if err := attempt(t); !errors.Is(err, fault) {
						t.Fatalf("lost data sync failure: %v", err)
					}
					if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
						t.Fatalf("files after failed data sync: %v %v", files, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if err := attempt(t); err != nil {
						t.Fatal(err)
					}
					data, err := os.ReadFile(path)
					if err != nil || bytes.Count(data, packet.Raw) != tc.count {
						t.Fatalf("retry found %d payloads, want %d: %v", bytes.Count(data, packet.Raw), tc.count, err)
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// TestExportPublication installs a competing destination during the last frame read.
func TestExportPublication(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		failure error
		syncErr error
		want    error
	}{
		{"complete", nil, nil, os.ErrExist},
		{"interrupted", os.ErrClosed, nil, os.ErrClosed},
		{"sync failed", nil, os.ErrPermission, os.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "capture")
			p := exportPacket(time.Unix(1, 0), "frame")
			const other = "competing capture"
			barrier := func(f *os.File) error {
				if tc.failure != nil {
					t.Fatal("sync after a failed read")
				}
				if tc.syncErr != nil {
					return tc.syncErr
				}
				return f.Sync()
			}
			_, err := writeFrames(path, barrier, 1, func(int) (store.Packet, bool) { return p, true }, func(int) (store.Packet, error) {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("partial export visible: %v", err)
				}
				if err := os.WriteFile(path, []byte(other), 0600); err != nil {
					t.Fatal(err)
				}
				return p, tc.failure
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("publication error %v, want %v", err, tc.want)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != other {
				t.Fatalf("competing capture changed: %q %v", got, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Fatalf("staging leak: %v %v", entries, err)
			}
		})
	}
}

// TestExportFallback checks that only unsupported operations trigger linking.
func TestExportFallback(t *testing.T) {
	t.Parallel()
	const stage, target = "stage", "target"
	for _, tc := range []struct {
		name      string
		renameErr error
		collision bool
		want      error
	}{
		{"unsupported", errors.ErrUnsupported, false, nil},
		{"unsupported plus failed file close", errors.Join(errors.ErrUnsupported, io.ErrClosedPipe), false, io.ErrClosedPipe},
		{"failed close plus collision", errors.Join(errors.ErrUnsupported, io.ErrClosedPipe), true, io.ErrClosedPipe},
		{"joined close failure first", errors.Join(os.ErrClosed, errors.ErrUnsupported), false, os.ErrClosed},
		{"link collision", errors.ErrUnsupported, true, os.ErrExist},
		{"permission denied", os.ErrPermission, false, os.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, root.Close)
			if err := root.WriteFile(stage, []byte(stage), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.collision {
				if err := root.WriteFile(target, []byte(target), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err = publishCapture(root, stage, target, func(*os.Root, string, string) error { return tc.renameErr })
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if _, err := root.Stat(stage); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("staging file remains: %v", err)
			}
			data, err := root.ReadFile(target)
			switch {
			case tc.collision:
				if err != nil || string(data) != target {
					t.Fatalf("overwrote destination: %q %v", data, err)
				}
			case tc.want != nil:
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected publication: %v", err)
				}
			default:
				if err != nil || string(data) != stage {
					t.Fatalf("missing link: %q %v", data, err)
				}
			}
		})
	}
}

// TestExportContention requires a single complete capture from simultaneous publishers.
func TestExportContention(t *testing.T) {
	t.Parallel()
	const writers = 32
	dir := t.TempDir()
	path := filepath.Join(dir, "capture")
	ready := make(chan struct{}, writers)
	start := make(chan struct{})
	results := make(chan error, writers)
	for range writers {
		go func() {
			ready <- struct{}{}
			<-start
			_, err := WritePcapNG(path, []store.Packet{exportPacket(time.Unix(1, 0), "winner")})
			results <- err
		}()
	}
	for range writers {
		<-ready
	}
	close(start)
	wins := 0
	for range writers {
		if err := <-results; err == nil {
			wins++
		} else if !errors.Is(err, os.ErrExist) {
			t.Error(err)
		}
	}
	if wins != 1 {
		t.Fatalf("got %d successful publishers", wins)
	}
	if frames := readBackFrames(t, path); len(frames) != 1 || string(frames[0].data) != "winner" {
		t.Fatal(frames)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("staging leak: %v %v", entries, err)
	}
}

// TestExportPanic requires cleanup without publication when a frame provider panics.
func TestExportPanic(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := exportPacket(time.Unix(1, 0), "frame")
	defer func() {
		if got := recover(); got != os.ErrClosed {
			t.Fatalf("unexpected panic: %v", got)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("panic left output: %v %v", entries, err)
		}
	}()
	_, err := writeFrames(filepath.Join(dir, "capture"), (*os.File).Sync, 1, func(int) (store.Packet, bool) { return p, true }, func(int) (store.Packet, error) { panic(os.ErrClosed) })
	t.Fatalf("missing panic: %v", err)
}

// TestExportUnavailablePublication rejects unsupported media and verifies recovery without stale files.
func TestExportUnavailablePublication(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	const stage, target = "staged", "capture"
	link := root.Link
	publish := func(t *testing.T) error {
		t.Helper()
		if err := root.WriteFile(stage, []byte(stage), 0600); err != nil {
			t.Fatal(err)
		}
		return finishPublication(root, stage, target, errors.ErrUnsupported, link)
	}
	scenario := chaos.Builder{
		Name: "exclusive rename and hard links unavailable",
		Faults: []chaos.Fault{{
			Inject:    func() { link = func(string, string) error { return errors.ErrUnsupported } },
			Remediate: func() { link = root.Link },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			if err := publish(t); !errors.Is(err, errors.ErrUnsupported) {
				t.Fatalf("unsupported publication: %v", err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("output left behind: %v %v", entries, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if err := publish(t); err != nil {
				t.Fatal(err)
			}
			if got, err := root.ReadFile(target); err != nil || string(got) != stage {
				t.Fatalf("recovered capture: %q %v", got, err)
			}
			if _, err := root.Stat(stage); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("staging file remains: %v", err)
			}
		}},
	}.Build()
	scenario(t)
}

// TestExportClockRange checks neighboring times share an interface and large jumps preserve every tick.
func TestExportClockRange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		stamps     []time.Time
		interfaces int
	}{
		{"adjacent window ticks", []time.Time{time.Unix(1<<33-1, 999999999), time.Unix(1<<33, 0)}, 1},
		{"backward window ticks", []time.Time{time.Unix(1<<33, 0), time.Unix(1<<33-1, 999999999)}, 1},
		{"epoch crossing", []time.Time{time.Unix(0, 1), time.Unix(-1, 999999999), time.Time{}}, 1},
		{"future then untimed", []time.Time{time.Unix(20000000000, 42), time.Time{}}, 1},
		{"far future", []time.Time{time.Unix(20000000000, 42), time.Unix(20000000001, 43)}, 1},
		{"wide span", []time.Time{time.Unix(-1, 42), time.Unix(20000000000, 43), time.Unix(-1, 44)}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			packets := make([]store.Packet, len(tc.stamps))
			for i, stamp := range tc.stamps {
				packets[i] = exportPacket(stamp, "payload")
			}
			path := filepath.Join(t.TempDir(), "clocks.pcapng")
			if _, err := WritePcapNG(path, packets); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			reader, err := pcapgo.NewNgReader(file, pcapgo.DefaultNgReaderOptions)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range tc.stamps {
				data, ci, err := reader.ReadPacketData()
				if err != nil || !ci.Timestamp.Equal(want) || !bytes.Equal(data, packets[i].Raw) {
					t.Fatalf("packet %d got %v want %v: %v", i, ci.Timestamp, want, err)
				}
			}
			if reader.NInterfaces() != tc.interfaces {
				t.Fatalf("interfaces %d want %d", reader.NInterfaces(), tc.interfaces)
			}
		})
	}
}

// TestExportClockWindow checks the relative timestamp and the signed bits exposed by pcapgo.
func TestExportClockWindow(t *testing.T) {
	t.Parallel()
	const window = 1 << 33
	for _, tc := range []struct {
		name            string
		earliest, stamp time.Time
		offset          uint64
		relative        time.Time
	}{
		{"untimed section", time.Time{}, time.Time{}, 0, time.Time{}},
		{"epoch", time.Unix(0, 0), time.Unix(0, 7), 0, time.Unix(0, 7)},
		{"ordinary", time.Unix(1, 0), time.Unix(2, 3), 0, time.Unix(2, 3)},
		{"last tick", time.Unix(window-1, 0), time.Unix(window-1, 999999999), 0, time.Unix(window-1, 999999999)},
		{"next window", time.Unix(window, 0), time.Unix(window+1, 42), window, time.Unix(1, 42)},
		{"future origin", time.Unix(window+3, 0), time.Unix(window+4, 5), window + 3, time.Unix(1, 5)},
		{"negative origin", time.Unix(-2, 0), time.Unix(-1, 1), math.MaxUint64 - 1, time.Unix(1, 1)},
		{"negative rollover", time.Unix(-1, 0), time.Unix(window+3, 5), window - 1, time.Unix(4, 5)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var plan clockRange
			if !tc.earliest.IsZero() {
				plan = clockRange{earliest: tc.earliest.Unix(), latest: tc.stamp.Unix()}
			}
			epoch, relative := plan.clock(tc.stamp, !tc.stamp.IsZero())
			intf, err := ngInterface(ifaceKey{epoch: epoch})
			if err != nil {
				t.Fatal(err)
			}
			offset := intf.TimestampOffset
			if offset != tc.offset || !relative.Equal(tc.relative) {
				t.Fatalf("offset %d relative %v want %d %v", offset, relative, tc.offset, tc.relative)
			}
		})
	}
}

// TestExportIndependentClocks checks a separate interface's earlier clock cannot split an adjacent pair.
func TestExportIndependentClocks(t *testing.T) {
	t.Parallel()
	const window = 1 << 33
	for _, tc := range []struct {
		name   string
		origin int64
	}{
		{"unix origin", 0}, {"negative origin", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			boundary := tc.origin + window
			packets := []store.Packet{
				exportPacket(time.Unix(tc.origin, 0), "other"),
				exportPacket(time.Unix(boundary-1, 999999999), "first"),
				exportPacket(time.Unix(boundary, 0), "second"),
				exportPacket(time.Time{}, "untimed"),
			}
			packets[0].InterfaceOffset = 1
			path := filepath.Join(t.TempDir(), "independent.pcapng")
			if _, err := WritePcapNG(path, packets); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			reader, err := pcapgo.NewNgReader(file, pcapgo.DefaultNgReaderOptions)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []int{1, 0, 0, 0} {
				data, ci, err := reader.ReadPacketData()
				if err != nil || ci.InterfaceIndex != want || !ci.Timestamp.Equal(packets[i].Time) || !bytes.Equal(data, packets[i].Raw) {
					t.Fatalf("packet %d got interface %d time %v want interface %d time %v: %v", i, ci.InterfaceIndex, ci.Timestamp, want, packets[i].Time, err)
				}
			}
		})
	}
}

// TestExportInterfaceNameLimit checks name validation and recovery on each interface creation path.
func TestExportInterfaceNameLimit(t *testing.T) {
	t.Parallel()
	const (
		terminated = "uplink\x00hidden"
		malformed  = "uplink\xffhidden"
		nulError   = "interface name contains a NUL byte"
		utf8Error  = "interface name is not valid UTF-8"
	)
	for _, tc := range []struct {
		name             string
		prepend, untimed bool
		invalid, want    string
	}{
		{"first", false, false, "", ""},
		{"additional", true, false, "", ""},
		{"reserved", true, true, "", ""},
		{"first with NUL", false, false, terminated, nulError},
		{"additional with NUL", true, false, terminated, nulError},
		{"reserved with NUL", true, true, terminated, nulError},
		{"first with invalid UTF-8", false, false, malformed, utf8Error},
		{"additional with invalid UTF-8", true, false, malformed, utf8Error},
		{"reserved with invalid UTF-8", true, true, malformed, utf8Error},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "result.pcapng")
			frame := exportPacket(time.Unix(1, 0), "packet")
			if tc.untimed {
				frame.Time = time.Time{}
			}
			const glyph = "界"
			frame.Iface = strings.Repeat(glyph, math.MaxUint16/len(glyph))
			packets := []store.Packet{frame}
			if tc.prepend {
				packets = append([]store.Packet{exportPacket(time.Unix(2, 0), "prefix")}, frame)
			}
			last := &packets[len(packets)-1]
			export := func() (Result, error) {
				if tc.prepend {
					return WriteSelection(path, selectionFixture{packets: packets}, []int{0, 1})
				}
				return WritePcapNG(path, packets)
			}
			invalid, want := tc.invalid, tc.want
			if invalid == "" {
				invalid = frame.Iface + "x"
				want = "interface name exceeds"
			}
			scenario := chaos.Builder{
				Name:   tc.name,
				Faults: []chaos.Fault{{Inject: func() { last.Iface = invalid }, Remediate: func() { last.Iface = frame.Iface }}},
				During: []func(*testing.T){func(t *testing.T) {
					_, err := export()
					if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hidden") {
						t.Fatalf("invalid interface name returned %v", err)
					}
					if tc.invalid != "" && !errors.Is(err, os.ErrInvalid) {
						t.Fatalf("missing invalid value error: %v", err)
					}
					if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
						t.Fatalf("export leaked files %v: %v", files, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if _, err := export(); err != nil {
						t.Fatal(err)
					}
					file, err := os.Open(path)
					if err != nil {
						t.Fatal(err)
					}
					defer testsupport.Cleanup(t, file.Close)
					reader, err := pcapgo.NewNgReader(file, pcapgo.DefaultNgReaderOptions)
					if err != nil {
						t.Fatal(err)
					}
					for _, p := range packets {
						data, ci, err := reader.ReadPacketData()
						if err != nil || !bytes.Equal(data, p.Raw) {
							t.Fatalf("packet readback: %v", err)
						}
						iface, err := reader.Interface(ci.InterfaceIndex)
						if err != nil || iface.Name != p.Iface {
							t.Fatalf("interface length %d, want %d: %v", len(iface.Name), len(p.Iface), err)
						}
						if iface.OS != "" || reader.SectionInfo().OS != runtime.GOOS {
							t.Fatalf("wrong interface or section OS %q/%q", iface.OS, reader.SectionInfo().OS)
						}
					}
				}},
			}
			scenario.Build()(t)
		})
	}
}

// TestExportInterfaceBudget exercises the pinned reader's per-section limit and recovery after an overflow.
func TestExportInterfaceBudget(t *testing.T) {
	t.Parallel()
	const budget, entries, cost = 16 << 20, 256, 256
	name := strings.Repeat("x", budget/entries-cost)
	frames := make([]store.Packet, entries+2)
	for i := range entries {
		p := exportPacket(time.Unix(1, int64(i)), "frame")
		p.Iface = name
		p.InterfaceOffset = int64(i)
		frames[i] = p
	}
	// An identical interface costs nothing and a new section has a fresh budget.
	frames[entries] = frames[entries-1]
	frames[entries+1] = frames[0]
	frames[entries+1].SectionOffset = 1
	dir := t.TempDir()
	path := filepath.Join(dir, "many.pcapng")
	run := chaos.Builder{
		Name:   "last interface one byte above the table limit",
		Faults: []chaos.Fault{{Inject: func() { frames[entries-1].Iface = name + "y" }, Remediate: func() { frames[entries-1].Iface = name }}},
		During: []func(*testing.T){func(t *testing.T) {
			if _, err := WritePcapNG(path, frames); !errors.Is(err, os.ErrInvalid) || !strings.Contains(err.Error(), "interface table") {
				t.Errorf("interface overflow returned %v", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatalf("rejected export left files: %v %v", files, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if result, err := WritePcapNG(path, frames); err != nil || result.Packets != len(frames) {
				t.Fatalf("valid table rejected: %v %v", result, err)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			reader, err := pcapgo.NewNgReader(file, pcapgo.DefaultNgReaderOptions)
			if err != nil {
				t.Fatal(err)
			}
			for i, p := range frames {
				got, ci, err := reader.ReadPacketData()
				if err != nil || !bytes.Equal(got, p.Raw) || !ci.Timestamp.Equal(p.Time) || int64(ci.InterfaceIndex) != p.InterfaceOffset {
					t.Fatalf("reopening interface at %d: %v %v", i, ci, err)
				}
			}
			if _, _, err := reader.ReadPacketData(); err != io.EOF {
				t.Fatalf("unexpected end of table: %v", err)
			}
		}},
	}
	run.Build()(t)
}

// TestExportNameWidth checks the option byte limit and terminators before publication.
func TestExportNameWidth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, label string
		reject      bool
	}{
		{"empty", "", false},
		{"maximum", strings.Repeat("x", math.MaxUint16), false},
		{"overflow", strings.Repeat("x", math.MaxUint16+1), true},
		{"first byte zero", "\x00hidden", true},
		{"embedded zero", "eth0\x00hidden", true},
		{"trailing zero", "eth0\x00", true},
		{"malformed byte", "eth\xff", true},
		{"UTF-8 surrogate", "\xed\xa0\x80", true},
		{"truncated glyph", "\xe7\x95", true},
		{"literal replacement character", "\ufffd", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			key := ifaceKey{name: tc.label}
			got, err := ngInterface(key)
			if got.OS != "" {
				t.Fatalf("attributed capture to exporter OS %q", got.OS)
			}
			if (err != nil) != tc.reject || (err == nil && got.Name != key.name) {
				t.Fatalf("encoded %d bytes: %v", len(got.Name), err)
			}
		})
	}
}

// TestExportRenameClose keeps cleanup failures separate from the portable fallback signal.
func TestExportRenameClose(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                string
		closeFile, closeDir error
	}{
		{"file close", io.ErrClosedPipe, nil},
		{"directory close", nil, os.ErrClosed},
		{"both closes", io.ErrClosedPipe, os.ErrClosed},
		{"unsupported close alone", errors.ErrUnsupported, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, dir.Close)
			const stage, target = "temporary", "capture"
			var fileErr, dirErr error
			attempt := func(t *testing.T) error {
				t.Helper()
				if err := dir.WriteFile(stage, []byte(stage), 0600); err != nil {
					t.Fatal(err)
				}
				result := finishRename(finishRename(errors.ErrUnsupported, fileErr), dirErr)
				if (fileErr == nil && dirErr == nil) != (result == errors.ErrUnsupported) {
					t.Fatal("incorrect clean fallback signal")
				}
				err := finishPublication(dir, stage, target, result, dir.Link)
				if _, err := dir.Stat(stage); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("stage was not removed: %v", err)
				}
				return err
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject:    func() { fileErr, dirErr = tc.closeFile, tc.closeDir },
				Remediate: func() { fileErr, dirErr = nil, nil },
			}}, During: []func(*testing.T){func(t *testing.T) {
				err := attempt(t)
				for _, cause := range []error{errors.ErrUnsupported, fileErr, dirErr} {
					if cause != nil && !errors.Is(err, cause) {
						t.Errorf("lost rename or cleanup failure %v: %v", cause, err)
					}
				}
				if _, err := dir.Stat(target); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("published after failed close: %v", err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if err := attempt(t); err != nil {
					t.Fatal(err)
				}
				if data, err := dir.ReadFile(target); err != nil || string(data) != stage {
					t.Fatalf("clean fallback: %q, %v", data, err)
				}
			}}}.Build()
			run(t)
		})
	}
}

// TestExportMetadataPayload prevents inconsistent frame providers from publishing a partial capture.
func TestExportMetadataPayload(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		indexed bool
	}{{"snapshot", false}, {"indexed selection", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "out.pcapng")
			at := time.Unix(42, 0)
			frames := []store.Packet{exportPacket(at, "first"), exportPacket(at, "hidden")}
			write := func() (Result, error) {
				if tc.indexed {
					return WriteSelection(path, selectionFixture{packets: frames}, []int{0, 1})
				}
				return WritePcapNG(path, frames)
			}
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { frames[1].MetadataOnly = true },
					Remediate: func() { frames[1].MetadataOnly = false },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					if _, err := write(); !errors.Is(err, os.ErrInvalid) || strings.Contains(err.Error(), "hidden") {
						t.Fatalf("inconsistent export returned %v", err)
					}
					if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
						t.Fatalf("inconsistent export left files: %v %v", files, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if result, err := write(); err != nil || result.Packets != len(frames) {
						t.Fatalf("restored export returned %+v: %v", result, err)
					}
					got := readBackPcapNG(t, path)
					if len(got) != len(frames) || !bytes.Equal(got[0], frames[0].Raw) || !bytes.Equal(got[1], frames[1].Raw) {
						t.Fatal("restored export lost frame bytes")
					}
				}},
			}
			run.Build()(t)
		})
	}
}
