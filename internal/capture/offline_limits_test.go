package capture

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// limitSection writes two IDBs and one packet using the section's own byte order.
func limitSection(order binary.AppendByteOrder, kind, snap uint32, extra bool) []byte {
	const (
		firstSnap = 1
		ethernet  = 1
		wire      = 100
		captured  = 4
	)
	var data []byte
	block := func(blockType uint32, words ...uint32) {
		size := testsupport.Uint32(len(words)*4 + 12)
		data = order.AppendUint32(data, blockType)
		data = order.AppendUint32(data, size)
		for _, word := range words {
			data = order.AppendUint32(data, word)
		}
		data = order.AppendUint32(data, size)
	}
	// The first half of these fields is a uint16 followed by a zero uint16.
	firstHalf := func(value uint16) uint32 {
		if order == binary.BigEndian {
			return uint32(value) << 16
		}
		return uint32(value)
	}
	block(sectionType, byteOrderMagic, firstHalf(1), ^uint32(0), ^uint32(0))
	block(interfaceBlock, firstHalf(ethernet), firstSnap)
	block(interfaceBlock, firstHalf(ethernet), snap)
	const payload = 0xabababab
	switch kind {
	case simpleBlock:
		if extra {
			block(simpleBlock, wire, payload, payload)
		} else {
			block(simpleBlock, wire, payload)
		}
	case legacyBlock:
		block(legacyBlock, firstHalf(1), 0, 1, captured, wire, payload)
	case enhancedBlock:
		block(enhancedBlock, 1, 0, 1, captured, wire, payload)
	}
	return data
}

// TestOfflineInterfaceLimits rejects bad second sections without publishing a partial index.
func TestOfflineInterfaceLimits(t *testing.T) {
	t.Parallel()
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name       string
			kind, snap uint32
			extra      bool
			want       string
		}{
			{"enhanced exact", enhancedBlock, 4, false, ""},
			{"legacy unlimited", legacyBlock, 0, false, ""},
			{"enhanced excess", enhancedBlock, 3, false, "exceeds declared snapshot length"},
			{"legacy excess", legacyBlock, 3, false, "exceeds declared snapshot length"},
			{"simple three padding bytes", simpleBlock, 4, false, ""},
			{"simple excess word", simpleBlock, 4, true, "excess simple packet data"},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				data := limitSection(binary.LittleEndian, enhancedBlock, 64, false)
				data = append(data, limitSection(order, tc.kind, tc.snap, tc.extra)...)
				path := filepath.Join(t.TempDir(), "input.pcapng")
				if err := os.WriteFile(path, data, 0400); err != nil {
					t.Fatal(err)
				}
				file, err := OpenOffline(path)
				if file != nil {
					defer testsupport.Cleanup(t, file.Close)
				}
				if tc.want != "" {
					if file != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("expected rejection %q, got %v", tc.want, err)
					}
					return
				}
				if err != nil || file.Len() != 2 {
					t.Fatalf("expected both sections: %v", err)
				}
				if tc.kind == simpleBlock && file.CapturedLength(1) != 1 {
					t.Fatal("simple packet includes padding")
				}
				checkOfflineExport(t, file, []int{0, 1})
			})
		}
	}
}

// simpleSection changes the first interface limit and the original length of a one-word packet.
// The second interface deliberately permits exactly one word, even if the first does not.
func simpleSection(order interface {
	binary.ByteOrder
	binary.AppendByteOrder
}, snap, wire uint32) []byte {
	const sectionSize, snapOffset = 28, 12
	const packetSize, originalOffset = 20, 8
	data := limitSection(order, simpleBlock, 4, false)
	order.PutUint32(data[sectionSize+snapOffset:], snap)
	order.PutUint32(data[len(data)-packetSize+originalOffset:], wire)
	return data
}

// TestOfflineSimpleLengths rejects a short body even when both block length fields agree.
func TestOfflineSimpleLengths(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name       string
			snap, wire uint32
			want       int
		}{
			{"unlimited exact", 0, 4, 4},
			{"wire with three padding bytes", 100, 1, 1},
			{"limit with two padding bytes", 2, 100, 2},
			{"unlimited with one padding byte", 0, 3, 3},
			{"limit at block end", 4, 100, 4},
			{"original over block budget", 4, maxRecordSize + 1, 4},
			{"largest wire length with three padding bytes", 1, ^uint32(0), 1},
			{"short without limit", 0, 5, 0},
			{"short below limit", 6, 5, 0},
			{"short at limit", 5, 5, 0},
			{"short above limit", 5, 100, 0},
		} {
			t.Run(fmt.Sprintf("%v/%s", order, tc.name), func(t *testing.T) {
				t.Parallel()
				data := limitSection(binary.LittleEndian, enhancedBlock, 4, false)
				data = append(data, simpleSection(order, tc.snap, tc.wire)...)
				path := filepath.Join(t.TempDir(), "simple.pcapng")
				if err := os.WriteFile(path, data, 0400); err != nil {
					t.Fatal(err)
				}
				file, err := OpenOffline(path)
				if file != nil {
					defer testsupport.Cleanup(t, file.Close)
				}
				if tc.want == 0 {
					if file != nil || err == nil || !strings.Contains(err.Error(), "index record 2: short simple packet data") {
						t.Fatalf("expected short simple packet rejection, got %v", err)
					}
					return
				}
				if err != nil || file.Len() != 2 {
					t.Fatalf("missing valid simple packet: %v", err)
				}
				frame, err := file.Packet(1)
				if err != nil || frame.HasTime() || frame.SnapLength != tc.snap || int64(frame.Length) != int64(tc.wire) || !bytes.Equal(frame.Raw, bytes.Repeat([]byte{0xab}, tc.want)) {
					t.Fatalf("wrong simple packet %+v: %v", frame, err)
				}
				checkOfflineExport(t, file, []int{0, 1})
			})
		}
	}
}

// TestSimpleLength isolates interface zero and the unlimited snapshot rule from the decoder.
func TestSimpleLength(t *testing.T) {
	t.Parallel()
	const largest = ^uint32(0)
	for _, tc := range []struct {
		name       string
		wire       uint32
		interfaces []ngInterfaceRef
		want       uint32
	}{
		{"missing interface cannot shorten the packet", largest, nil, largest},
		{"unlimited first ignores later limit", largest, []ngInterfaceRef{{}, {snapLength: 4}}, largest},
		{"first limit caps the original", largest, []ngInterfaceRef{{snapLength: 3}, {snapLength: 2}}, 3},
		{"wire shorter than snapshot", 1, []ngInterfaceRef{{snapLength: 7}}, 1},
		{"wire at snapshot", 4, []ngInterfaceRef{{snapLength: 4}}, 4},
		{"zero wire", 0, []ngInterfaceRef{{snapLength: 1}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := ngBlocks{order: binary.LittleEndian, interfaces: tc.interfaces}
			const originalOffset = 8
			header := binary.LittleEndian.AppendUint32(make([]byte, originalOffset), tc.wire)
			if got := b.simpleLength(header); got != tc.want {
				t.Fatalf("simple length %d, want %d", got, tc.want)
			}
		})
	}
}

// TestLargeSimpleFraming checks the first interface's limit before allocating a large untimed block.
func TestLargeSimpleFraming(t *testing.T) {
	t.Parallel()
	const maximum, framing, prefix = 16 << 20, 16, 28
	const full = maximum + framing
	const originalOffset = 8
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.BigEndian, binary.LittleEndian} {
		for _, tc := range []struct {
			name             string
			size, wire, snap uint32
			want             bool
		}{
			{"first larger block", maximum + 4, maximum + 4 - framing, 0, true},
			{"whole frame", full, maximum, 0, true},
			{"limited frame", full, ^uint32(0), maximum, true},
			{"wire shorter than limit", full, maximum - 1, maximum + 4, true},
			{"three padding bytes", full, maximum, maximum - 3, true},
			{"extra word", full, maximum, maximum - 4, false},
			{"one byte over", full, maximum + 1, 0, false},
			{"one word over", full + 4, maximum + 4, 0, false},
			{"maximum field", full, ^uint32(0), 0, false},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				const fixturePacket = 20
				data := simpleSection(order, tc.snap, tc.wire)
				header := make([]byte, prefix)
				order.PutUint32(header, simpleBlock)
				order.PutUint32(header[4:], tc.size)
				order.PutUint32(header[originalOffset:], tc.wire)
				data = append(data[:len(data)-fixturePacket], header...)
				b := ngBlocks{order: order, input: bufio.NewReader(bytes.NewReader(data))}
				const sectionAndInterfaces = 3
				for range sectionAndInterfaces {
					if _, err := b.Read(make([]byte, prefix)); err != nil {
						t.Fatal(err)
					}
				}
				if got := b.plainPacket(tc.size); got != tc.want {
					t.Fatalf("simple framing = %t, want %t", got, tc.want)
				}
				if !tc.want {
					before := cap(b.block)
					if _, err := b.Read(make([]byte, 1)); err == nil || !strings.Contains(err.Error(), "invalid pcapng block size") || cap(b.block) != before {
						t.Fatalf("bad framing grew block from %d to %d: %v", before, cap(b.block), err)
					}
				}
			})
		}
	}
}

