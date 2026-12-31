package capture

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestOfflineTimestamp isolates file order and missing times without opening a capture.
func TestOfflineTimestamp(t *testing.T) {
	t.Parallel()
	later := time.Unix(1700000000, 123)
	earlier := later.Add(-time.Nanosecond)
	file := Offline{records: []record{{packet: store.Packet{Time: later}}, {}, {packet: store.Packet{Time: earlier}}}}
	for _, tc := range []struct {
		name  string
		index int
		want  time.Time
	}{
		{"first timed", 0, later}, {"untimed", 1, time.Time{}}, {"out of order", 2, earlier},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got, timed := file.Timestamp(tc.index); !got.Equal(tc.want) || timed == tc.want.IsZero() {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

// TestOfflineClassic checks nanosecond timestamps, truncated wire lengths, and independent frame reads.
func TestOfflineClassic(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	writer := pcapgo.NewWriterNanos(&buf)
	if err := writer.WriteFileHeader(65535, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000000, 123)
	for _, size := range []int{1, 8193, 7} {
		if err := writer.WritePacket(gopacket.CaptureInfo{Timestamp: at, CaptureLength: size, Length: size + 10}, bytes.Repeat([]byte{42}, size)); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "test")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	if file.Len() != 3 {
		t.Fatal(file.Len())
	}
	for i, size := range []int{1, 8193, 7} {
		p, err := file.Packet(i)
		if err != nil || p.Length != size+10 || !p.Time.Equal(at) || p.Iface != "pcap" || !p.HasLinkType || p.LinkType != 1 || !bytes.Equal(p.Raw, bytes.Repeat([]byte{42}, size)) || file.Metadata(i).Raw != nil {
			t.Fatalf("packet %d: %v", i, err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Packet(0); !errors.Is(err, os.ErrClosed) {
		t.Fatal("read closed input")
	}
}

// TestOfflineInvalid rejects corrupt files before exposing any partial index.
func TestOfflineInvalid(t *testing.T) {
	t.Parallel()
	header := func(size uint32) []byte {
		b := make([]byte, 12)
		binary.LittleEndian.PutUint32(b, sectionType)
		binary.LittleEndian.PutUint32(b[4:], size)
		binary.LittleEndian.PutUint32(b[8:], byteOrderMagic)
		return b
	}
	for name, data := range map[string][]byte{"empty": {}, "gzip": {31, 139, 0, 0}, "gzip prefix": {31, 0, 0, 0}, "bad magic": make([]byte, 24), "unaligned": header(29), "short": header(8), "large": header(maxRecordSize + 4), "truncated": header(28), "trailer": append(header(28), make([]byte, 16)...)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "bad")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if f, err := OpenOffline(path); err == nil {
				testsupport.Cleanup(t, f.Close)
				t.Fatal("accepted invalid capture")
			} else if (name == "short" || name == "large" || name == "unaligned") && !strings.Contains(err.Error(), "invalid pcapng block size") {
				t.Fatalf("expected rejection before allocation: %v", err)
			} else if !strings.Contains(err.Error(), "index record 1:") || strings.Contains(err.Error(), "decompress") != (name == "gzip") {
				t.Fatal(err)
			}
		})
	}
}

// TestOfflineSections exercises mixed endianness, timestamp-less frames and interface resets.
func TestOfflineSections(t *testing.T) {
	t.Parallel()
	var data []byte
	var offsets []int64
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.BigEndian, binary.LittleEndian} {
		block := func(kind uint32, fields ...uint32) {
			size := testsupport.Uint32(len(fields)*4 + 12)
			data = order.AppendUint32(data, kind)
			data = order.AppendUint32(data, size)
			for _, field := range fields {
				data = order.AppendUint32(data, field)
			}
			data = order.AppendUint32(data, size)
		}
		block(sectionType, byteOrderMagic, 65536, 0xffffffff, 0xffffffff)
		if order == binary.LittleEndian {
			order.PutUint32(data[len(data)-16:], 1)
		}
		iface := uint32(1)
		if order == binary.BigEndian {
			iface = 65536
		}
		offsets = append(offsets, int64(len(data)))
		block(interfaceBlock, iface, 65535)
		offsets = append(offsets, int64(len(data)))
		block(interfaceBlock, iface*113, 65535)
		block(12345)
		block(simpleBlock, 4, 0xabababab)
		block(enhancedBlock, 1, 0, 1, 4, 4, 0xcdcdcdcd)
	}
	path := filepath.Join(t.TempDir(), "mixed")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	if file.Len() != 4 {
		t.Fatal(file.Len())
	}
	for i := range file.Len() {
		p, err := file.Packet(i)
		if p.InterfaceOffset != offsets[i] {
			t.Fatalf("interface offset %d want %d", p.InterfaceOffset, offsets[i])
		}
		if err != nil || p.Iface != []string{"interface-0", "interface-1"}[i%2] || p.LinkType != []uint16{1, 113}[i%2] || p.Time.IsZero() != (i%2 == 0) || !bytes.Equal(p.Raw, bytes.Repeat([]byte{[]byte{0xab, 0xcd}[i%2]}, 4)) {
			t.Fatalf("frame %d %+v %v", i, p, err)
		}
	}
	for _, tc := range []struct {
		name    string
		indices []int
	}{
		{"both sections", []int{0, 1, 2, 3}},
		{"timed first", []int{1, 0, 3, 2}},
		{"only untimed", []int{0, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			copyPath := filepath.Join(t.TempDir(), "input")
			if err := os.WriteFile(copyPath, data, 0400); err != nil {
				t.Fatal(err)
			}
			input, err := OpenOffline(copyPath)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, input.Close)
			checkOfflineExport(t, input, tc.indices)
		})
	}
	if err := os.Chtimes(path, time.Unix(100, 0), time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Packet(0); err == nil {
		t.Fatal("stale metadata")
	}
	if printable(27) != '?' || printable('a') != 'a' {
		t.Fatal("unsafe interface name")
	}
}

// TestOfflineRecordLimits distinguishes valid truncation from invalid frame sizes.
func TestOfflineRecordLimits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		size, wire int
		valid      bool
	}{{0, 1, false}, {2, 1, false}, {1, 1, true}, {maxRecordSize, maxRecordSize, true}, {maxRecordSize + 1, maxRecordSize + 1, false}} {
		var file Offline
		err := file.add(nil, make([]byte, tc.size), nil, gopacket.CaptureInfo{Length: tc.wire}, pcapgo.NgInterface{LinkType: layers.LinkTypeEthernet, Name: "test"}, 0, &captureHeader{})
		if (err == nil) != tc.valid {
			t.Errorf("size %d wire %d: %v", tc.size, tc.wire, err)
		}
	}
}

// TestOfflineImplicitLength distinguishes the Simple Packet Block from records with explicit sizes.
func TestOfflineImplicitLength(t *testing.T) {
	t.Parallel()
	const captured = 4
	for _, tc := range []struct {
		name         string
		prefix, wire int
		snap         uint32
		valid        bool
	}{
		{"simple full", blockHeader, captured, 0, true},
		{"simple at limit", blockHeader, 5, captured, true},
		{"simple short", blockHeader, 5, 6, false},
		{"classic short", classicRecordHeader, 5, 6, true},
		{"timestamped short", packetPrefix, 5, 6, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var file Offline
			iface := pcapgo.NgInterface{LinkType: layers.LinkTypeEthernet, SnapLength: tc.snap}
			info := gopacket.CaptureInfo{Length: tc.wire, CaptureLength: captured}
			err := file.add(make([]byte, tc.prefix), make([]byte, captured), nil, info, iface, 0, &captureHeader{})
			if (err == nil) != tc.valid || (file.Len() == 1) != tc.valid {
				t.Fatalf("indexed %d frames, error %v", file.Len(), err)
			}
		})
	}
}

// TestOfflineLoad checks sustained random reads without retaining earlier frames.
func TestOfflineLoad(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"pcap", "pcapng"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			const frames = 10000
			var buf bytes.Buffer
			classic := pcapgo.NewWriterNanos(&buf)
			write := classic.WritePacket
			flush := func() error { return nil }
			if format == "pcapng" {
				w, err := pcapgo.NewNgWriter(&buf, layers.LinkTypeEthernet)
				if err != nil {
					t.Fatal(err)
				}
				write, flush = w.WritePacket, w.Flush
			} else if err := classic.WriteFileHeader(65535, layers.LinkTypeEthernet); err != nil {
				t.Fatal(err)
			}
			stamp := func(i int) time.Time { return time.Unix(int64(i), int64(i)) }
			data := make([]byte, 1024)
			for i := range frames {
				binary.BigEndian.PutUint64(data, uint64(i))
				if err := write(gopacket.CaptureInfo{Timestamp: stamp(i), Length: 1024, CaptureLength: 1024}, data); err != nil {
					t.Fatal(err)
				}
			}
			if err := flush(); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "load")
			if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			file, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			for i := range frames {
				p, err := file.Packet(frames - i - 1)
				if err != nil || !p.Time.Equal(stamp(frames-i-1)) || binary.BigEndian.Uint64(p.Raw) != uint64(frames-i-1) {
					t.Fatalf("frame %d: %v", i, err)
				}
			}
			if elapsed := time.Since(start); elapsed > 10*time.Second {
				t.Fatal(elapsed)
			}
		})
	}
}

// TestLargePacketFraming distinguishes alignment padding from options before allocating the block.
func TestLargePacketFraming(t *testing.T) {
	t.Parallel()
	const maximum, prefix, overhead, capturedOffset = 16 << 20, 28, 32, 20
	const full = maximum + overhead
	for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		for _, tc := range []struct {
			name                 string
			kind, size, captured uint32
			available            int
			want                 bool
		}{
			{"first larger block", enhancedBlock, maximum + 4, maximum + 4 - overhead, prefix, true},
			{"maximum", enhancedBlock, full, maximum, prefix, true},
			{"one padding byte", enhancedBlock, full, maximum - 1, prefix, true},
			{"two padding bytes", enhancedBlock, full, maximum - 2, prefix, true},
			{"three padding bytes", enhancedBlock, full, maximum - 3, prefix, true},
			{"end option", enhancedBlock, full, maximum - 4, prefix, false},
			{"overrun", enhancedBlock, full, maximum + 1, prefix, false},
			{"maximum field", enhancedBlock, full, ^uint32(0), prefix, false},
			{"next word", enhancedBlock, full + 4, maximum + 4, prefix, false},
			{"maximum size", enhancedBlock, ^uint32(0), maximum, prefix, false},
			{"short prefix", enhancedBlock, full, maximum, prefix - 1, false},
			{"simple", simpleBlock, full, maximum, prefix, false},
			{"legacy", legacyBlock, full, maximum, prefix, false},
			{"metadata", interfaceBlock, full, maximum, prefix, false},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				data := make([]byte, prefix)
				order.PutUint32(data, tc.kind)
				order.PutUint32(data[4:], tc.size)
				order.PutUint32(data[capturedOffset:], tc.captured)
				b := ngBlocks{order: order, input: bufio.NewReader(bytes.NewReader(data[:tc.available]))}
				if got := b.plainPacket(tc.size); got != tc.want {
					t.Fatalf("packet framing = %v, want %v", got, tc.want)
				}
				if !tc.want {
					if _, err := b.Read(make([]byte, 1)); err == nil || !strings.Contains(err.Error(), "invalid pcapng block size") || cap(b.block) != 0 {
						t.Fatalf("invalid block reserved %d bytes: %v", cap(b.block), err)
					}
				}
			})
		}
	}
}

// TestOfflineBlockBounds checks exact block boundaries before handing bytes to the decoder.
func TestOfflineBlockBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                 string
		kind, size, captured uint32
		valid                bool
	}{
		{"short header", 0, 8, 0, false}, {"minimum header", 0, 12, 0, true}, {"maximum block", 0, maxRecordSize, 0, true},
		{"short section", sectionType, 24, 0, false}, {"section", sectionType, 28, 0, true},
		{"short interface", 1, 16, 0, false}, {"interface", 1, 20, 0, true},
		{"short statistics", 5, 20, 0, false}, {"minimum statistics", 5, 24, 0, true},
		{"short simple", simpleBlock, 12, 0, false}, {"simple", simpleBlock, 16, maxRecordSize, true}, {"oversize simple", simpleBlock, 16, maxRecordSize + 1, false},
		{"short enhanced", enhancedBlock, 28, 0, false}, {"empty enhanced", enhancedBlock, 32, 0, true}, {"past trailer", enhancedBlock, 36, 5, false}, {"exact legacy", legacyBlock, 36, 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := make([]byte, tc.size)
			order := binary.LittleEndian
			order.PutUint32(data, tc.kind)
			order.PutUint32(data[4:], tc.size)
			if tc.kind == simpleBlock {
				order.PutUint32(data[8:], tc.captured)
			}
			if tc.kind == enhancedBlock || tc.kind == legacyBlock {
				order.PutUint32(data[20:], tc.captured)
			}
			order.PutUint32(data[len(data)-4:], tc.size)
			blocks := ngBlocks{input: bufio.NewReader(bytes.NewReader(data)), order: order}
			_, err := blocks.Read(make([]byte, 1))
			if (err == nil) != tc.valid {
				t.Fatalf("valid %t: %v", tc.valid, err)
			}
		})
	}
}

// TestOfflineStaleIndex isolates changes in size from changes in timestamps.
func TestOfflineStaleIndex(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "input")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, f.Close)
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	file := Offline{file: f, initial: info}
	if _, err := f.WriteString("changed"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if file.verify() == nil {
		t.Fatal("size change missed")
	}
	blocks := ngBlocks{input: bufio.NewReader(strings.NewReader("partial"))}
	if _, err := blocks.Read(make([]byte, 1)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
}

// TestOfflineFrameOffset rejects decoder lengths that would put trailer bytes into a frame.
func TestOfflineFrameOffset(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind         uint32
		size, prefix int
	}{{simpleBlock, 20, 12}, {enhancedBlock, 36, 28}, {legacyBlock, 36, 28}} {
		b := ngBlocks{block: make([]byte, tc.size), offset: 100, order: binary.LittleEndian}
		b.order.PutUint32(b.block, tc.kind)
		if got, err := b.frameOffset(4); err != nil || got != int64(100+tc.prefix) {
			t.Fatalf("kind %d got %d: %v", tc.kind, got, err)
		}
		if _, err := b.frameOffset(5); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("kind %d overrun: %v", tc.kind, err)
		}
	}
}

// checkOfflineExport compares selection order, timing and original bytes after reopening the output.
func checkOfflineExport(t *testing.T, source *Offline, indices []int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export.pcapng")
	if _, err := export.WriteSelection(path, source, indices); err != nil {
		t.Fatal(err)
	}
	output, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, output.Close)
	if output.Len() != len(indices) {
		t.Fatal(output.Len())
	}
	positions := make([]int, len(indices))
	for i := range positions {
		positions[i] = i
	}
	before, after := source.Summary(indices), output.Summary(positions)
	if before.Missing != after.Missing || !before.First.Equal(after.First) || !before.Last.Equal(after.Last) || before.Total != after.Total {
		t.Fatalf("summary changed from %+v to %+v", before, after)
	}
	for i, index := range indices {
		want, err := source.Packet(index)
		if err != nil {
			t.Fatal(err)
		}
		got, err := output.Packet(i)
		if err != nil || !got.Time.Equal(want.Time) || got.Iface != want.Iface || got.Length != want.Length || got.LinkType != want.LinkType || got.SnapLength != want.SnapLength || !bytes.Equal(got.Raw, want.Raw) {
			t.Fatalf("frame %d got %+v want %+v: %v", i, got, want, err)
		}
	}
}

// TestExportUntimedTruncation checks that padding and omitted bytes never become captured data.
func TestExportUntimedTruncation(t *testing.T) {
	t.Parallel()
	var data bytes.Buffer
	iface := pcapgo.DefaultNgInterface
	iface.SnapLength = 3
	writer, err := pcapgo.NewNgWriterInterface(&data, iface, pcapgo.DefaultNgWriterOptions)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(); err != nil {
		t.Fatal(err)
	}
	for _, word := range []uint32{simpleBlock, 20, 128, 0x00030201, 20} {
		if err := binary.Write(&data, binary.LittleEndian, word); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "truncated")
	if err := os.WriteFile(path, data.Bytes(), 0400); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	checkOfflineExport(t, file, []int{0})
}

// TestOfflineClassicSnapLength keeps the original interface limit separate from the decoder budget.
func TestOfflineClassicSnapLength(t *testing.T) {
	t.Parallel()
	const captured = 64
	for _, tc := range []struct {
		name string
		snap uint32
	}{
		{"unspecified limit", 0},
		{"exact capture", captured},
		{"larger than packet", 65535},
		{"maximum declaration", ^uint32(0)},
		{"capture exceeds declaration", captured - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var data bytes.Buffer
			writer := pcapgo.NewWriter(&data)
			if err := writer.WriteFileHeader(tc.snap, layers.LinkTypeEthernet); err != nil {
				t.Fatal(err)
			}
			ci := gopacket.CaptureInfo{Timestamp: time.Unix(42, 0), CaptureLength: captured, Length: 1500}
			if err := writer.WritePacket(ci, make([]byte, captured)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "original.pcap")
			if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			source, err := OpenOffline(path)
			if tc.snap != 0 && tc.snap < captured {
				if err == nil {
					testsupport.Cleanup(t, source.Close)
					t.Fatal("accepted capture beyond snapshot length")
				}
				if !strings.Contains(err.Error(), "exceeds declared snapshot length") {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, source.Close)
			if got := source.Metadata(0).SnapLength; got != tc.snap {
				t.Fatalf("snapshot length %d want %d", got, tc.snap)
			}
			checkOfflineExport(t, source, []int{0})
		})
	}
}

// TestOfflineClassicRecovery checks that a changed source cannot leave a misleading partial export.
func TestOfflineClassicRecovery(t *testing.T) {
	t.Parallel()
	const frames, captured = 10000, 1024
	var data bytes.Buffer
	writer := pcapgo.NewWriter(&data)
	if err := writer.WriteFileHeader(captured, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, captured)
	for i := range frames {
		binary.BigEndian.PutUint64(payload, uint64(i))
		info := gopacket.CaptureInfo{Timestamp: time.Unix(int64(i), 0), CaptureLength: captured, Length: 1500}
		if err := writer.WritePacket(info, payload); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "source.pcap")
	output := filepath.Join(dir, "result.pcapng")
	restore := func() {
		if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	restore()
	source, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, source.Close)
	run := chaos.Builder{Name: "truncated classic capture", Faults: []chaos.Fault{{
		Inject: func() {
			if err := os.Truncate(path, 0); err != nil {
				t.Fatal(err)
			}
		},
		Remediate: restore,
	}}, During: []func(*testing.T){func(t *testing.T) {
		if _, err := export.WriteSelection(output, source, []int{0}); err == nil || !strings.Contains(err.Error(), "capture changed") {
			t.Fatalf("stale source: %v", err)
		}
		if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("partial export: %v", err)
		}
	}}, After: []func(*testing.T){func(t *testing.T) {
		start := time.Now()
		reopened, err := OpenOffline(path)
		if err != nil {
			t.Fatal(err)
		}
		defer testsupport.Cleanup(t, reopened.Close)
		if reopened.Len() != frames {
			t.Fatal(reopened.Len())
		}
		for i := range frames {
			packet, err := reopened.Packet(i)
			if err != nil || packet.SnapLength != captured || binary.BigEndian.Uint64(packet.Raw) != uint64(i) {
				t.Fatalf("recovered frame %d: %v", i, err)
			}
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatal(elapsed)
		}
		checkOfflineExport(t, reopened, []int{frames - 1, 0})
	}}}.Build()
	run(t)
}