// TestOfflineSimpleWireRecovery verifies that original lengths remain bound to their short captured prefixes.
func TestOfflineSimpleWireRecovery(t *testing.T) {
	t.Parallel()
	const frames = 4096
	const snapshot = 3
	const wire = ^uint32(0)
	const simpleSize = 20
	const originalOffset = 8
	section := simpleSection(binary.BigEndian, snapshot, wire)
	packet := section[len(section)-simpleSize:]
	data := append(section, bytes.Repeat(packet, frames-1)...)
	path := filepath.Join(t.TempDir(), "limited.pcapng")
	dir := t.TempDir()
	output := filepath.Join(dir, "selected.pcapng")
	stamp := time.Unix(1700000000, 0)
	write := func(length uint32) func() {
		return func() {
			binary.BigEndian.PutUint32(data[len(data)-simpleSize+originalOffset:], length)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
	}
	restore := write(wire)
	restore()
	source, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, source.Close)
	matches := make([]int, frames)
	for i := range matches {
		matches[i] = i
	}
	expected := TrafficTotals{Frames: frames, Truncated: frames, Wire: int64(wire) * frames, Captured: snapshot * frames}
	if source.Len() != frames || source.Summary(matches).Total != expected {
		t.Fatal("truncated lengths changed in summary")
	}
	run := chaos.Builder{
		Name:   "original length changed after indexing",
		Faults: []chaos.Fault{{Inject: write(wire - 1), Remediate: restore}},
		During: []func(*testing.T){func(t *testing.T) {
			if p, err := source.Packet(frames - 1); !errors.Is(err, errCaptureChanged) || p.Raw != nil {
				t.Fatalf("changed frame returned %d bytes: %v", len(p.Raw), err)
			}
			if _, err := export.WriteSelection(output, source, matches); !errors.Is(err, errCaptureChanged) {
				t.Fatalf("wrong export error: %v", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatalf("partial export %v: %v", files, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			checkOfflineExport(t, source, matches)
		}},
	}
	run.Build()(t)
}

// TestOfflineInterfaceRecovery rejects a damaged tail and reopens every section after restoration.
func TestOfflineInterfaceRecovery(t *testing.T) {
	t.Parallel()
	const sections = 10000
	path := filepath.Join(t.TempDir(), "sections.pcapng")
	section := limitSection(binary.LittleEndian, enhancedBlock, 4, false)
	const received, counterSize = 4, 8
	section = append(section, statisticsFixture(binary.LittleEndian, received, counterSize, counterSize)...)
	prefix := bytes.Repeat(section, sections-1)
	write := func(extra, truncate bool) func() {
		return func() {
			tail := limitSection(binary.BigEndian, simpleBlock, 4, extra)
			const lengthOffset, headerSize = 16, 28
			binary.BigEndian.PutUint64(tail[lengthOffset:], testsupport.Count(len(tail)-headerSize))
			if truncate {
				tail = tail[:headerSize]
			}
			if err := os.WriteFile(path, append(prefix, tail...), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	restore := write(false, false)
	restore()
	openAll := func(t *testing.T) {
		t.Helper()
		start := time.Now()
		file, err := OpenOffline(path)
		if err != nil {
			t.Fatal(err)
		}
		defer testsupport.Cleanup(t, file.Close)
		if file.Len() != sections || file.CapturedLength(sections-1) != 1 {
			t.Fatalf("unexpected index of %d records", file.Len())
		}
		for i := range file.Len() {
			frame, err := file.Packet(i)
			if err != nil || len(frame.Raw) != file.CapturedLength(i) || len(frame.Raw) != int(frame.SnapLength) {
				t.Fatalf("section %d: %v", i, err)
			}
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatal(elapsed)
		}
	}
	openAll(t)
	for _, fault := range []struct {
		name, want string
		inject     func()
	}{
		{"oversized final simple packet", "excess simple packet data", write(true, false)},
		{"short final simple packet", "short simple packet data", func() {
			tail := simpleSection(binary.BigEndian, 5, 100)
			if err := os.WriteFile(path, append(prefix, tail...), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"missing final section body", "section length", write(false, true)},
	} {
		run := chaos.Builder{Name: fault.name, Faults: []chaos.Fault{{
			Inject: fault.inject, Remediate: restore,
		}}, During: []func(*testing.T){func(t *testing.T) {
			file, err := OpenOffline(path)
			if file != nil {
				testsupport.Cleanup(t, file.Close)
				t.Fatal("partial index exposed")
			}
			if err == nil || !strings.Contains(err.Error(), fault.want) {
				t.Fatalf("unexpected validation error: %v", err)
			}
		}}, After: []func(*testing.T){openAll}}.Build()
		run(t)
	}
}

// TestOfflinePacketOptions keeps a final packet option from consuming the block trailer.
func TestOfflinePacketOptions(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		for _, kind := range []uint32{enhancedBlock, legacyBlock} {
			for _, tc := range []struct {
				name   string
				length uint16
				valid  bool
			}{
				{"one byte padded", 1, true}, {"exact fit", 4, true},
				{"past boundary", 5, false}, {"includes trailer", 8, false},
			} {
				t.Run(fmt.Sprintf("%v/block-%d/%s", order, kind, tc.name), func(t *testing.T) {
					t.Parallel()
					const comment, packetSize, optionSize = 1, 36, 8
					tail := limitSection(order, kind, 4, false)
					packet := tail[len(tail)-packetSize:]
					order.PutUint32(packet[4:], packetSize+optionSize)
					tail = order.AppendUint16(tail[:len(tail)-trailerSize], comment)
					tail = order.AppendUint16(tail, tc.length)
					tail = append(tail, 'a', 0, 0, 0)
					tail = order.AppendUint32(tail, packetSize+optionSize)
					path := filepath.Join(t.TempDir(), "options.pcapng")
					prefix := limitSection(binary.LittleEndian, enhancedBlock, 4, false)
					if err := os.WriteFile(path, append(prefix, tail...), 0600); err != nil {
						t.Fatal(err)
					}
					file, err := OpenOffline(path)
					if file != nil {
						defer testsupport.Cleanup(t, file.Close)
					}
					if !tc.valid {
						if err == nil || file != nil {
							t.Fatal("published index with option extending into trailer")
						}
						return
					}
					if err != nil || file.Len() != 2 {
						t.Fatalf("missing valid packet: %v", err)
					}
					checkOfflineExport(t, file, []int{0, 1})
				})
			}
		}
	}
}

// TestOfflineOptionAlignment checks consecutive options following an unaligned frame.
func TestOfflineOptionAlignment(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		endLength uint16
		valid     bool
	}{
		{"zero length terminator", 0, true},
		{"nonempty terminator", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			order := binary.LittleEndian
			const captured = 1
			block := make([]byte, packetPrefix)
			order.PutUint32(block[capturedOffset:], captured)
			block = append(block, 1, 0, 0, 0)
			block = append(block, 1, 0, 2, 0, 'o', 'k', 0, 0)
			block = order.AppendUint16(block, 0)
			block = order.AppendUint16(block, tc.endLength)
			block = order.AppendUint32(block, testsupport.Uint32(len(block)+trailerSize))
			b := ngBlocks{block: block, order: order}
			err := b.validatePacketOptions()
			if (err == nil) != tc.valid || err != nil && !strings.Contains(err.Error(), "invalid pcapng option terminator") {
				t.Fatalf("valid %t: %v", tc.valid, err)
			}
		})
	}
}

// TestOfflineMetadataOptions checks final section and interface comments against their own trailer.
func TestOfflineMetadataOptions(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name         string
			offset, size int
		}{
			{"section", 0, 28},
			{"interface", 28, 20},
		} {
			t.Run(fmt.Sprintf("%v/%s", order, tc.name), func(t *testing.T) {
				t.Parallel()
				const comment, optionSize = 1, 8
				path := filepath.Join(t.TempDir(), "metadata.pcapng")
				prefix := limitSection(order, enhancedBlock, 4, false)
				block := bytes.Clone(prefix[tc.offset : tc.offset+tc.size-trailerSize])
				size := testsupport.Uint32(tc.size + optionSize)
				order.PutUint32(block[4:], size)
				write := func(code, length uint16) func() {
					return func() {
						tail := order.AppendUint16(block, code)
						tail = order.AppendUint16(tail, length)
						tail = append(tail, 'a', 'b', 'c', 0)
						tail = order.AppendUint32(tail, size)
						if err := os.WriteFile(path, append(prefix, tail...), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				restore := write(comment, 3)
				restore()
				check := func(t *testing.T) {
					file, err := OpenOffline(path)
					if err != nil {
						t.Fatal(err)
					}
					defer testsupport.Cleanup(t, file.Close)
					if file.Len() != 1 {
						t.Fatalf("expected one packet, got %d", file.Len())
					}
					checkOfflineExport(t, file, []int{0})
				}
				check(t)
				for _, fault := range []struct {
					name         string
					code, length uint16
				}{
					{"comment includes trailer", comment, 8},
					{"bytes after terminator", 0, 0},
					{"nonempty terminator", 0, 4},
					{"short copyable text enterprise number", 2988, 3},
					{"short copyable binary enterprise number", 2989, 3},
					{"short local text enterprise number", 19372, 3},
					{"short local binary enterprise number", 19373, 3},
				} {
					run := chaos.Builder{Name: fault.name, Faults: []chaos.Fault{{
						Inject: write(fault.code, fault.length), Remediate: restore,
					}}, During: []func(*testing.T){func(t *testing.T) {
						file, err := OpenOffline(path)
						if file != nil {
							testsupport.Cleanup(t, file.Close)
							t.Fatal("published an index despite malformed metadata options")
						}
						if err == nil {
							t.Fatal("missing option error")
						}
					}}, After: []func(*testing.T){check}}.Build()
					run(t)
				}
			})
		}
	}
}

// TestOfflineCustomOptions distinguishes enterprise numbers from option padding and opaque extensions.
func TestOfflineCustomOptions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		code   uint16
		custom bool
	}{
		{"copyable text", 2988, true}, {"copyable binary", 2989, true},
		{"local text", 19372, true}, {"local binary", 19373, true},
		{"opaque", 65535, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			order := binary.BigEndian
			blocks := ngBlocks{order: order}
			for _, width := range []uint16{0, 1, 2, 3, 4, 5} {
				opt := order.AppendUint16(nil, tc.code)
				opt = order.AppendUint16(opt, width)
				opt = append(opt, make([]byte, paddedSize(int(width)))...)
				_, err := blocks.validateOptions(opt, enhancedBlock)
				if (err != nil) != (tc.custom && width < 4) {
					t.Errorf("code %d width %d: %v", tc.code, width, err)
				}
			}
		})
	}
}

// checkMetadataRecovery requires a precise rejection and a complete, exportable index after repair.
func checkMetadataRecovery(t *testing.T, name, diagnostic string, corrupt, repaired []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.pcapng")
	write := func(data []byte) func() {
		return func() {
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := chaos.Builder{
		Name:   name,
		Faults: []chaos.Fault{{Inject: write(corrupt), Remediate: write(repaired)}},
		During: []func(*testing.T){func(t *testing.T) {
			f, err := OpenOffline(path)
			if f != nil {
				testsupport.Cleanup(t, f.Close)
				t.Error("published partial index")
			}
			if err == nil || !strings.Contains(err.Error(), diagnostic) {
				t.Errorf("unexpected diagnostic: %v, want %q", err, diagnostic)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			f, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, f.Close)
			if f.Len() != 2 {
				t.Fatal(f.Len())
			}
			checkOfflineExport(t, f, []int{0, 1})
		}},
	}.Build()
	run(t)
}

// opaqueBlock wraps synthetic marker bytes in a PCAPNG Decryption Secrets Block.
func opaqueBlock(order binary.AppendByteOrder, body []byte) []byte {
	const kind, framing = 10, 12
	size := testsupport.Uint32(framing + len(body))
	block := order.AppendUint32(nil, kind)
	block = order.AppendUint32(block, size)
	block = append(block, body...)
	return order.AppendUint32(block, size)
}

// TestOfflineSecretsFraming keeps opaque data out of the decoder and counts it in the section extent.
func TestOfflineSecretsFraming(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			const (
				header        = 28
				sectionLength = 16
				opaque        = 0xdddddddd
				comment       = 1
				repeats       = 4096
			)
			section := limitSection(order, enhancedBlock, 4, false)
			blocks := opaqueBlock(order, order.AppendUint32(order.AppendUint32(nil, opaque), 0))
			for width := range uint32(5) {
				body := order.AppendUint32(nil, opaque)
				body = order.AppendUint32(body, width)
				if width != 0 {
					body = order.AppendUint32(body, opaque)
				}
				for range 2 {
					body = order.AppendUint16(body, comment)
					body = order.AppendUint16(body, 0)
				}
				body = order.AppendUint32(body, 0)
				blocks = append(blocks, opaqueBlock(order, body)...)
			}
			blocks = bytes.Repeat(blocks, repeats)
			order.PutUint64(section[sectionLength:], testsupport.Count(len(section)-header+len(blocks)))
			input := bytes.Join([][]byte{section[:header], blocks, section[header:]}, nil)
			stream := ngBlocks{input: bufio.NewReader(bytes.NewReader(input))}
			got, err := io.ReadAll(&stream)
			if err != nil || !bytes.Equal(got, section) {
				t.Fatalf("decoder received %d bytes, want only %d: %v", len(got), len(section), err)
			}
			if err := stream.checkSectionLength(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestOfflineSecretsBlocks rejects malformed opaque blocks between valid packets and recovers after repair.
func TestOfflineSecretsBlocks(t *testing.T) {
	t.Parallel()
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		const marker = 0xdddddddd
		block := func(words ...uint32) []byte {
			var body []byte
			for _, word := range words {
				body = order.AppendUint32(body, word)
			}
			return opaqueBlock(order, body)
		}
		const short = "incomplete pcapng secrets header"
		const overrun = "pcapng secrets data exceeds block"
		section := limitSection(order, enhancedBlock, 4, false)
		capture := func(extra []byte) []byte {
			return bytes.Join([][]byte{section, extra, section}, nil)
		}
		valid := block(marker, 4, marker)
		repaired := capture(valid)
		t.Run(order.String()+"/truncated trailer", func(t *testing.T) {
			t.Parallel()
			partial := bytes.Join([][]byte{section, valid[:len(valid)-1]}, nil)
			checkMetadataRecovery(t, "truncated trailer", "index record 2: incomplete pcapng block", partial, repaired)
		})
		for _, tc := range []struct {
			name string
			data []byte
			want string
		}{
			{"no fields", block(), short},
			{"missing count", block(marker), short},
			{"missing data", block(marker, 1), overrun},
			{"trailer is not data", block(marker, 5, marker), overrun},
			{"unsigned count", block(marker, ^uint32(0)), overrun},
			{"empty body then bad option", block(marker, 0, marker), "pcapng option exceeds block"},
			{"bad option after padding", block(marker, 1, marker, marker), "pcapng option exceeds block"},
			{"data after terminator", block(marker, 4, marker, 0, marker), "invalid pcapng option terminator"},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				checkMetadataRecovery(t, tc.name, "index record 2: "+tc.want, capture(tc.data), repaired)
			})
		}
	}
}

// TestOfflineCustomBlocks rejects a trailer masquerading as a vendor ID between valid packets.
func TestOfflineCustomBlocks(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name string
			code uint32
		}{{"copyable", 0x00000bad}, {"local", 0x40000bad}} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				section := limitSection(order, enhancedBlock, 4, false)
				block := func(code uint32, body ...uint32) []byte {
					const framing, word = 12, 4
					size := testsupport.Uint32(framing + word*len(body))
					data := order.AppendUint32(nil, code)
					data = order.AppendUint32(data, size)
					for _, field := range body {
						data = order.AppendUint32(data, field)
					}
					return order.AppendUint32(data, size)
				}
				const exampleEnterprise, unknown = 32473, 0xabba1234
				capture := func(custom []byte) []byte {
					return bytes.Join([][]byte{section, block(unknown), custom, block(tc.code, exampleEnterprise, 1), section}, nil)
				}
				checkMetadataRecovery(t, tc.name, "index record 2: missing pcapng custom block enterprise number",
					capture(block(tc.code)), capture(block(tc.code, exampleEnterprise)))
			})
		}
	}
}