// TestOfflineInspectionErrors keeps missing directory and file errors visible to callers.
func TestOfflineInspectionErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, relative string
	}{
		{"no parent", filepath.Join("missing", "capture")},
		{"no file", "capture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), tc.relative)
			if info, err := InspectInput(path); !errors.Is(err, os.ErrNotExist) || info != nil {
				t.Fatalf("missing input returned metadata %v, %v", info, err)
			}
			if file, err := OpenOffline(path); !errors.Is(err, os.ErrNotExist) || file != nil {
				t.Fatalf("missing input returned %v, %v", file, err)
			}
		})
	}
}

// TestOfflineBeforeIndex substitutes an equally sized file after stat and checks for reads before validation.
func TestOfflineBeforeIndex(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"pcap", "pcapng"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "capture")
			original := filepath.Join(dir, "original")
			data := replacementFixture(t, format, 1024)
			at := time.Unix(42, 0)
			create := func() {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, at, at); err != nil {
					t.Fatal(err)
				}
			}
			create()
			initial, err := InspectInput(path)
			if err != nil {
				t.Fatal(err)
			}
			move := func(from, to string) {
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			run := chaos.Builder{Name: "input replaced before open", Faults: []chaos.Fault{{
				Inject: func() {
					move(path, original)
					create()
				},
				Remediate: func() {
					move(path, filepath.Join(dir, "substitute"))
					move(original, path)
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				f, err := store.OpenCaptureFile(path)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, f.Close)
				input := Offline{file: f, initial: initial}
				scanErr := input.scan()
				offset, err := f.Seek(0, io.SeekCurrent)
				if !errors.Is(scanErr, errCaptureChanged) || input.Len() != 0 || err != nil || offset != 0 {
					t.Fatalf("replacement indexed %d records at offset %d: %v, %v", input.Len(), offset, scanErr, err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				f, err := OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, f.Close)
				checkOfflineExport(t, f, []int{0, 1})
			}}}.Build()
			run(t)
		})
	}
}

// TestOfflineFrameReplacement rejects a same-size edit even on filesystems with coarse timestamps.
func TestOfflineFrameReplacement(t *testing.T) {
	t.Parallel()
	const size = 64
	for _, tc := range []struct {
		name, format string
		relative     int64
		shared       bool
		captured     int
		comment      bool
	}{
		{"pcap payload", "pcap", size - 1, false, size, false}, {"pcapng payload", "pcapng", size - 1, false, size, false},
		{"pcap seconds", "pcap", -16, false, size, false}, {"pcapng timestamp", "pcapng", -12, false, size, false},
		{"pcap wire length", "pcap", -4, false, size, false}, {"pcapng wire length", "pcapng", -4, false, size, false},
		{"pcap link", "pcap", 20, true, size, false},
		{"pcapng section", "pcapng", 8, true, size, false},
		{"pcapng interface", "pcapng", -1, true, size, false},
		{"pcapng padding", "pcapng", size - 1, false, size - 1, false},
		{"pcapng large option", "pcapng", size + headerChunkSize, false, size, true},
		{"pcapng later comment byte", "pcapng", size + 2*headerChunkSize, false, size, true},
		{"pcapng trailer", "pcapng", size + trailerSize - 1, false, size, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			format := tc.format
			t.Parallel()
			captured := tc.captured
			data := replacementFixture(t, format, captured)
			if tc.comment {
				data = appendPacketComment(data)
			}
			dir := t.TempDir()
			path, output := filepath.Join(dir, format), filepath.Join(dir, "selection.pcapng")
			stamp := time.Unix(1700000000, 0)
			replace := func(content []byte) {
				if err := os.WriteFile(path, content, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			restore := func() { replace(data) }
			restore()
			source, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, source.Close)
			if pkt, err := source.Packet(1); err != nil || len(pkt.Raw) != captured || cap(pkt.Raw) != captured {
				t.Fatalf("captured %d, got len %d cap %d: %v", captured, len(pkt.Raw), cap(pkt.Raw), err)
			}
			edited := bytes.Clone(data)
			offset := source.records[1].offset + tc.relative
			if tc.shared {
				offset = tc.relative
				if offset < 0 {
					offset = source.records[1].packet.InterfaceOffset + 8
				}
			}
			edited[offset] ^= 1
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() { replace(edited) }, Remediate: restore,
			}}, During: []func(*testing.T){func(t *testing.T) {
				if p, err := source.Packet(0); tc.shared {
					if err == nil || !strings.Contains(err.Error(), "capture changed") || p.Raw != nil {
						t.Errorf("changed header returned %d bytes and %v", len(p.Raw), err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
				if p, err := source.Packet(1); err == nil || !strings.Contains(err.Error(), "capture changed") || p.Raw != nil {
					t.Errorf("edited frame returned %d bytes and %v", len(p.Raw), err)
				}
				if _, err := export.WriteSelection(output, source, []int{0, 1}); err == nil {
					t.Error("export accepted changed bytes")
				}
				if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("partial export: %v", err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				checkOfflineExport(t, source, []int{0, 1})
			}}}.Build()
			run(t)
		})
	}
}

// appendPacketComment extends the last enhanced packet with a large comment and updates both lengths.
func appendPacketComment(data []byte) []byte {
	const comment, length = 1, 2 * headerChunkSize
	const optionHeader, lengthOffset = 4, 4
	order := binary.LittleEndian
	blockSize := order.Uint32(data[len(data)-trailerSize:])
	extended := blockSize + optionHeader + length
	order.PutUint32(data[len(data)-int(blockSize)+lengthOffset:], extended)
	data = order.AppendUint16(data[:len(data)-trailerSize], comment)
	data = order.AppendUint16(data, length)
	data = append(data, bytes.Repeat([]byte{'x'}, length)...)
	return order.AppendUint32(data, extended)
}

// replacementFixture encodes two distinct frames for partial export checks.
func replacementFixture(t testing.TB, format string, size int) []byte {
	t.Helper()
	var data bytes.Buffer
	classic := pcapgo.NewWriter(&data)
	write := classic.WritePacket
	flush := func() error { return nil }
	if format == "pcapng" {
		ng, err := pcapgo.NewNgWriter(&data, layers.LinkTypeEthernet)
		if err != nil {
			t.Fatal(err)
		}
		write, flush = ng.WritePacket, ng.Flush
	} else if err := classic.WriteFileHeader(65535, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		info := gopacket.CaptureInfo{Timestamp: time.Unix(int64(i+1), 0), CaptureLength: size, Length: size}
		if err := write(info, bytes.Repeat([]byte{byte(i)}, size)); err != nil {
			t.Fatal(err)
		}
	}
	if err := flush(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

// TestOfflineShortRead simulates truncation after the file metadata check.
func TestOfflineShortRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		size, suffix int
	}{
		{"payload", 2, 0},
		{"first option chunk", 1, headerChunkSize},
		{"last option chunk", 1, 3 * headerChunkSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, err := os.CreateTemp(t.TempDir(), "short")
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, f.Close)
			if err := f.Truncate(int64(tc.size + tc.suffix - 1)); err != nil {
				t.Fatal(err)
			}
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			source := Offline{file: f, initial: info, records: []record{{size: tc.size, suffix: tc.suffix}}}
			if p, err := source.Packet(0); !errors.Is(err, io.EOF) || p.Raw != nil {
				t.Fatalf("short read returned %d bytes and %v", len(p.Raw), err)
			}
		})
	}
}

// classicFormat describes one independent PCAP header fixture.
type classicFormat struct {
	name         string
	order        binary.ByteOrder
	magic, limit uint32
}

const classicHeaderBytes = 24

// classicFormats covers each byte order and clock resolution.
func classicFormats() []classicFormat {
	const micros, nanos = 1_000_000, 1_000_000_000
	return []classicFormat{
		{"little micros", binary.LittleEndian, 0xa1b2c3d4, micros},
		{"big micros", binary.BigEndian, 0xa1b2c3d4, micros},
		{"little nanos", binary.LittleEndian, 0xa1b23c4d, nanos},
		{"big nanos", binary.BigEndian, 0xa1b23c4d, nanos},
	}
}

// twoPackets returns independent PCAP bytes and the second record's start.
func (format classicFormat) twoPackets() ([]byte, int) {
	const record, frame = 16, 64
	const second = classicHeaderBytes + record + frame
	data := make([]byte, second+record+frame)
	order := format.order
	order.PutUint32(data, format.magic)
	order.PutUint16(data[4:], 2)
	order.PutUint16(data[6:], 4)
	order.PutUint32(data[16:], frame)
	order.PutUint32(data[20:], uint32(layers.LinkTypeEthernet))
	for _, offset := range []int{classicHeaderBytes, second} {
		order.PutUint32(data[offset:], 42)
		order.PutUint32(data[offset+8:], frame)
		order.PutUint32(data[offset+12:], frame)
	}
	return data, second
}

// secondHeader retains a small first packet and declares the size of the next frame.
func (format classicFormat) secondHeader(snap, captured, wire uint32) []byte {
	const snapOffset, capturedOffset, wireOffset = 16, 8, 12
	data, second := format.twoPackets()
	format.order.PutUint32(data[snapOffset:], snap)
	format.order.PutUint32(data[second+capturedOffset:], captured)
	format.order.PutUint32(data[second+wireOffset:], wire)
	return data[:second+classicRecordHeader]
}

// TestOfflineMaximumSimpleExport reopens a fully captured untimed payload at the reader's size limit.
func TestOfflineMaximumSimpleExport(t *testing.T) {
	t.Parallel()
	const frameBytes = 16 << 20
	packet := store.Packet{Iface: "untimed", Raw: make([]byte, frameBytes), Length: frameBytes}
	packet.Raw[frameBytes-1] = 0x5a
	path := filepath.Join(t.TempDir(), "maximum.pcapng")
	if result, err := export.WritePcapNG(path, []store.Packet{packet}); err != nil || result.Packets != 1 {
		t.Fatalf("maximum simple export %v: %v", result, err)
	}
	file, err := OpenOffline(path)
	if err != nil {
		t.Fatalf("maximum simple export did not reopen: %v", err)
	}
	defer testsupport.Cleanup(t, file.Close)
	got, err := file.Packet(0)
	if err != nil || file.Len() != 1 || got.HasTime() || got.Length != packet.Length || !bytes.Equal(got.Raw, packet.Raw) {
		t.Fatalf("maximum simple packet changed: %d records, %d bytes, %v", file.Len(), len(got.Raw), err)
	}
}

// TestOfflineMaximumExport verifies the largest classic packet through a real PCAPNG selection.
func TestOfflineMaximumExport(t *testing.T) {
	t.Parallel()
	const frameBytes, framing, capturedOffset, word = 16 << 20, 32, 20, 4
	header := classicFormats()[0].secondHeader(0, frameBytes, frameBytes)
	data := make([]byte, len(header)+frameBytes)
	copy(data, header)
	// Leave the last word zero so shortening the capture by four creates a valid option terminator.
	data[len(data)-word-1] = 0xac
	dir := t.TempDir()
	path := filepath.Join(dir, "maximum.pcap")
	output := filepath.Join(dir, "maximum.pcapng")
	if err := os.WriteFile(path, data, 0400); err != nil {
		t.Fatal(err)
	}
	source, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, source.Close)
	if result, err := export.WriteSelection(output, source, []int{1}); err != nil || result.Packets != 1 {
		t.Fatal(result, err)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	field := info.Size() - (frameBytes + framing) + capturedOffset
	setLength := func(captured uint32) func() {
		return func() {
			f, err := os.OpenFile(output, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteAt(binary.LittleEndian.AppendUint32(nil, captured), field)
			if err := errors.Join(err, f.Close()); err != nil {
				t.Fatal(err)
			}
		}
	}
	verify := func(t *testing.T) {
		t.Helper()
		reopened, err := OpenOffline(output)
		if err != nil {
			t.Fatalf("maximum export did not reopen: %v", err)
		}
		defer testsupport.Cleanup(t, reopened.Close)
		got, err := reopened.Packet(0)
		if err != nil || reopened.Len() != 1 || got.Length != frameBytes || got.SnapLength != 0 || !bytes.Equal(got.Raw, data[len(header):]) {
			t.Fatalf("changed maximum packet: %d records, %d bytes, %v", reopened.Len(), len(got.Raw), err)
		}
	}
	run := chaos.Builder{Name: "option consumes framing space", Faults: []chaos.Fault{{
		Inject: setLength(frameBytes - word), Remediate: setLength(frameBytes),
	}}, During: []func(*testing.T){func(t *testing.T) {
		file, err := OpenOffline(output)
		if file != nil {
			testsupport.Cleanup(t, file.Close)
			t.Fatal("accepted oversized block with options")
		}
		if err == nil || !strings.Contains(err.Error(), "invalid pcapng block size") {
			t.Fatalf("expected size error: %v", err)
		}
	}}, After: []func(*testing.T){verify}}.Build()
	run(t)
}

// TestOfflineClassicUnspecified reads a large frame after a small one without changing the header.
func TestOfflineClassicUnspecified(t *testing.T) {
	t.Parallel()
	const frameBytes = (256 << 10) + 1 // One byte past the decoder's default buffer.
	for _, format := range classicFormats() {
		t.Run(format.name, func(t *testing.T) {
			t.Parallel()
			header := format.secondHeader(0, frameBytes, frameBytes+1)
			payload := bytes.Repeat([]byte{0x6c}, frameBytes)
			data := append(header, payload...)
			path := filepath.Join(t.TempDir(), "zero.pcap")
			write := func(body []byte) func() {
				return func() {
					if err := os.WriteFile(path, body, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			run := chaos.Builder{Name: format.name, Faults: []chaos.Fault{{
				Inject: write(data[:len(data)-1]), Remediate: write(data),
			}}, During: []func(*testing.T){func(t *testing.T) {
				file, err := OpenOffline(path)
				if file != nil {
					testsupport.Cleanup(t, file.Close)
					t.Fatal("published incomplete large frame")
				}
				if !errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(err.Error(), "index record 2:") {
					t.Errorf("expected a truncated second frame: %v", err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				file, err := OpenOffline(path)
				if err != nil {
					t.Fatalf("rejected valid large frame: %v", err)
				}
				defer testsupport.Cleanup(t, file.Close)
				packet, err := file.Packet(1)
				if err != nil || file.Len() != 2 || packet.SnapLength != 0 || packet.Length != frameBytes+1 || !bytes.Equal(packet.Raw, payload) {
					t.Fatalf("unexpected large packet: frames=%d snap=%d wire=%d captured=%d error=%v", file.Len(), packet.SnapLength, packet.Length, len(packet.Raw), err)
				}
				checkOfflineExport(t, file, []int{0, 1})
			}}}.Build()
			run(t)
		})
	}
}

// TestOfflineClassicDecoderLimit rejects overlong claims before reading any payload.
func TestOfflineClassicDecoderLimit(t *testing.T) {
	t.Parallel()
	const ceiling = 16 << 20
	for _, tc := range []struct {
		name          string
		snap, claimed uint32
	}{
		{"unspecified limit", 0, ceiling + 1},
		{"maximum size field", 0, ^uint32(0)},
		{"maximum declaration", ^uint32(0), ceiling + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			header := classicFormats()[0].secondHeader(tc.snap, tc.claimed, tc.claimed)
			path := filepath.Join(t.TempDir(), "oversize.pcap")
			if err := os.WriteFile(path, header, 0400); err != nil {
				t.Fatal(err)
			}
			file, err := OpenOffline(path)
			if file != nil {
				testsupport.Cleanup(t, file.Close)
				t.Fatal("accepted overlong classic declaration")
			}
			want := fmt.Sprintf("index record 2: capture length exceeds snap length: %d > %d", tc.claimed, ceiling)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("missing decoder ceiling: %v", err)
			}
		})
	}
}

// TestOfflineClassicReservation checks that complete fixed-size packets do not outgrow the first index allocation.
func TestOfflineClassicReservation(t *testing.T) {
	t.Parallel()
	const frames, recordHeader = 257, 16
	for _, format := range classicFormats() {
		t.Run(format.name, func(t *testing.T) {
			t.Parallel()
			const payload = 1
			data, second := format.twoPackets()
			header := data[:classicHeaderBytes]
			record := data[second : second+recordHeader+payload]
			format.order.PutUint32(header[16:], payload)
			format.order.PutUint32(record[8:], payload)
			path := filepath.Join(t.TempDir(), "fixed.pcap")
			if err := os.WriteFile(path, append(header, bytes.Repeat(record, frames)...), 0400); err != nil {
				t.Fatal(err)
			}
			source, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, source.Close)
			if source.Len() != frames || cap(source.records) != frames {
				t.Fatalf("indexed %d frames in %d slots, want %d", source.Len(), cap(source.records), frames)
			}
			last, err := source.Packet(frames - 1)
			if err != nil || !bytes.Equal(last.Raw, record[recordHeader:]) || last.SnapLength != payload {
				t.Fatalf("last frame %+v: %v", last, err)
			}
		})
	}
}

// TestOfflineClassicLinkFlags enumerates the allowed FCS encodings independently of the reader's mask.
func TestOfflineClassicLinkFlags(t *testing.T) {
	t.Parallel()
	const present = 1 << 10
	var allowed [1 << 16]bool
	for words := range 16 {
		allowed[words<<12] = true
		allowed[words<<12|present] = true
	}
	for flags := range uint32(len(allowed)) {
		const allLinkBits = 0xffff
		if got := validPCAPLinkFlags(flags<<16 | allLinkBits); got != allowed[flags] {
			t.Fatalf("flags %#04x accepted=%v, want %v", flags, got, allowed[flags])
		}
	}
}

// TestOfflineClassicLinkBits checks every reserved bit before any index becomes visible.
func TestOfflineClassicLinkBits(t *testing.T) {
	t.Parallel()
	const linkOffset = 20
	const ethernetWithFCS = 0x24000001 // Four FCS bytes, present bit and Ethernet.
	for _, format := range classicFormats() {
		for _, bit := range []uint{16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 27} {
			name := fmt.Sprintf("%s/reserved bit %d", format.name, bit)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repaired, _ := format.twoPackets()
				// Legacy timezone and timestamp accuracy fields must be ignored.
				format.order.PutUint32(repaired[8:], 3600)
				format.order.PutUint32(repaired[12:], 10)
				format.order.PutUint32(repaired[linkOffset:], ethernetWithFCS)
				bad := bytes.Clone(repaired)
				format.order.PutUint32(bad[linkOffset:], ethernetWithFCS|1<<bit)
				const diagnostic = "index record 1: reserved pcap link-type bits"
				checkMetadataRecovery(t, "header only", diagnostic, bad[:classicHeaderBytes], repaired)
				checkMetadataRecovery(t, "two packets", diagnostic, bad, repaired)
			})
		}
	}
}

// TestOfflineClassicFraction checks raw subsecond boundaries before timestamp normalization.
func TestOfflineClassicFraction(t *testing.T) {
	t.Parallel()
	for _, format := range classicFormats() {
		t.Run(format.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "clock.pcap")
			data, second := format.twoPackets()
			order := format.order
			write := func(fraction uint32) {
				order.PutUint32(data[second+4:], fraction)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			valid := func(t *testing.T) {
				file, err := OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, file.Close)
				want := time.Unix(43, -int64(time.Second)/int64(format.limit))
				if file.Len() != 2 || !file.Metadata(1).Time.Equal(want) {
					t.Fatalf("last tick: want %v", want)
				}
			}
			write(format.limit - 1)
			valid(t)
			for _, bad := range []uint32{format.limit, ^uint32(0)} {
				run := chaos.Builder{Name: "invalid timestamp fraction", Faults: []chaos.Fault{{
					Inject: func() { write(bad) }, Remediate: func() { write(format.limit - 1) },
				}}, During: []func(*testing.T){func(t *testing.T) {
					file, err := OpenOffline(path)
					if file != nil {
						testsupport.Cleanup(t, file.Close)
						t.Fatalf("accepted invalid fraction %d", bad)
					}
					if err == nil || !strings.Contains(err.Error(), "index record 2: invalid pcap timestamp fraction") {
						t.Fatalf("fraction %d: %v", bad, err)
					}
					if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
						t.Fatalf("input changed: %v", err)
					}
				}}, After: []func(*testing.T){valid}}.Build()
				run(t)
			}
		})
	}
}