// TestOfflineWholeSeconds distinguishes an explicit decimal zero from the omitted default across sections.
func TestOfflineWholeSeconds(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		for _, kind := range []uint32{enhancedBlock, legacyBlock} {
			t.Run(fmt.Sprintf("%v/block-%d", order, kind), func(t *testing.T) {
				t.Parallel()
				const secondInterface = 48
				const optionOffset = secondInterface + 16
				const optionSize = 8
				const resolution = 9
				const interfaceSize = 20
				path := filepath.Join(t.TempDir(), "seconds.pcapng")
				original := limitSection(order, kind, 4, false)
				section := func(length uint16, value byte) []byte {
					block := bytes.Clone(original[:optionOffset])
					order.PutUint32(block[secondInterface+4:], interfaceSize+optionSize)
					block = order.AppendUint16(block, resolution)
					block = order.AppendUint16(block, length)
					block = append(block, value, 0, 0, 0)
					block = order.AppendUint32(block, interfaceSize+optionSize)
					return append(block, original[secondInterface+interfaceSize:]...)
				}
				// Both packet formats store the timestamp as high and low 32-bit words.
				timed := func(clock byte, high, low uint32) []byte {
					data := section(1, clock)
					const stamp = secondInterface + interfaceSize + optionSize + 12
					order.PutUint32(data[stamp:], high)
					order.PutUint32(data[stamp+4:], low)
					return data
				}
				withOffset := func(clock byte, ticks uint32, width uint16, seconds uint64) []byte {
					const offsetCode = 14
					const optionHeader = 4
					const trailer = secondInterface + interfaceSize + optionSize - trailerSize
					data := timed(clock, 0, ticks)
					block := bytes.Clone(data[:trailer])
					block = order.AppendUint16(block, offsetCode)
					block = order.AppendUint16(block, width)
					value := order.AppendUint64(nil, seconds)
					value = append(value, 0, 0, 0, 0)
					block = append(block, value[:paddedSize(int(width))]...)
					size := uint32(interfaceSize + optionSize + optionHeader + ((width + 3) &^ 3))
					order.PutUint32(block[secondInterface+4:], size)
					block = order.AppendUint32(block, size)
					return append(block, data[trailer+trailerSize:]...)
				}
				duplicate := func(code uint16) []byte {
					const offsetCode = 14
					const offsetBytes = 12
					const trailer = secondInterface + interfaceSize + optionSize + offsetBytes - trailerSize
					data := withOffset(6, 1, 8, 1)
					block := order.AppendUint16(bytes.Clone(data[:trailer]), code)
					if code == offsetCode {
						block = order.AppendUint16(block, 8)
						block = order.AppendUint64(block, 2)
					} else {
						block = order.AppendUint16(block, 1)
						block = append(block, 9, 0, 0, 0)
					}
					size := testsupport.Uint32(len(block) - secondInterface + trailerSize)
					order.PutUint32(block[secondInterface+4:], size)
					block = order.AppendUint32(block, size)
					return append(block, data[trailer+trailerSize:]...)
				}
				const negativeSecond = ^uint64(0)
				const maxSeconds = negativeSecond >> 1
				valid := append(bytes.Clone(original), section(1, 0)...)
				valid = append(valid, section(1, 9)...)
				valid = append(valid, timed(0x8a, 0, 1536)...)
				valid = append(valid, timed(0xa0, 1, 1<<31)...)
				valid = append(valid, timed(20, ^uint32(0), ^uint32(0))...)
				valid = append(valid, withOffset(6, 1500000, 8, negativeSecond)...)
				valid = append(valid, withOffset(9, 1, 8, 1)...)
				valid = append(valid, withOffset(9, 42, 8, negativeSecond)...)
				const futureSeconds = 20000000000
				valid = append(valid, withOffset(9, 43, 8, futureSeconds)...)
				// Alternate interfaces in a single section to catch clock state leaking between IDs.
				both := timed(0xc0, 1<<31, 0)
				const firstSnap = secondInterface - 8
				order.PutUint32(both[firstSnap:], 4)
				first := bytes.Clone(original[secondInterface+interfaceSize:])
				order.PutUint32(first[8:], 0)
				valid = append(valid, both...)
				valid = append(valid, first...)
				valid = append(valid, both[secondInterface+interfaceSize+optionSize:]...)
				valid = append(valid, timed(0xff, ^uint32(0), ^uint32(0))...)
				valid = append(valid, withOffset(127, 1, 8, 2)...)
				valid = append(valid, original...)
				write := func(data []byte) func() {
					return func() {
						if err := os.WriteFile(path, data, 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				check := func(t *testing.T) {
					file, err := OpenOffline(path)
					if err != nil {
						t.Fatal(err)
					}
					defer testsupport.Cleanup(t, file.Close)
					if file.Len() != 16 {
						t.Fatalf("records %d", file.Len())
					}
					for i, want := range []time.Duration{time.Microsecond, time.Second, time.Nanosecond, 1500 * time.Millisecond, 1500 * time.Millisecond, 184467440 * time.Nanosecond, 500 * time.Millisecond, time.Second + time.Nanosecond} {
						p, err := file.Packet(i)
						if err != nil || p.Time.UnixNano() != int64(want) {
							t.Errorf("packet %d got %v err %v want %v after epoch", i, p.Time, err, want)
						}
					}
					for i, want := range []time.Time{time.Unix(-1, 42), time.Unix(futureSeconds, 43), time.Unix(0, 500000000), time.Unix(0, 1000), time.Unix(0, 500000000), time.Unix(0, 0), time.Unix(2, 0), time.Unix(0, 1000)} {
						if got := file.Metadata(8 + i).Time; !got.Equal(want) {
							t.Fatalf("extended time %v want %v", got, want)
						}
						checkOfflineExport(t, file, []int{8 + i})
					}
					checkOfflineExport(t, file, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15})
					if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, valid) {
						t.Fatalf("source changed: %v", err)
					}
				}
				zero := time.Time{}
				write(append(withOffset(9, 0, 8, clockOffsetBits(t, zero.Unix())), original...))()
				fileAtZero, err := OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				only := []int{0}
				report := fileAtZero.Summary(only)
				data, err := json.Marshal(report)
				if err != nil || report.Missing != 0 || bytes.Count(data, []byte("0001-01-01T00:00:00Z")) != 2 {
					t.Errorf("explicit year one became untimed: %s %v", data, err)
				}
				checkOfflineExport(t, fileAtZero, []int{0, 1})
				if err := fileAtZero.Close(); err != nil {
					t.Fatal(err)
				}
				restore := write(valid)
				restore()
				check(t)
				for _, fault := range []struct {
					name string
					data []byte
				}{
					{"duplicate resolution", duplicate(resolution)},
					{"duplicate offset", duplicate(14)},
					{"invalid resolution width", section(2, 0)},
					{"short offset", withOffset(6, 1, 7, 1)},
					{"long offset", withOffset(9, 1, 9, 1)},
					{"microsecond overflow", withOffset(6, 1000000, 8, maxSeconds)},
					{"nanosecond overflow", withOffset(9, 1000000000, 8, maxSeconds)},
					{"wrapped clock", withOffset(9, 1, 8, maxSeconds)},
					{"unrepresentable seconds", timed(0x80, 1<<31, 0)},
				} {
					run := chaos.Builder{Name: fault.name, Faults: []chaos.Fault{{Inject: write(append(bytes.Clone(original), fault.data...)), Remediate: restore}}, During: []func(*testing.T){func(t *testing.T) {
						file, err := OpenOffline(path)
						if file != nil {
							testsupport.Cleanup(t, file.Close)
							t.Fatalf("indexed malformed clock: %s", fault.name)
						}
						if err == nil {
							t.Fatalf("missing clock error: %s", fault.name)
						}
					}}, After: []func(*testing.T){check}}.Build()
					run(t)
				}
				const groups = 10000
				const sections = 3 * groups
				pair := append(timed(0xa0, 1, 1<<31), withOffset(6, 2500000, 8, negativeSecond)...)
				group := append(pair, timed(0xc0, 1<<31, 0)...)
				write(bytes.Repeat(group, groups))()
				start := time.Now()
				file, err := OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, file.Close)
				if file.Len() != sections {
					t.Fatalf("indexed %d sections", file.Len())
				}
				for i := range sections {
					want := time.Unix(1, 500000000)
					if i%3 == 2 {
						want = time.Unix(0, 500000000)
					}
					if got := file.Metadata(i).Time; !got.Equal(want) {
						t.Fatalf("section %d: %v", i, got)
					}
				}
				if elapsed := time.Since(start); elapsed > 10*time.Second {
					t.Fatal(elapsed)
				}

			})
		}
	}
}