// TestOfflineClassicShortHeader rejects a partial record header after a valid frame.
func TestOfflineClassicShortHeader(t *testing.T) {
	t.Parallel()
	const globalHeader, packetHeader, size = 24, 16, 64
	data := replacementFixture(t, "pcap", size)
	path := filepath.Join(t.TempDir(), "short.pcap")
	if err := os.WriteFile(path, data[:globalHeader+packetHeader+size+packetHeader-1], 0600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(path)
	if file != nil {
		testsupport.Cleanup(t, file.Close)
		t.Fatal("published partial capture")
	}
	if !errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(err.Error(), "index record 2:") {
		t.Fatalf("truncated header: %v", err)
	}
}

// TestOfflineFractionalClock verifies tick precision, signed offsets and timestamp-less blocks.
func TestOfflineFractionalClock(t *testing.T) {
	t.Parallel()
	const negativeOne = ^uint64(0)
	for _, tc := range []struct {
		name      string
		kind      uint32
		clock     pcapgo.NgResolution
		high, low uint32
		offset    uint64
		want      time.Time
		invalid   bool
	}{
		{"binary final tick", enhancedBlock, 0x8a, 0, 1023, 0, time.Unix(0, 999023437), false},
		{"binary with negative offset", legacyBlock, 0xa0, 1, 1 << 31, negativeOne, time.Unix(0, 500000000), false},
		{"binary with positive offset", enhancedBlock, 0x8a, 0, 512, 7, time.Unix(7, 500000000), false},
		{"subnanosecond", enhancedBlock, 0xbf, 0, 1, 0, time.Unix(0, 0), false},
		{"simple has no time", simpleBlock, 0x8a, 0, 0, 1, time.Time{}, false},
		{"seconds overflow", enhancedBlock, 0x80, 1 << 31, 0, 0, time.Time{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := ngBlocks{block: make([]byte, packetPrefix), order: binary.BigEndian}
			b.order.PutUint32(b.block, tc.kind)
			b.order.PutUint32(b.block[12:], tc.high)
			b.order.PutUint32(b.block[16:], tc.low)
			got, err := b.packetTime(pcapgo.NgInterface{TimestampResolution: tc.clock, TimestampOffset: tc.offset}, time.Time{})
			if (err != nil) != tc.invalid || !got.Equal(tc.want) {
				t.Fatalf("got %v, %v want %v invalid %t", got, err, tc.want, tc.invalid)
			}
		})
	}
}

// TestClockInstant rejects out-of-range fractions instead of carrying into another second.
func TestClockInstant(t *testing.T) {
	t.Parallel()
	const second = uint64(time.Second)
	for _, tc := range []struct {
		name    string
		nanos   uint64
		invalid bool
	}{
		{"epoch", 0, false},
		{"last nanosecond", second - 1, false},
		{"whole second", second, true},
		{"overflow", math.MaxUint64, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := clockInstant(0, 0, tc.nanos)
			if (err != nil) != tc.invalid || (!tc.invalid && (got.Unix() != 0 || testsupport.Count(got.Nanosecond()) != tc.nanos)) {
				t.Fatalf("fraction %d returned %v, %v", tc.nanos, got, err)
			}
		})
	}
}

// clockOffsetBits encodes the signed PCAPNG offset independently of the reader's sign handling.
func clockOffsetBits(t *testing.T, seconds int64) uint64 {
	t.Helper()
	var field [8]byte
	if _, err := binary.Encode(field[:], binary.BigEndian, seconds); err != nil {
		t.Fatal(err)
	}
	return binary.BigEndian.Uint64(field[:])
}

// TestOfflineClockRange checks both sides of the time.Time comparison limit.
func TestOfflineClockRange(t *testing.T) {
	t.Parallel()
	last := math.MaxInt64 + (time.Time{}).Unix()
	const maxFraction = 999999999
	for _, tc := range []struct {
		name    string
		offset  uint64
		invalid bool
	}{
		{"last ordered second", clockOffsetBits(t, last), false},
		{"first wrapped second", clockOffsetBits(t, last+1), true},
		{"maximum signed offset", math.MaxInt64, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := ngBlocks{order: binary.BigEndian, block: make([]byte, packetPrefix)}
			b.order.PutUint32(b.block, enhancedBlock)
			const lowOffset = 16
			b.order.PutUint32(b.block[lowOffset:], maxFraction)
			got, err := b.packetTime(pcapgo.NgInterface{TimestampResolution: 9, TimestampOffset: tc.offset}, time.Time{})
			if tc.invalid {
				if err == nil || !got.IsZero() {
					t.Fatalf("accepted wrapped timestamp at %d, before epoch=%v", tc.offset, got.Before(time.Unix(0, 0)))
				}
			} else if err != nil || got.Unix() != last || got.Nanosecond() != maxFraction || !got.After(time.Unix(0, 0)) {
				t.Fatalf("lost last ordered second at %d: %v", tc.offset, err)
			}
		})
	}
}

// TestOfflineClockReference compares every resolution to an independent exact ratio.
func TestOfflineClockReference(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		base int64
		flag byte
	}{
		{"decimal", 10, 0},
		{"binary", 2, 0x80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const tickOffset, exponentCount = 12, 128
			b := ngBlocks{order: binary.BigEndian, block: make([]byte, packetPrefix)}
			b.order.PutUint32(b.block, legacyBlock)
			last := math.MaxInt64 + (time.Time{}).Unix()
			for exp := range exponentCount {
				clock := pcapgo.NgResolution(tc.flag | byte(exp))
				frequency := new(big.Int).Exp(big.NewInt(tc.base), big.NewInt(int64(exp)), nil)
				for _, ticks := range []uint64{0, 1, 999999999, 1000000000, 0x123456789abcdef, 1 << 63, math.MaxUint64} {
					b.order.PutUint64(b.block[tickOffset:], ticks)
					var total, sec, ns big.Int
					total.Mul(total.SetUint64(ticks), big.NewInt(int64(time.Second)))
					total.Quo(&total, frequency)
					sec.QuoRem(&total, big.NewInt(int64(time.Second)), &ns)
					for _, offset := range []int64{math.MinInt64, -1, 1, last, math.MaxInt64} {
						var sum big.Int
						sum.Add(&sec, big.NewInt(offset))
						wantErr := !sum.IsInt64() || sum.Int64() > last
						got, err := b.packetTime(pcapgo.NgInterface{TimestampResolution: clock, TimestampOffset: clockOffsetBits(t, offset)}, time.Time{})
						if (err != nil) != wantErr || (!wantErr && (got.Unix() != sum.Int64() || int64(got.Nanosecond()) != ns.Int64())) {
							t.Fatalf("%d^%d ticks=%d offset=%d got %d s and %d ns, err=%v want %s s and %s ns, invalid=%v", tc.base, exp, ticks, offset, got.Unix(), got.Nanosecond(), err, sum.String(), ns.String(), wantErr)
						}
					}
				}
			}
		})
	}
}

// TestOfflineHeaderReadError preserves descriptor errors during header verification.
func TestOfflineHeaderReadError(t *testing.T) {
	t.Parallel()
	file, err := os.CreateTemp(t.TempDir(), "capture")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	header := indexHeader(0, []byte("header"), nil)
	if err := header.verify(file, header.verificationBuffer(0)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed header read: %v", err)
	}
}

// TestOfflineInterfaceDigest binds the indexed interface to the original clock byte.
func TestOfflineInterfaceDigest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		clock, decoded byte
	}{
		{"explicit seconds", 0, 0x80},
		{"nanoseconds", 9, 9},
		{"binary clock above decoder range", 0xff, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const ethernet, size, resolution, valueOffset = 1, 28, 9, 20
			idb := binary.LittleEndian.AppendUint32(nil, interfaceBlock)
			idb = binary.LittleEndian.AppendUint32(idb, size)
			idb = binary.LittleEndian.AppendUint32(idb, ethernet)
			idb = binary.LittleEndian.AppendUint32(idb, 0)
			idb = append(idb, resolution, 0, 1, 0, tc.clock, 0, 0, 0)
			idb = binary.LittleEndian.AppendUint32(idb, size)
			b := ngBlocks{order: binary.LittleEndian, input: bufio.NewReader(bytes.NewReader(idb))}
			decoded := make([]byte, size)
			if _, err := io.ReadFull(&b, decoded); err != nil {
				t.Fatal(err)
			}
			if decoded[valueOffset] != tc.decoded || len(b.interfaces) != 1 || b.interfaces[0].header.digest != sha256.Sum256(idb) {
				t.Fatalf("lost original clock fingerprint after adaptation to %#x", decoded[valueOffset])
			}
		})
	}
}

// TestOfflineDroppedInterfaces checks a descriptor flood against the decoder's actual table in each section.
func TestOfflineDroppedInterfaces(t *testing.T) {
	t.Parallel()
	const budget, entryCost = 16 << 20, 256
	const limit = budget / entryCost
	const sectionSize, idbSize, frameSize = 28, 20, 20
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			base := simpleSection(order, 3, ^uint32(0))
			idb := base[sectionSize : sectionSize+idbSize]
			frame := base[len(base)-frameSize:]
			const extra = 4096
			var data bytes.Buffer
			data.Write(base[:sectionSize])
			data.Write(bytes.Repeat(idb, limit+extra))
			data.Write(frame)
			data.Write(simpleSection(order, 1, ^uint32(0)))
			b := &ngBlocks{input: bufio.NewReader(&data)}
			reader, err := b.newReader()
			if err != nil {
				t.Fatal(err)
			}
			for i, tc := range []struct{ count, size int }{{limit, 3}, {2, 1}} {
				raw, ci, err := reader.ZeroCopyReadPacketData()
				if err != nil || ci.InterfaceIndex != 0 || len(raw) != tc.size || reader.NInterfaces() != tc.count {
					t.Fatalf("section %d first packet length %d count %d: %v", i, len(raw), reader.NInterfaces(), err)
				}
				// Only the descriptor currently entering pcapgo may await acceptance.
				if len(b.interfaces) < reader.NInterfaces() || len(b.interfaces) > reader.NInterfaces()+1 {
					t.Errorf("retained %d interface references for %d accepted descriptions", len(b.interfaces), reader.NInterfaces())
				}
			}
			if _, _, err := reader.ZeroCopyReadPacketData(); err != io.EOF {
				t.Fatalf("reading past final packet: %v", err)
			}
		})
	}
}