// TestOfflineResolutionScope checks that only the interface resolution option changes in memory.
func TestOfflineResolutionScope(t *testing.T) {
	t.Parallel()
	const resolution, comment, offset = 9, 1, 14
	for _, tc := range []struct {
		name              string
		kind              uint32
		code, value, want byte
	}{
		{"explicit seconds", interfaceBlock, resolution, 0, 0x80},
		{"binary seconds", interfaceBlock, resolution, 0x80, 0x80},
		{"binary exponent 63", interfaceBlock, resolution, 0xbf, 0xbf},
		{"binary exponent 64", interfaceBlock, resolution, 0xc0, 9},
		{"decimal exponent 64", interfaceBlock, resolution, 64, 9},
		{"maximum binary exponent", interfaceBlock, resolution, 0xff, 9},
		{"decimal milliseconds", interfaceBlock, resolution, 3, 3},
		{"comment", interfaceBlock, comment, 0, 0},
		{"packet option", enhancedBlock, resolution, 0, 0},
		{"packet option matching offset code", enhancedBlock, offset, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			blocks := ngBlocks{order: binary.LittleEndian}
			data := []byte{tc.code, 0, 1, 0, tc.value, 0, 0, 0}
			want := []byte{tc.code, 0, 1, 0, tc.want, 0, 0, 0}
			if _, err := blocks.validateOptions(data, tc.kind); err != nil || !bytes.Equal(data, want) {
				t.Fatalf("got %x, %v want %x", data, err, want)
			}
		})
	}
}

// TestOfflineClockTerminator prevents bytes beyond the option list from overriding a declared clock.
func TestOfflineClockTerminator(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		tail  []byte
		valid bool
	}{
		{"implicit end", nil, true},
		{"explicit end", []byte{0, 0, 0, 0}, true},
		{"duplicate end", []byte{0, 0, 0, 0, 0, 0, 0, 0}, false},
		{"resolution after end", []byte{0, 0, 0, 0, 9, 0, 1, 0, 6, 0, 0, 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := ngBlocks{order: binary.LittleEndian}
			const binary64 = 0xc0
			options := append([]byte{9, 0, 1, 0, binary64, 0, 0, 0}, tc.tail...)
			clock, err := b.validateOptions(options, interfaceBlock)
			if (err == nil) != tc.valid || tc.valid && clock != binary64 {
				t.Fatalf("clock %d error %v valid %t", clock, err, tc.valid)
			}
		})
	}
}