// TestOfflineDiscardedMetadata validates even unreferenced descriptions beyond the decoder limit.
func TestOfflineDiscardedMetadata(t *testing.T) {
	t.Parallel()
	const firstDropped = 65536
	const sectionSize, idbSize, sizeOffset = 28, 20, 4
	const optionSize, resolution, badLength = 8, 9, 2
	const packetSize, interfaceOffset = 36, 8
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			base := simpleSection(order, 3, 100)
			idb := base[sectionSize : sectionSize+idbSize]
			full := append(bytes.Clone(base), bytes.Repeat(idb, firstDropped)...)
			restored := append(bytes.Clone(base), simpleSection(order, 1, 100)...)
			invalid := bytes.Clone(idb[:idbSize-trailerSize])
			order.PutUint32(invalid[sizeOffset:], idbSize+optionSize)
			invalid = order.AppendUint16(invalid, resolution)
			invalid = order.AppendUint16(invalid, badLength)
			invalid = order.AppendUint32(invalid, 0)
			invalid = order.AppendUint32(invalid, idbSize+optionSize)
			timed := limitSection(order, enhancedBlock, 4, false)
			dropped := timed[len(timed)-packetSize:]
			order.PutUint32(dropped[interfaceOffset:], firstDropped)
			for _, tc := range []struct {
				name, diagnostic string
				tail             []byte
			}{
				{"bad resolution", "invalid pcapng timestamp resolution length", invalid},
				{"dropped interface", "Interface id 65536 not present", dropped},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					checkMetadataRecovery(t, tc.name, tc.diagnostic, append(bytes.Clone(full), tc.tail...), restored)
				})
			}
		})
	}
}

// TestOfflineFullInterfaceTable reopens every frame when the source fills pcapgo's interface budget.
func TestOfflineFullInterfaceTable(t *testing.T) {
	t.Parallel()
	// gopacket v1.8.1 charges 256 bytes per entry in addition to its strings.
	const budget, entries, cost = 16 << 20, 256, 256
	const labelBytes = budget/entries - cost
	iface := pcapgo.NgInterface{LinkType: layers.LinkTypeEthernet, Name: strings.Repeat("n", labelBytes)}
	path := filepath.Join(t.TempDir(), "full.pcapng")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	w, err := pcapgo.NewNgWriterInterface(file, iface, pcapgo.DefaultNgWriterOptions)
	if err != nil {
		t.Fatal(err)
	}
	positions := make([]int, entries)
	for i := range positions {
		if i != 0 {
			if _, err := w.AddInterface(iface); err != nil {
				t.Fatal(err)
			}
		}
		ci := gopacket.CaptureInfo{Timestamp: time.Unix(1, int64(i)), CaptureLength: 1, Length: 1, InterfaceIndex: i}
		if err := w.WritePacket(ci, []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
		positions[i] = i
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	source, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, source.Close)
	if source.Len() != entries || source.Metadata(0).InterfaceOffset == source.Metadata(entries-1).InterfaceOffset {
		t.Fatal("source did not index every interface")
	}
	checkOfflineExport(t, source, positions)
}

// TestOfflineSharedLabels requires one backing string per interface even after sanitization.
func TestOfflineSharedLabels(t *testing.T) {
	t.Parallel()
	const frames = 512
	const maxName = 65535
	suffix := strings.Repeat("a", maxName-1)
	for _, tc := range []struct{ name, raw, want string }{
		{"maximum control name", "\x1b" + suffix, "?" + suffix},
		{"maximum terminated name", "a\x00" + suffix[1:], "a"},
		{"empty with suffix", "\x00" + suffix, "interface-0"},
		{"invalid prefix at maximum", "\xff" + suffix, "interface-0"},
		{"invalid throughout", strings.Repeat("\xff", maxName), "interface-0"},
		{"invalid after terminator", "uplink\x00\xff", "uplink"},
		{"valid replacement character", "uplink\ufffd", "uplink\ufffd"},
		{"unnamed", "", "interface-0"},
		{"printable", "uplink", "uplink"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var data bytes.Buffer
			const next = "next section"
			for _, name := range []string{tc.raw, next} {
				iface := pcapgo.DefaultNgInterface
				iface.Name = name
				w, err := pcapgo.NewNgWriterInterface(&data, iface, pcapgo.DefaultNgWriterOptions)
				if err != nil {
					t.Fatal(err)
				}
				payload := []byte("test")
				ci := gopacket.CaptureInfo{Timestamp: time.Unix(1, 0), Length: len(payload), CaptureLength: len(payload)}
				for range frames {
					if err := w.WritePacket(ci, payload); err != nil {
						t.Fatal(err)
					}
				}
				if err := w.Flush(); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(t.TempDir(), "labels.pcapng")
			if err := os.WriteFile(path, data.Bytes(), 0400); err != nil {
				t.Fatal(err)
			}
			file, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			if file.Len() != 2*frames {
				t.Fatalf("indexed %d frames", file.Len())
			}
			checkOfflineExport(t, file, []int{0, frames - 1, frames, 2*frames - 1})
			original, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(original, data.Bytes()) {
				t.Fatalf("input changed after export: %v", err)
			}
			for section, want := range []string{tc.want, next} {
				first := file.Metadata(section * frames).Iface
				if first != want {
					t.Fatalf("unexpected label in section %d", section)
				}
				for i := range frames {
					got := file.Metadata(section*frames + i).Iface
					if len(got) != len(first) || reflect.ValueOf(got).Pointer() != reflect.ValueOf(first).Pointer() {
						t.Fatalf("section %d frame %d retained another label", section, i)
					}
				}
			}
		})
	}
}

// BenchmarkOfflineHeaders isolates the shared metadata checks performed on every packet read.
func BenchmarkOfflineHeaders(b *testing.B) {
	for _, tc := range []struct {
		name            string
		section, header int
	}{
		{"classic", 0, 24},
		{"interface", 28, 64},
		{"large", 28, 65560},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := bytes.Repeat([]byte{42}, tc.section+tc.header)
			path := filepath.Join(b.TempDir(), "headers")
			if err := os.WriteFile(path, data, 0400); err != nil {
				b.Fatal(err)
			}
			file, err := os.Open(path)
			if err != nil {
				b.Fatal(err)
			}
			defer testsupport.Cleanup(b, file.Close)
			var section *captureHeader
			if tc.section != 0 {
				section = indexHeader(0, data[:tc.section], nil)
			}
			header := indexHeader(int64(tc.section), data[tc.section:], section)
			for b.Loop() {
				if err := header.verify(file, header.verificationBuffer(0)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestOfflineHeaderChunks checks the last byte of exact and partial verification chunks.
func TestOfflineHeaderChunks(t *testing.T) {
	t.Parallel()
	const chunk = headerChunkSize
	for _, tc := range []struct {
		name string
		size int
	}{
		{"one byte", 1}, {"just below", chunk - 1}, {"exact", chunk}, {"partial tail", chunk + 1}, {"multiple", 3 * chunk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file, err := os.CreateTemp(t.TempDir(), "header")
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			const start = 7
			data := bytes.Repeat([]byte{42}, tc.size)
			header := indexHeader(start, data, nil)
			write := func(value byte) func() {
				return func() {
					data[len(data)-1] = value
					if _, err := file.WriteAt(data, start); err != nil {
						t.Fatal(err)
					}
				}
			}
			check := func(t *testing.T) {
				if err := header.verify(file, header.verificationBuffer(0)); err != nil {
					t.Fatal(err)
				}
			}
			restore := write(42)
			restore()
			check(t)
			scenario := chaos.Builder{Name: "edit last header byte", Faults: []chaos.Fault{{Inject: write(43), Remediate: restore}}, During: []func(*testing.T){func(t *testing.T) {
				if err := header.verify(file, header.verificationBuffer(0)); !errors.Is(err, errCaptureChanged) {
					t.Fatalf("changed tail: %v", err)
				}
			}}, After: []func(*testing.T){check}}
			scenario.Build()(t)
			if err := file.Truncate(int64(start + tc.size - 1)); err != nil {
				t.Fatal(err)
			}
			if err := header.verify(file, header.verificationBuffer(0)); err == nil {
				t.Fatal("accepted truncated header")
			}
		})
	}
}

// BenchmarkOfflinePacketRead measures the cost of verifying a small frame with large options.
func BenchmarkOfflinePacketRead(b *testing.B) {
	const frameSize = 64
	for _, tc := range []struct {
		name     string
		comments int
	}{
		{"plain", 0}, {"16KiB", 1}, {"1MiB", 64},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := replacementFixture(b, "pcapng", frameSize)
			for range tc.comments {
				data = appendPacketComment(data)
			}
			path := filepath.Join(b.TempDir(), "frame.pcapng")
			if err := os.WriteFile(path, data, 0400); err != nil {
				b.Fatal(err)
			}
			source, err := OpenOffline(path)
			if err != nil {
				b.Fatal(err)
			}
			defer testsupport.Cleanup(b, source.Close)
			for b.Loop() {
				frame, err := source.Packet(1)
				if err != nil || len(frame.Raw) != frameSize || cap(frame.Raw) != frameSize {
					b.Fatalf("frame length %d capacity %d: %v", len(frame.Raw), cap(frame.Raw), err)
				}
			}
		})
	}
}

// TestOfflineInlineSuffix ensures ordinary records need no second read and large options stay bounded.
func TestOfflineInlineSuffix(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		suffix, want int
	}{
		{"classic", 0, 0},
		{"aligned PCAPNG", 4, 4},
		{"maximum padding", 7, 7},
		{"first option", 8, 7},
		{"maximum block budget", maxRecordSize, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := record{suffix: tc.suffix}
			if got := r.inlineSuffix(); got != tc.want {
				t.Fatalf("inline bytes %d, want %d", got, tc.want)
			}
		})
	}
}