// TestOfflineSectionLength verifies the declared span before a section change and at EOF.
func TestOfflineSectionLength(t *testing.T) {
	t.Parallel()
	const headerSize, lengthOffset = 28, 16
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		section := limitSection(order, enhancedBlock, 4, false)
		exact := testsupport.Count(len(section) - headerSize)
		const unknown = ^uint64(0)
		for _, tc := range []struct {
			name         string
			length       uint64
			empty, valid bool
		}{
			{"exact", exact, false, true}, {"unspecified", unknown, false, true}, {"empty", 0, true, true},
			{"unexpected blocks", 0, false, false}, {"short", exact - 4, false, false}, {"long", exact + 4, false, false},
			{"unaligned", exact + 1, false, false}, {"negative", unknown - 1, false, false},
		} {
			for _, next := range []bool{false, true} {
				t.Run(fmt.Sprintf("%v/%s/next=%t", order, tc.name, next), func(t *testing.T) {
					t.Parallel()
					prefix := limitSection(binary.BigEndian, enhancedBlock, 4, false)
					body := bytes.Clone(section)
					if tc.empty {
						body = body[:headerSize]
					}
					order.PutUint64(body[lengthOffset:], tc.length)
					data := append(prefix, body...)
					want := 1
					if !tc.empty {
						want++
					}
					if next {
						data = append(data, limitSection(binary.LittleEndian, enhancedBlock, 4, false)...)
						want++
					}
					path := filepath.Join(t.TempDir(), "length.pcapng")
					if err := os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
					file, err := OpenOffline(path)
					if file != nil {
						defer testsupport.Cleanup(t, file.Close)
					}
					if !tc.valid {
						if file != nil || err == nil || !strings.Contains(err.Error(), "section length") {
							t.Fatalf("invalid section length %d returned index=%t error=%v", tc.length, file != nil, err)
						}
						return
					}
					if err != nil || file.Len() != want {
						t.Fatalf("expected %d packets: %v", want, err)
					}
					checkOfflineExport(t, file, []int{want - 1})
				})
			}
		}
	}
}

// TestOfflineSectionBounds rejects inconsistent offsets before unsigned length comparison.
func TestOfflineSectionBounds(t *testing.T) {
	t.Parallel()
	const headerSize = 28
	blocks := ngBlocks{section: &captureHeader{size: headerSize}, block: make([]byte, headerSize-1)}
	if err := blocks.checkSectionLength(); err == nil || !strings.Contains(err.Error(), "before its header") {
		t.Fatalf("inverted section span: %v", err)
	}
}

// TestOfflineRepeatedOptions keeps clock uniqueness local to each interface block.
func TestOfflineRepeatedOptions(t *testing.T) {
	t.Parallel()
	const resolution, offset, comment = 9, 14, 1
	for _, tc := range []struct {
		name   string
		kind   uint32
		code   byte
		reject bool
	}{
		{"duplicate resolution", interfaceBlock, resolution, true},
		{"duplicate offset", interfaceBlock, offset, true},
		{"repeated comments", interfaceBlock, comment, false},
		{"packet resolution code", enhancedBlock, resolution, false},
		{"packet offset code", enhancedBlock, offset, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := ngBlocks{order: binary.LittleEndian}
			option := []byte{tc.code, 0, 1, 0, 6, 0, 0, 0}
			if tc.code == offset {
				option = []byte{offset, 0, 8, 0, 1, 0, 0, 0, 0, 0, 0, 0}
			}
			if _, err := b.validateOptions(append(option, option...), tc.kind); (err != nil) != tc.reject {
				t.Fatalf("reject=%t, got %v", tc.reject, err)
			}
		})
	}
}

// TestOfflineDisplayName checks terminal-safe labels before the first frame is indexed.
func TestOfflineDisplayName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, raw, want string }{
		{"missing", "", "interface-7"},
		{"terminal controls", "a\nb\x1b", "a?b?"},
		{"printable Unicode", "東京", "東京"},
		{"literal replacement character", "en\ufffd", "en\ufffd"},
		{"malformed leading byte", "\xffuplink", "interface-7"},
		{"incomplete before NUL", "en\xe7\x95\x00hidden", "interface-7"},
		{"invalid after NUL", "uplink\x00\xff", "uplink"},
		{"ends at first NUL", "東京\x00hidden\x00more", "東京"},
		{"empty before NUL", "\x00hidden", "interface-7"},
		{"trailing NUL", "port0\x00", "port0"},
		{"control before NUL", "a\nb\x00hidden", "a?b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const index = 7
			blocks := ngBlocks{interfaces: make([]ngInterfaceRef, index+1)}
			got := blocks.displayName(tc.raw, index)
			if got != tc.want {
				t.Fatalf("label %q, want %q", got, tc.want)
			}
			if strings.Contains(tc.raw, "\x00") && reflect.ValueOf(got).Pointer() == reflect.ValueOf(tc.raw).Pointer() {
				t.Fatal("label retained terminated option storage")
			}
		})
	}
}

// TestClassicIndexCapacity exercises the lower bound independently of file parsing.
func TestClassicIndexCapacity(t *testing.T) {
	t.Parallel()
	const maxPayload = 16 << 20
	const header = 16
	const full = maxPayload + header
	for _, tc := range []struct {
		name      string
		remaining int64
		snap      uint32
		want      int64
	}{
		{"file grew during header read", -24, 1, 0},
		{"header only", 0, 64, 0},
		{"partial record", header + 63, 64, 0},
		{"one full record", header + 64, 64, 1},
		{"one full plus partial", 2*(header+64) - 1, 64, 1},
		{"unknown snapshot limit", 2*full - 1, 0, 1},
		{"limit exceeds decoder", 2 * full, ^uint32(0), 2},
		{"large sparse input", 1 << 50, 1, 32768},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := classicIndexCapacity(tc.remaining, tc.snap); got != tc.want {
				t.Fatalf("reserved %d records, want %d", got, tc.want)
			}
		})
	}
}

// TestInitialIndexCapacity guards against reserving an entire untrusted file size.
func TestInitialIndexCapacity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		size, want int64
	}{
		{"short header", 127, 0}, {"one estimate", 128, 1}, {"partial estimate", 1023, 7}, {"large sparse file", 1 << 50, 32768},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := initialIndexCapacity(tc.size); got != tc.want {
				t.Fatalf("reserved %d records, want %d", got, tc.want)
			}
		})
	}
}

// TestOfflinePartialBlock accepts exact boundaries and rejects every incomplete final packet.
func TestOfflinePartialBlock(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		for _, kind := range []uint32{simpleBlock, legacyBlock, enhancedBlock} {
			t.Run(fmt.Sprintf("%v/block-%d", order, kind), func(t *testing.T) {
				t.Parallel()
				const snap = 100
				prefix := limitSection(order, kind, snap, false)
				size := int(order.Uint32(prefix[len(prefix)-trailerSize:]))
				data := append(prefix, prefix[len(prefix)-size:]...)
				path := filepath.Join(t.TempDir(), "capture")
				for n := 0; n <= size; n++ {
					if err := os.WriteFile(path, data[:len(prefix)+n], 0600); err != nil {
						t.Fatal(err)
					}
					file, err := OpenOffline(path)
					if n > 0 && n < size {
						if file != nil {
							testsupport.Cleanup(t, file.Close)
							t.Fatalf("accepted %d/%d bytes of the last packet", n, size)
						}
						if !errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(err.Error(), "index record 2:") {
							t.Fatalf("partial %d/%d: %v", n, size, err)
						}
						continue
					}
					if err != nil {
						t.Fatal(err)
					}
					count := file.Len()
					if err := file.Close(); err != nil || count != 1+n/size {
						t.Fatalf("boundary %d: %d packets, %v", n, count, err)
					}
				}
			})
		}
	}
}

// statisticsFixture constructs one option with independent declared and available lengths.
func statisticsFixture(order binary.AppendByteOrder, code, length uint16, space int) []byte {
	const stats, fixed, optionHeader, iface = 5, 24, 4, 1
	size := testsupport.Uint32(fixed + optionHeader + space)
	block := order.AppendUint32(nil, stats)
	block = order.AppendUint32(block, size)
	block = order.AppendUint32(block, iface)
	block = order.AppendUint64(block, 0)
	block = order.AppendUint16(block, code)
	block = order.AppendUint16(block, length)
	block = append(block, make([]byte, space)...)
	return order.AppendUint32(block, size)
}

// TestOfflineStatistics checks that malformed trailing statistics invalidate the whole index.
func TestOfflineStatistics(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.BigEndian, binary.LittleEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			prefix := limitSection(order, enhancedBlock, 4, false)
			path := filepath.Join(t.TempDir(), "stats.pcapng")
			write := func(code, length uint16, space int) func() {
				return func() {
					block := statisticsFixture(order, code, length, space)
					if err := os.WriteFile(path, append(prefix, block...), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			valid := func(t *testing.T) {
				t.Helper()
				f, err := OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, f.Close)
				if f.Len() != 1 {
					t.Fatal(f.Len())
				}
				if _, err := f.Packet(0); err != nil {
					t.Fatal(err)
				}
			}
			// Unrecognized statistics options may have other widths.
			write(9, 1, 4)()
			valid(t)
			for _, tc := range []struct {
				name         string
				code, length uint16
				space        int
			}{
				{"short start time", 2, 4, 4},
				{"short end time", 3, 7, 8},
				{"wide received count", 4, 9, 12},
				{"short drop count", 5, 1, 4},
				{"short filter count", 6, 4, 4},
				{"short OS drops", 7, 4, 4},
				{"short delivered", 8, 4, 4},
				{"comment exceeds block", 1, 5, 4},
				{"bad terminator", 0, 1, 4},
			} {
				restore := write(tc.code, 8, 8)
				if tc.code < 2 {
					restore = write(1, 3, 4)
				}
				restore()
				valid(t)
				run := chaos.Builder{
					Name:   tc.name,
					Faults: []chaos.Fault{{Inject: write(tc.code, tc.length, tc.space), Remediate: restore}},
					During: []func(*testing.T){func(t *testing.T) {
						f, err := OpenOffline(path)
						if f != nil {
							testsupport.Cleanup(t, f.Close)
							t.Errorf("%s: published a partial index", tc.name)
						}
						if err == nil || !strings.Contains(err.Error(), "index record 2:") {
							t.Errorf("%s: %v", tc.name, err)
						}
					}}, After: []func(*testing.T){valid}}.Build()
				run(t)
			}
		})
	}
}