// TestOfflineBufferedDigest checks complete records without allowing a second file read.
func TestOfflineBufferedDigest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		data string
		want error
	}{
		{"matching record", "abc", nil}, {"same length edit", "abd", errCaptureChanged}, {"missing bytes", "", errCaptureChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			digest := sha256.Sum256([]byte("abc"))
			if err := verificationBuffer(nil).verifyBytes(nil, []byte(tc.data), 0, 0, digest); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

// BenchmarkOfflineClock alternates resolutions and signed offsets on a single scanner.
func BenchmarkOfflineClock(b *testing.B) {
	const highOffset, lowOffset = 12, 16
	scanner := ngBlocks{block: make([]byte, packetPrefix), order: binary.BigEndian}
	scanner.order.PutUint32(scanner.block, enhancedBlock)
	cases := []struct {
		iface     pcapgo.NgInterface
		high, low uint32
		want      time.Time
	}{
		{pcapgo.NgInterface{TimestampResolution: 0xa0}, 1, 1 << 31, time.Unix(1, 500000000)},
		{pcapgo.NgInterface{TimestampResolution: 6, TimestampOffset: ^uint64(0)}, 0, 2500000, time.Unix(1, 500000000)},
		{pcapgo.NgInterface{TimestampResolution: 0xc0}, 1 << 31, 0, time.Unix(0, 500000000)},
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, tc := range cases {
			scanner.order.PutUint32(scanner.block[highOffset:], tc.high)
			scanner.order.PutUint32(scanner.block[lowOffset:], tc.low)
			if got, err := scanner.packetTime(tc.iface, time.Time{}); err != nil || !got.Equal(tc.want) {
				b.Fatalf("clock %v got %v, %v, want %v", tc.iface, got, err, tc.want)
			}
		}
	}
}

// TestOfflineChronological requires a complete ordered clock across section boundaries.
func TestOfflineChronological(t *testing.T) {
	t.Parallel()
	order := binary.LittleEndian
	timed := limitSection(order, enhancedBlock, 4, false)
	later := bytes.Clone(timed)
	const packetBytes = packetPrefix + 4 + trailerSize
	const timestampLow = 16
	order.PutUint32(later[len(later)-packetBytes+timestampLow:], 2)
	missing := limitSection(order, simpleBlock, 4, false)
	for _, tc := range []struct {
		name     string
		sections [][]byte
		want     bool
	}{
		{"tied then increasing", [][]byte{timed, timed, later}, true},
		{"backward then increasing", [][]byte{later, timed, later}, false},
		{"missing first", [][]byte{missing, timed, later}, false},
		{"missing last", [][]byte{timed, missing}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "sections.pcapng")
			if err := os.WriteFile(path, bytes.Join(tc.sections, nil), 0600); err != nil {
				t.Fatal(err)
			}
			file, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			if file.Chronological() != tc.want || file.Len() != len(tc.sections) {
				t.Fatalf("%d frames, chronological %v want %v", file.Len(), file.Chronological(), tc.want)
			}
		})
	}
}

// TestOfflineIndexReservation bounds the first expansion of a conservative estimate.
func TestOfflineIndexReservation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                    string
		used, initial, expected int
	}{
		{"empty", 0, 0, 1},
		{"first", 1, 1, 2},
		{"one spare", 1022, 1023, 1023},
		{"irregular", 1023, 1023, 2046},
		{"half", recordsPerBlock / 2, recordsPerBlock / 2, recordsPerBlock},
		{"almost full", recordsPerBlock - 1, recordsPerBlock - 1, recordsPerBlock},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file := Offline{chronological: true, records: make([]record, tc.used, tc.initial)}
			marker := time.Unix(1700000000, 0)
			if tc.used != 0 {
				file.records[tc.used-1] = record{packet: store.Packet{Time: marker}}
			}
			file.appendRecord(record{packet: store.Packet{Time: marker.Add(time.Second)}, size: 1})
			if cap(file.records) != tc.expected || file.Len() != tc.used+1 || !file.Chronological() {
				t.Fatalf("first block capacity %d, want %d after %d rows", cap(file.records), tc.expected, tc.used+1)
			}
			if tc.used != 0 && !file.Metadata(tc.used-1).Time.Equal(marker) {
				t.Fatal("lost indexed row before growth")
			}
			if file.CapturedLength(tc.used) != 1 {
				t.Fatal("lost new record after growth")
			}
		})
	}
}

// BenchmarkOfflineIndexGrowth indexes one-byte frames with a large snapshot limit.
func BenchmarkOfflineIndexGrowth(b *testing.B) {
	for _, tc := range []struct {
		name   string
		pcapng bool
	}{
		{"PCAP", false}, {"PCAPNG", true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			const frames = recordsPerBlock + 1
			const snap = 65535
			markers := make([]byte, frames)
			const middle, last = recordsPerBlock / 2, recordsPerBlock - 1
			markers[0], markers[middle], markers[last], markers[last+1] = 1, 2, 3, 4
			var data bytes.Buffer
			if tc.pcapng {
				section := simpleSection(binary.LittleEndian, snap, 1)
				const simpleBytes = 20
				data.Write(section[:len(section)-simpleBytes])
				block := section[len(section)-simpleBytes:]
				for _, marker := range markers {
					block[blockHeader] = marker
					data.Write(block)
				}
			} else {
				writer := pcapgo.NewWriterNanos(&data)
				if err := writer.WriteFileHeader(snap, layers.LinkTypeEthernet); err != nil {
					b.Fatal(err)
				}
				info := gopacket.CaptureInfo{Timestamp: time.Unix(1, 0), Length: 1, CaptureLength: 1}
				for _, marker := range markers {
					if err := writer.WritePacket(info, []byte{marker}); err != nil {
						b.Fatal(err)
					}
				}
			}
			path := filepath.Join(b.TempDir(), tc.name)
			if err := os.WriteFile(path, data.Bytes(), 0o400); err != nil {
				b.Fatal(err)
			}
			checkIndexedMarkers(b, path, markers, !tc.pcapng, []int{0, middle, last, last + 1})
			b.ReportAllocs()
			b.SetBytes(int64(data.Len()))
			for b.Loop() {
				file, err := OpenOffline(path)
				if err != nil {
					b.Fatal(err)
				}
				if err := file.Close(); err != nil {
					b.Fatal(err)
				}
				if file.Len() != frames || file.CapturedLength(frames-1) != 1 {
					b.Fatalf("unexpected index for %d frames", file.Len())
				}
			}
		})
	}
}

// checkIndexedMarkers verifies original bytes and indexed metadata before measuring scan time.
func checkIndexedMarkers(b *testing.B, path string, markers []byte, ordered bool, indices []int) {
	b.Helper()
	input, err := OpenOffline(path)
	if err != nil {
		b.Fatal(err)
	}
	defer testsupport.Cleanup(b, input.Close)
	if input.Len() != len(markers) || input.Chronological() != ordered || input.Summary(indices).Total.Captured != int64(len(indices)) {
		b.Fatal("incorrect index or timestamps")
	}
	for _, i := range indices {
		packet, err := input.Packet(i)
		if err != nil || !bytes.Equal(packet.Raw, markers[i:i+1]) || input.View(i).Length() != packet.Length || input.View(i).Iface() != packet.Iface {
			b.Fatalf("incorrect frame %d, bytes %x, error %v", i, packet.Raw, err)
		}
	}
}

// TestOfflineIndexGrowth bounds the growing slice while checking access across completed blocks.
func TestOfflineIndexGrowth(t *testing.T) {
	t.Parallel()
	const block = 32768
	file := Offline{chronological: true}
	start := time.Unix(1700000000, 0)
	var copied int
	for i := range 2*block + 2 {
		used, prior := len(file.records), cap(file.records)
		packet := store.Packet{Time: start.Add(time.Duration(i)), Length: i + 1}
		file.appendRecord(record{packet: packet, size: 1})
		if cap(file.records) != prior {
			copied += used
		}
		if cap(file.records) > block || copied >= 2*block {
			t.Fatalf("after %d additions: capacity %d, copied %d rows", i+1, cap(file.records), copied)
		}
		if file.Len() != i+1 || len(file.records) > block {
			t.Fatalf("after %d additions: count %d growing slice %d", i+1, file.Len(), len(file.records))
		}
	}
	if !file.Chronological() {
		t.Fatal("lost timestamp order")
	}
	for _, i := range []int{0, 1, block - 1, block, block + 1, 2*block - 1, 2 * block, 2*block + 1} {
		stamp, ok := file.Timestamp(i)
		if !ok || !stamp.Equal(start.Add(time.Duration(i))) || file.Metadata(i).Length != i+1 || file.CapturedLength(i) != 1 {
			t.Fatalf("incorrect frame %d", i)
		}
	}
}