// TestOfflineNames verifies the name-record boundary before parsing options or exposing packets.
func TestOfflineNames(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.BigEndian, binary.LittleEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			prefix := limitSection(order, enhancedBlock, 4, false)
			path := filepath.Join(t.TempDir(), "names.pcapng")
			field := func(code, length uint16, value []byte) []byte {
				b := order.AppendUint16(nil, code)
				b = order.AppendUint16(b, length)
				b = append(b, value...)
				return append(b, make([]byte, paddedSize(len(value))-len(value))...)
			}
			block := func(body []byte) []byte {
				size := testsupport.Uint32(len(body) + 12)
				b := order.AppendUint32(nil, 4)
				b = order.AppendUint32(b, size)
				return order.AppendUint32(append(b, body...), size)
			}
			end := field(0, 0, nil)
			record := func(code uint16, value []byte) []byte {
				return append(field(code, testsupport.Uint16(len(value)), value), end...)
			}
			option := func(code uint16, length uint16, size int) []byte {
				return bytes.Join([][]byte{end, field(code, length, make([]byte, size))}, nil)
			}
			write := func(data []byte) func() {
				return func() {
					if err := os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			var middle []byte
			for _, body := range [][]byte{
				end,
				record(1, []byte{1, 2, 3, 4, 'a', 0, 'b', 0}),
				record(2, append(make([]byte, 16), 'a', 0)),
				record(3, append(make([]byte, 6), 'a', 0)),
				record(4, append(make([]byte, 8), 'a', 0)),
				record(42, []byte{1}),
				option(3, 4, 4),
				option(4, 16, 16),
				option(5, 1, 1),
			} {
				middle = append(middle, block(body)...)
			}
			valid := bytes.Join([][]byte{prefix, middle, prefix}, nil)
			restore := write(valid)
			check := func(t *testing.T) {
				f, err := OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, f.Close)
				if f.Len() != 2 {
					t.Fatal(f.Len())
				}
				for i := range f.Len() {
					if _, err := f.Packet(i); err != nil {
						t.Fatal(err)
					}
				}
				if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, valid) {
					t.Fatal("source changed", err)
				}
			}
			const repetitions = 10000
			large := bytes.Join([][]byte{prefix, bytes.Repeat(middle, repetitions), prefix}, nil)
			write(large)()
			started := time.Now()
			file, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			_, readErr := file.Packet(1)
			if err := errors.Join(readErr, file.Close()); err != nil || file.Len() != 2 || time.Since(started) > 10*time.Second {
				t.Fatalf("long name sequence: %d packets, %v", file.Len(), err)
			}
			restore()
			check(t)
			for _, tc := range []struct {
				name string
				body []byte
			}{
				{"no end", nil},
				{"missing end after record", field(1, 6, []byte{1, 2, 3, 4, 'a', 0})},
				{"nonempty end", field(0, 1, []byte{1})},
				{"overrun", field(99, 5, make([]byte, 4))},
				{"address only", record(1, make([]byte, 4))},
				{"short IPv4", record(1, make([]byte, 5))},
				{"short IPv6", record(2, make([]byte, 17))},
				{"short EUI48", record(3, make([]byte, 7))},
				{"short EUI64", record(4, make([]byte, 9))},
				{"empty aliases", record(1, []byte{1, 2, 3, 4, 0, 0})},
				{"empty last alias", record(1, []byte{1, 2, 3, 4, 'a', 0, 0})},
				{"missing NUL", record(1, []byte{1, 2, 3, 4, 'a', 'b'})},
				{"invalid UTF8", record(1, []byte{1, 2, 3, 4, 255, 0})},
				{"short DNS IPv4", option(3, 3, 4)},
				{"short DNS IPv6", option(4, 15, 16)},
				{"option overrun", option(42, 5, 4)},
				{"invalid option end", option(0, 1, 4)},
			} {
				run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{Inject: write(append(bytes.Clone(prefix), block(tc.body)...)), Remediate: restore}}, During: []func(*testing.T){func(t *testing.T) {
					f, err := OpenOffline(path)
					if f != nil {
						testsupport.Cleanup(t, f.Close)
						t.Errorf("%s published index", tc.name)
					}
					if err == nil || !strings.Contains(err.Error(), "index record 2:") {
						t.Errorf("%s: %v", tc.name, err)
					}
				}}, After: []func(*testing.T){check}}.Build()
				run(t)
			}
		})
	}
}

// BenchmarkOfflineDefaultLabel measures a new unnamed first interface in every section.
func BenchmarkOfflineDefaultLabel(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		blocks := ngBlocks{interfaces: make([]ngInterfaceRef, 1)}
		if got := blocks.displayName("", 0); got != "interface-0" {
			b.Fatalf("label %q", got)
		}
	}
}

// legacyOption encodes a padded field with an opaque algorithm ID for nonempty hashes.
func legacyOption(order binary.AppendByteOrder, code, width uint16) []byte {
	const hash, opaque = 3, 0xff
	field := order.AppendUint16(nil, code)
	field = order.AppendUint16(field, width)
	value := make([]byte, paddedSize(int(width)))
	if code == hash && width != 0 {
		value[0] = opaque
	}
	return append(field, value...)
}

// TestLegacyOptionScope leaves enhanced-only fields opaque in an older Packet Block.
func TestLegacyOptionScope(t *testing.T) {
	t.Parallel()
	const flags, hash = 2, 3
	for _, tc := range []struct {
		name  string
		code  uint16
		width uint16
		valid bool
	}{
		{"duplicate flags", flags, 4, false},
		{"two opaque hashes", hash, 1, true},
		{"missing hash type", hash, 0, false},
		{"not a drop count", 4, 1, true},
		{"not a packet ID", 5, 1, true},
		{"not a queue", 6, 1, true},
		{"not a verdict", 7, 0, true},
		{"not a process", 8, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			field := legacyOption(binary.LittleEndian, tc.code, tc.width)
			b := ngBlocks{order: binary.LittleEndian}
			if _, err := b.validateOptions(bytes.Repeat(field, 2), legacyBlock); (err == nil) != tc.valid {
				t.Fatalf("repeated code %d, width %d: %v", tc.code, tc.width, err)
			}
		})
	}
}

// TestOfflineLegacyOptions restores valid flags and hashes after a malformed final packet.
func TestOfflineLegacyOptions(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		const flags, hash, repeats = 2, 3, 4096
		field := func(code, width uint16) []byte {
			return legacyOption(order, code, width)
		}
		const packetSize, sizeOffset = 36, 4
		packet := func(options []byte) []byte {
			data := limitSection(order, legacyBlock, 4, false)
			block := append(data[len(data)-packetSize:len(data)-trailerSize], options...)
			size := testsupport.Uint32(len(block) + trailerSize)
			order.PutUint32(block[sizeOffset:], size)
			return order.AppendUint32(block, size)
		}
		// Duplicates can be separated by thousands of valid, repeated hash options.
		options := append(field(flags, 4), bytes.Repeat(field(hash, 1), repeats)...)
		valid := packet(options)
		for _, tc := range []struct {
			name    string
			options []byte
			want    string
		}{
			{"short flags", field(flags, 3), "invalid pcapng legacy packet option length"},
			{"wide flags", field(flags, 5), "invalid pcapng legacy packet option length"},
			{"empty hash", field(hash, 0), "invalid pcapng legacy packet option length"},
			{"duplicate flags", append(bytes.Clone(options), field(flags, 4)...), "duplicate pcapng legacy packet option"},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "legacy.pcapng")
				data := limitSection(order, legacyBlock, 4, false)
				prefix := append(data[:len(data)-packetSize], valid...)
				write := func(last []byte) func() {
					return func() {
						if err := os.WriteFile(path, append(prefix, last...), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
					Inject: write(packet(tc.options)), Remediate: write(valid),
				}}, During: []func(*testing.T){func(t *testing.T) {
					file, err := OpenOffline(path)
					if file != nil {
						testsupport.Cleanup(t, file.Close)
						t.Fatal("published malformed legacy packet")
					}
					if err == nil || !strings.Contains(err.Error(), "index record 2: "+tc.want) {
						t.Fatalf("unexpected diagnostic: %v", err)
					}
				}}, After: []func(*testing.T){func(t *testing.T) {
					file, err := OpenOffline(path)
					if err != nil {
						t.Fatal(err)
					}
					defer testsupport.Cleanup(t, file.Close)
					if file.Len() != 2 {
						t.Fatal(file.Len())
					}
					checkOfflineExport(t, file, []int{0, 1})
				}}}.Build()
				run(t)
			})
		}
	}
}

// TestOfflineEnhancedOptions checks type-specific sizes independently of padded block bounds.
func TestOfflineEnhancedOptions(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		for _, tc := range []struct {
			name                 string
			code, valid, invalid uint16
		}{
			{"flags", 2, 4, 3},
			{"wide flags", 2, 4, 5},
			{"missing hash type", 3, 2, 0},
			{"drop count", 4, 8, 9},
			{"packet ID", 5, 8, 7},
			{"queue", 6, 4, 8},
			{"missing verdict type", 7, 2, 0},
			{"process and thread IDs", 8, 8, 4},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "packet.pcapng")
				write := func(length uint16) func() {
					return func() {
						const originalSize = 36
						data := limitSection(order, enhancedBlock, 4, false)
						size := testsupport.Uint32(originalSize + 4 + paddedSize(int(length)))
						order.PutUint32(data[len(data)-originalSize+4:], size)
						data = order.AppendUint16(data[:len(data)-trailerSize], tc.code)
						data = order.AppendUint16(data, length)
						data = append(data, make([]byte, paddedSize(int(length)))...)
						data = order.AppendUint32(data, size)
						prefix := limitSection(order, enhancedBlock, 4, false)
						if err := os.WriteFile(path, append(prefix, data...), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				run := chaos.Builder{
					Name:   tc.name,
					Faults: []chaos.Fault{{Inject: write(tc.invalid), Remediate: write(tc.valid)}},
					During: []func(*testing.T){func(t *testing.T) {
						f, err := OpenOffline(path)
						if f != nil {
							testsupport.Cleanup(t, f.Close)
							t.Error("published malformed packet index")
						}
						if err == nil || !strings.Contains(err.Error(), "index record 2: invalid pcapng enhanced packet option length") {
							t.Errorf("unexpected diagnostic: %v", err)
						}
					}},
					After: []func(*testing.T){func(t *testing.T) {
						f, err := OpenOffline(path)
						if err != nil {
							t.Fatal(err)
						}
						defer testsupport.Cleanup(t, f.Close)
						if f.Len() != 2 {
							t.Fatal(f.Len())
						}
						checkOfflineExport(t, f, []int{0, 1})
					}},
				}.Build()
				run(t)
			})
		}
	}
}

// TestEnhancedOptionExtensions preserves opaque options and unrecognized discriminator bytes.
func TestEnhancedOptionExtensions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		code   uint16
		length int
	}{
		{"empty comment", 1, 0},
		{"unknown hash algorithm", 3, 1},
		{"unknown verdict type", 7, 1},
		{"opaque extension", 65535, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var seen packetOptions
			if err := seen.validate(enhancedBlock, tc.code, tc.length); err != nil {
				t.Fatal("rejected variable-width option")
			}
		})
	}
}

// TestEnhancedQueueBoundary keeps tracking bounded by the last nonrepeatable option.
func TestEnhancedQueueBoundary(t *testing.T) {
	t.Parallel()
	const queue, verdict, processThread = 6, 7, 8
	var seen packetOptions
	if got, want := len(seen), queue+1; got != want {
		t.Errorf("tracking %d codes, want %d through queue", got, want)
	}
	for _, step := range []struct {
		name      string
		code      uint16
		width     int
		duplicate bool
	}{
		{"first verdict", verdict, 1, false},
		{"first process", processThread, 8, false},
		{"queue", queue, 4, false},
		{"repeated verdict", verdict, 1, false},
		{"repeated process", processThread, 8, false},
		{"duplicate queue", queue, 4, true},
	} {
		err := seen.validate(enhancedBlock, step.code, step.width)
		if step.duplicate {
			if err == nil || !strings.Contains(err.Error(), "duplicate pcapng enhanced packet option") {
				t.Errorf("%s error = %v, want duplicate", step.name, err)
			}
		} else if err != nil {
			t.Errorf("%s rejected: %v", step.name, err)
		}
	}
}

// TestOfflineEnhancedMultiplicity rejects conflicting packet metadata before publishing an index.
func TestOfflineEnhancedMultiplicity(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			const originalSize = 36
			const flags, hash, drops, packetID, queue, verdict, processThread, comment, extension = 2, 3, 4, 5, 6, 7, 8, 1, 65535
			type option struct {
				name        string
				code, width uint16
			}
			single := []option{{"flags", flags, 4}, {"drops", drops, 8}, {"ID", packetID, 8}, {"queue", queue, 4}}
			repeat := []option{
				{"process", processThread, 8}, {"comment", comment, 4}, {"hash", hash, 2},
				{"verdict", verdict, 2}, {"extension", extension, 1},
				{"copyable text", 2988, 4}, {"copyable binary", 2989, 8},
				{"local text", 19372, 4}, {"local binary", 19373, 8},
			}
			packet := func(options []option) []byte {
				data := limitSection(order, enhancedBlock, 4, false)
				block := data[len(data)-originalSize : len(data)-trailerSize]
				for i, opt := range options {
					block = order.AppendUint16(block, opt.code)
					block = order.AppendUint16(block, opt.width)
					value := make([]byte, paddedSize(int(opt.width)))
					value[0] = byte(i + 1)
					if opt.code == hash || opt.code == verdict {
						value[0] = 0xff // Opaque type, with distinct values on each occurrence.
						value[1] = byte(i + 1)
					}
					block = append(block, value...)
				}
				size := testsupport.Uint32(len(block) + trailerSize)
				order.PutUint32(block[4:], size)
				return order.AppendUint32(block, size)
			}
			path := filepath.Join(t.TempDir(), "options.pcapng")
			// Separate duplicates by enough valid options to cross buffered reads.
			const groups = 1024
			opts := single
			for range groups {
				opts = append(opts, repeat...)
			}
			data := limitSection(order, enhancedBlock, 4, false)
			prefix := append(data[:len(data)-originalSize], packet(opts)...)
			write := func(tail []byte) func() {
				return func() {
					if err := os.WriteFile(path, append(prefix, tail...), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			for _, duplicate := range single {
				run := chaos.Builder{
					Name:   duplicate.name,
					Faults: []chaos.Fault{{Inject: write(packet(append(opts, duplicate))), Remediate: write(packet(opts))}},
					During: []func(*testing.T){func(t *testing.T) {
						f, err := OpenOffline(path)
						if f != nil {
							testsupport.Cleanup(t, f.Close)
							t.Error("accepted conflicting options")
						}
						if err == nil || !strings.Contains(err.Error(), "index record 2: duplicate pcapng enhanced packet option") {
							t.Errorf("unexpected diagnostic: %v", err)
						}
					}},
					After: []func(*testing.T){func(t *testing.T) {
						f, err := OpenOffline(path)
						if err != nil {
							t.Fatal(err)
						}
						defer testsupport.Cleanup(t, f.Close)
						if f.Len() != 2 {
							t.Fatal(f.Len())
						}
						checkOfflineExport(t, f, []int{0, 1})
					}},
				}.Build()
				run(t)
			}
		})
	}
}

// TestOfflineStatisticsMultiplicity checks that each counter belongs to one statistics block.
func TestOfflineStatisticsMultiplicity(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.BigEndian, binary.LittleEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			const width, header, comment, extension, spacing = 8, 4, 1, 9, 4096
			prefix := limitSection(order, enhancedBlock, 4, false)
			path := filepath.Join(t.TempDir(), "statistics.pcapng")
			block := func(last uint16, value uint64) []byte {
				data := statisticsFixture(order, 2, width, width)
				data = data[:len(data)-trailerSize]
				add := func(code uint16, v uint64) {
					data = order.AppendUint16(data, code)
					data = order.AppendUint16(data, width)
					data = order.AppendUint64(data, v)
				}
				for code := uint16(3); code <= 8; code++ {
					add(code, 0)
				}
				for range spacing {
					add(comment, 0)
					add(extension, 0)
				}
				add(last, value)
				size := testsupport.Uint32(len(data) + trailerSize)
				order.PutUint32(data[header:], size)
				return order.AppendUint32(data, size)
			}
			write := func(second []byte) func() {
				return func() {
					data := append(bytes.Clone(prefix), block(extension, 0)...)
					if err := os.WriteFile(path, append(data, second...), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			restore := write(block(comment, 0))
			valid := func(t *testing.T) {
				f, err := OpenOffline(path)
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, f.Close)
				if f.Len() != 1 {
					t.Fatal(f.Len())
				}
			}
			restore()
			valid(t)
			for code := uint16(2); code <= 8; code++ {
				for _, value := range []uint64{0, 1} {
					name := fmt.Sprintf("code %d value %d", code, value)
					run := chaos.Builder{Name: name, Faults: []chaos.Fault{{Inject: write(block(code, value)), Remediate: restore}},
						During: []func(*testing.T){func(t *testing.T) {
							f, err := OpenOffline(path)
							if f != nil {
								testsupport.Cleanup(t, f.Close)
								t.Errorf("%s accepted duplicate statistics", name)
							}
							if err == nil || !strings.Contains(err.Error(), "duplicate pcapng statistics option") {
								t.Errorf("%s: %v", name, err)
							}
						}}, After: []func(*testing.T){valid}}.Build()
					run(t)
				}
			}
		})
	}
}