// TestOfflineIndexGrowthRecovery checks absolute error positions and reads across a clock reset at rollover.
func TestOfflineIndexGrowthRecovery(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	writer := pcapgo.NewWriterNanos(&buf)
	const size = 4
	if err := writer.WriteFileHeader(size, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	const count = recordsPerBlock + 2
	for i := range count {
		ci := gopacket.CaptureInfo{Timestamp: base.Add(time.Duration(i % recordsPerBlock)), CaptureLength: size, Length: size}
		if err := writer.WritePacket(ci, binary.LittleEndian.AppendUint32(nil, uint32(i))); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "boundary.pcap")
	if err := os.WriteFile(path, buf.Bytes()[:buf.Len()-1], 0600); err != nil {
		t.Fatal(err)
	}
	if file, err := OpenOffline(path); file != nil || err == nil || !strings.Contains(err.Error(), fmt.Sprintf("index record %d:", count)) {
		t.Fatalf("truncated final record: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	if file.Chronological() || file.Len() != count {
		t.Fatalf("chronological %t length %d", file.Chronological(), file.Len())
	}
	if capacity := cap(file.blocks[0].records); capacity != recordsPerBlock {
		t.Fatalf("first block retained %d slots for %d records", capacity, recordsPerBlock)
	}
	indices := []int{0, recordsPerBlock - 1, recordsPerBlock, count - 1}
	for _, i := range indices {
		packet, err := file.Packet(i)
		if err != nil || !bytes.Equal(packet.Raw, binary.LittleEndian.AppendUint32(nil, testsupport.Uint32(i))) {
			t.Fatalf("record %d: %x %v", i, packet.Raw, err)
		}
	}
	want := TrafficTotals{Frames: len(indices), Wire: int64(size * len(indices)), Captured: int64(size * len(indices))}
	if got := file.Summary(indices).Total; got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

// TestOfflineDecode compares indexed fields with live decoding at the Ethernet header boundary.
func TestOfflineDecode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		link  layers.LinkType
		size  int
		short bool
	}{
		{"one byte", layers.LinkTypeEthernet, 1, true},
		{"missing type byte", layers.LinkTypeEthernet, 13, true},
		{"complete header", layers.LinkTypeEthernet, 14, false},
		{"other link", layers.LinkTypeRaw, 13, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := bytes.Repeat([]byte{42}, tc.size)
			ci := gopacket.CaptureInfo{Length: 100, CaptureLength: len(data), Timestamp: time.Unix(1700000000, 0)}
			iface := pcapgo.NgInterface{Name: "fixture", LinkType: tc.link}
			raw := gopacket.NewPacket(data, tc.link, gopacket.NoCopy)
			raw.Metadata().CaptureInfo = ci
			want, err := Decode(raw, iface.Name)
			if err != nil || want.Summary != want.String() {
				t.Fatalf("live decode: %+v %v", want, err)
			}
			want.Raw = nil
			want.Summary = ""
			want.LinkType, want.HasLinkType = uint16(tc.link), true
			var file Offline
			if err := file.add(nil, data, nil, ci, iface, 0, &captureHeader{}); err != nil {
				t.Fatal(err)
			}
			if got := file.Metadata(0); !reflect.DeepEqual(got, want) || file.recordAt(0).signals != observeSignals(raw) {
				t.Fatalf("indexed %+v want %+v", got, want)
			}
			if shortEthernet(tc.link, len(data)) != tc.short {
				t.Fatal("wrong decoder selection")
			}
		})
	}
}

// TestOfflineTimestampBlock checks half-open block bounds and missing timestamps independently of file order.
func TestOfflineTimestampBlock(t *testing.T) {
	t.Parallel()
	base := time.Unix(1700000000, 0).UTC()
	end := base.Add(time.Minute)
	file := Offline{blocks: []recordBlock{
		{summary: Summary{First: base, Last: end, Missing: 1}},
		{summary: Summary{First: base, Last: end}},
		{summary: Summary{Missing: recordsPerBlock}},
	}, records: []record{{}}}
	full := TimedBlock{Start: recordsPerBlock, End: 2 * recordsPerBlock, Earliest: base, Latest: end}
	mixed := TimedBlock{Start: 0, End: recordsPerBlock, Earliest: base, Latest: end}
	for _, tc := range []struct {
		name  string
		index int
		want  TimedBlock
		ok    bool
	}{
		{"partial clock", recordsPerBlock - 1, mixed, true},
		{"start", recordsPerBlock, full, true},
		{"last", 2*recordsPerBlock - 1, full, true},
		{"untimed", 2 * recordsPerBlock, TimedBlock{Start: 2 * recordsPerBlock, End: 3 * recordsPerBlock, Untimed: true}, true},
		{"tail", 3 * recordsPerBlock, TimedBlock{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			block, ok := file.TimestampBlock(tc.index)
			if ok != tc.ok || block != tc.want {
				t.Fatalf("block %+v available %t", block, ok)
			}
		})
	}
}

// TestOfflinePacketBounds keeps invalid detail requests from disrupting subsequent reads.
func TestOfflinePacketBounds(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"pcap", "pcapng"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "capture")
			const size = 64
			if err := os.WriteFile(path, replacementFixture(t, format, size), 0400); err != nil {
				t.Fatal(err)
			}
			file, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			for _, index := range []int{-1, file.Len(), recordsPerBlock} {
				if p, err := file.Packet(index); !errors.Is(err, os.ErrInvalid) || !reflect.DeepEqual(p, store.Packet{}) {
					t.Fatalf("index %d returned %+v, %v", index, p, err)
				}
			}
			for index := range file.Len() {
				p, err := file.Packet(index)
				if err != nil || !bytes.Equal(p.Raw, bytes.Repeat([]byte{byte(index)}, size)) {
					t.Fatalf("index %d after rejection: %v, %x", index, err, p.Raw)
				}
			}
		})
	}
}

// TestOfflineEmptyPacket rejects a missing frame before accessing a backing file.
func TestOfflineEmptyPacket(t *testing.T) {
	t.Parallel()
	var empty Offline
	if _, err := empty.Packet(0); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("empty capture returned %v", err)
	}
}

// TestOfflineDirectoryPath never treats an explicit directory as its same-named child.
func TestOfflineDirectoryPath(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"pcap", "pcapng"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, filepath.Base(dir))
			if err := os.WriteFile(path, replacementFixture(t, format, 64), 0600); err != nil {
				t.Fatal(err)
			}
			parent := dir + string(filepath.Separator)
			if f, err := OpenOffline(parent); f != nil || !errors.Is(err, os.ErrInvalid) {
				if f != nil {
					testsupport.Cleanup(t, f.Close)
				}
				t.Fatalf("directory selected a child or returned the wrong error: %v", err)
			}
			f, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, f.Close)
			checkOfflineExport(t, f, []int{0, 1})
		})
	}
}

// TestOfflineVerificationSpace requires one buffer for the largest read, bounded even for large options.
func TestOfflineVerificationSpace(t *testing.T) {
	t.Parallel()
	const (
		classic  = 24
		standard = 64
	)
	for _, tc := range []struct {
		name                          string
		header, section, suffix, want int
	}{
		{"inline only", 0, 0, 0, 0},
		{"classic", classic, 0, 0, classic},
		{"interface", standard, 28, 4, standard},
		{"larger interface", standard + 1, standard, 0, standard + 1},
		{"larger section", 56, 68, 0, 68},
		{"larger suffix", standard, standard, 100, 100},
		{"multi-block option", standard, 28, headerChunkSize + 1, headerChunkSize},
		{"multi-block header", headerChunkSize + 1, 28, 1, headerChunkSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := bytes.Repeat([]byte{42}, max(tc.header, tc.section, tc.suffix))
			path := filepath.Join(t.TempDir(), "headers")
			if err := os.WriteFile(path, data, 0400); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			var h *captureHeader
			for _, n := range []int{tc.section, tc.header} {
				if n > 0 {
					h = indexHeader(0, data[:n], h)
				}
			}
			scratch := h.verificationBuffer(int64(tc.suffix))
			if len(scratch) != tc.want || cap(scratch) != tc.want {
				t.Fatalf("verification storage %d/%d, want %d", len(scratch), cap(scratch), tc.want)
			}
			for range 2 {
				if err := scratch.verifyBytes(file, nil, 0, int64(tc.suffix), sha256.Sum256(data[:tc.suffix])); err != nil {
					t.Fatal(err)
				}
				if err := h.verify(file, scratch); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// TestOfflineSectionLabels separates each interface identity from the immutable fallback text.
func TestOfflineSectionLabels(t *testing.T) {
	t.Parallel()
	cases := []struct {
		number     int
		name, want string
	}{
		{1, "", "interface-1"},
		{1, "", "interface-1"},
		{1, "radio", "radio"},
		{0, "", "interface-0"},
		{2, "", "interface-2"},
		{2, "\xff", "interface-2"},
		{1, "edge\x00tail", "edge"},
		{1, "", "interface-1"},
		{1, "\x00", "interface-1"},
	}
	var data bytes.Buffer
	for _, tc := range cases {
		iface := pcapgo.DefaultNgInterface
		iface.Name = tc.name
		w, err := pcapgo.NewNgWriterInterface(&data, iface, pcapgo.DefaultNgWriterOptions)
		if err != nil {
			t.Fatal(err)
		}
		for range tc.number {
			if _, err := w.AddInterface(iface); err != nil {
				t.Fatal(err)
			}
		}
		ci := gopacket.CaptureInfo{Timestamp: time.Unix(1, 0), InterfaceIndex: tc.number, Length: 1, CaptureLength: 1}
		if err := w.WritePacket(ci, []byte{42}); err != nil {
			t.Fatal(err)
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "sections.pcapng")
	if err := os.WriteFile(path, data.Bytes(), 0o400); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	if file.Len() != len(cases) {
		t.Fatalf("read %d sections, want %d", file.Len(), len(cases))
	}
	indices := make([]int, len(cases))
	for i, tc := range cases {
		indices[i] = i
		got := file.Metadata(i)
		if got.Iface != tc.want {
			t.Fatalf("section %d label %q, want %q", i, got.Iface, tc.want)
		}
		if i == 0 {
			continue
		}
		prev := file.Metadata(i - 1)
		if got.SectionOffset <= prev.SectionOffset || got.InterfaceOffset <= prev.InterfaceOffset {
			t.Fatalf("reused a header at section %d", i)
		}
		if prev.Iface == got.Iface && reflect.ValueOf(prev.Iface).Pointer() != reflect.ValueOf(got.Iface).Pointer() {
			t.Errorf("section %d retained a duplicate fallback label", i)
		}
	}
	checkOfflineExport(t, file, indices)
}