// TestOfflineInterfaceOptions checks interface metadata independently of the decoder.
func TestOfflineInterfaceOptions(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.BigEndian, binary.LittleEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			option := func(code, width uint16) []byte {
				data := order.AppendUint16(nil, code)
				data = order.AppendUint16(data, width)
				return append(data, make([]byte, paddedSize(int(width)))...)
			}
			blocks := ngBlocks{order: order}
			const repeats = 4096
			spacing := bytes.Repeat(option(65535, 1), repeats)
			for _, tc := range []struct {
				name          string
				code, width   uint16
				fixed, repeat bool
			}{
				{"comment", 1, 1, false, true}, {"name", 2, 1, false, false}, {"description", 3, 2, false, false},
				{"IPv4", 4, 8, true, true}, {"IPv6", 5, 17, true, true}, {"MAC", 6, 6, true, false},
				{"EUI", 7, 8, true, false}, {"speed", 8, 8, true, false}, {"timezone", 10, 4, true, false},
				{"filter", 11, 1, false, false}, {"OS", 12, 3, false, false}, {"FCS", 13, 1, true, false},
				{"hardware", 15, 2, false, false}, {"TX", 16, 8, true, false}, {"RX", 17, 8, true, false},
				{"zone name", 18, 1, false, false}, {"extension", 19, 2, false, true},
			} {
				single := option(tc.code, tc.width)
				if _, err := blocks.validateOptions(single, interfaceBlock); err != nil {
					t.Errorf("%s valid: %v", tc.name, err)
				}
				pair := append(append(bytes.Clone(single), spacing...), single...)
				if _, err := blocks.validateOptions(pair, interfaceBlock); (err == nil) != tc.repeat {
					t.Errorf("%s repeated: %v", tc.name, err)
				}
				if tc.fixed {
					for _, width := range []uint16{tc.width - 1, tc.width + 1} {
						if _, err := blocks.validateOptions(option(tc.code, width), interfaceBlock); err == nil {
							t.Errorf("%s accepted width %d", tc.name, width)
						}
					}
				}
			}
			const filter = 11
			if _, err := blocks.validateOptions(option(filter, 0), interfaceBlock); err == nil {
				t.Error("accepted empty filter")
			}
			if _, err := blocks.validateOptions(option(filter, 5), interfaceBlock); err != nil {
				t.Error(err)
			}
			const name, ipv4, mac = 2, 4, 6
			if _, err := blocks.validateOptions(option(mac, 1), sectionType); err != nil {
				t.Fatalf("interface rule leaked into section options: %v", err)
			}
			prefix := limitSection(order, enhancedBlock, 4, false)
			path := filepath.Join(t.TempDir(), "interfaces.pcapng")
			const sectionSize, interfaceSize, sizeOffset = 28, 20, 4
			appendInterface := func(data, options []byte) []byte {
				block := bytes.Clone(prefix[sectionSize : sectionSize+interfaceSize-trailerSize])
				size := testsupport.Uint32(interfaceSize + len(options))
				order.PutUint32(block[sizeOffset:], size)
				data = append(data, block...)
				data = append(data, options...)
				return order.AppendUint32(data, size)
			}
			fixture := func(options []byte) func() {
				data := appendInterface(bytes.Clone(prefix), option(name, 1))
				data = appendInterface(data, options)
				return func() {
					if err := os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			valid := fixture(append(option(name, 1), bytes.Repeat(option(ipv4, 8), 2)...))
			valid()
			run := chaos.Builder{Name: "duplicate trailing interface name", Faults: []chaos.Fault{{Inject: fixture(bytes.Repeat(option(name, 1), 2)), Remediate: valid}},
				During: []func(*testing.T){func(t *testing.T) {
					f, err := OpenOffline(path)
					if f != nil {
						testsupport.Cleanup(t, f.Close)
						t.Error("published partial interface index")
					}
					if err == nil || !strings.Contains(err.Error(), "duplicate pcapng interface option") {
						t.Errorf("duplicate interface: %v", err)
					}
				}}, After: []func(*testing.T){func(t *testing.T) {
					f, err := OpenOffline(path)
					if err != nil {
						t.Fatal(err)
					}
					defer testsupport.Cleanup(t, f.Close)
					if f.Len() != 1 {
						t.Fatal(f.Len())
					}
				}}}.Build()
			run(t)
		})
	}
}

// TestOfflineOptionMultiplicity checks that each block has its own option namespace.
func TestOfflineOptionMultiplicity(t *testing.T) {
	t.Parallel()
	for _, order := range []interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}{binary.LittleEndian, binary.BigEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			const comment, extension, processThread = 1, 65535, 8
			const spacing = 4096
			option := func(code, width uint16, value byte) []byte {
				data := order.AppendUint16(nil, code)
				data = order.AppendUint16(data, width)
				return append(data, bytes.Repeat([]byte{value}, paddedSize(int(width)))...)
			}
			gap := bytes.Repeat(append(option(comment, 4, 'a'), option(extension, 4, 'b')...), spacing)
			blocks := ngBlocks{order: order}
			first := append(option(processThread, 8, 1), gap...)
			for _, width := range []uint16{7, 8, 9} {
				opts := append(first, option(processThread, width, 2)...)
				if _, err := blocks.validateOptions(opts, enhancedBlock); (err == nil) != (width == 8) {
					t.Errorf("second process/thread width %d: %v", width, err)
				}
			}
			cases := []struct {
				name        string
				kind        uint32
				code, width uint16
			}{
				{"hardware", sectionType, 2, 4}, {"OS", sectionType, 3, 4}, {"application", sectionType, 4, 4},
				{"DNS name", nameBlock, 2, 4}, {"DNS IPv4", nameBlock, 3, 4}, {"DNS IPv6", nameBlock, 4, 16},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					const sectionSize, sizeOffset = 28, 4
					section := limitSection(order, enhancedBlock, 4, false)
					capture := func(options []byte) []byte {
						header := bytes.Clone(section[:sectionSize-trailerSize])
						if tc.kind == nameBlock {
							header = order.AppendUint32(nil, nameBlock)
							header = order.AppendUint32(header, 0)
							header = order.AppendUint32(header, 0) // Mandatory end record before DNS options.
						}
						size := testsupport.Uint32(len(header) + len(options) + trailerSize)
						order.PutUint32(header[sizeOffset:], size)
						block := order.AppendUint32(append(header, options...), size)
						if tc.kind == nameBlock {
							return append(bytes.Clone(section), block...)
						}
						return append(block, section[sectionSize:]...)
					}
					// All three single-value fields can coexist. Seeing another field must
					// not make the reader forget the first one before its duplicate.
					single := option(tc.code, tc.width, 'a')
					for _, other := range cases {
						if other.kind == tc.kind && other.code != tc.code {
							single = append(single, option(other.code, other.width, 'x')...)
						}
					}
					single = append(single, gap...)
					prefix := capture(single)
					repaired := bytes.Repeat(prefix, 2)
					record := 2
					if tc.kind == nameBlock {
						record = 3
					}
					diagnostic := fmt.Sprintf("index record %d: duplicate pcapng metadata option", record)
					for _, value := range []byte{'a', 'b'} {
						duplicate := append(single, option(tc.code, tc.width, value)...)
						if _, err := blocks.validateOptions(duplicate, tc.kind); err == nil {
							t.Errorf("accepted duplicate %s value %c", tc.name, value)
						}
						checkMetadataRecovery(t, fmt.Sprintf("%s value %c", tc.name, value), diagnostic,
							append(prefix, capture(duplicate)...), repaired)
					}
				})
			}
		})
	}
}

// TestOfflineInitialBlock limits speculative capacity while avoiding a late first-block copy.
func TestOfflineInitialBlock(t *testing.T) {
	t.Parallel()
	const block = 32768
	const estimate = 128
	const nearFull = block * 3 / 4
	for _, tc := range []struct {
		name       string
		size, want int64
	}{
		{"one byte below", estimate*nearFull - 1, nearFull - 1},
		{"quarter left", estimate * nearFull, block},
		{"one row left", estimate * (block - 1), block},
		{"full", estimate * block, block},
		{"maximum size", 1<<63 - 1, block},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := initialIndexCapacity(tc.size); got != tc.want {
				t.Fatalf("initial block has %d slots, want %d", got, tc.want)
			}
		})
	}
}

// BenchmarkOfflineSections measures scans of short sections with two unnamed interfaces.
func BenchmarkOfflineSections(b *testing.B) {
	for _, tc := range []struct {
		name  string
		order binary.AppendByteOrder
		kind  uint32
	}{
		{"legacy big endian", binary.BigEndian, legacyBlock},
		{"enhanced little endian", binary.LittleEndian, enhancedBlock},
	} {
		b.Run(tc.name, func(b *testing.B) {
			const sections, snap = 32000, 4
			raw := bytes.Repeat(limitSection(tc.order, tc.kind, snap, false), sections)
			path := filepath.Join(b.TempDir(), "sections.pcapng")
			if err := os.WriteFile(path, raw, 0o400); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				file, err := OpenOffline(path)
				if err != nil {
					b.Fatal(err)
				}
				if err := file.Close(); err != nil {
					b.Fatal(err)
				}
				if file.Len() != sections || file.Metadata(sections-1).Iface != "interface-1" || file.CapturedLength(0) != snap {
					b.Fatalf("unexpected section metadata for %d rows", file.Len())
				}
			}
		})
	}
}
