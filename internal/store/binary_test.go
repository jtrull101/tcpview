package store

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"testing/iotest"
	"time"
)

// TestBinaryArchive verifies coexistence, exact raw recovery, corruption rejection and size.
func TestBinaryArchive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ts := time.Unix(1700000000, 1234).UTC()
	p := Packet{Time: ts, Iface: "eth0", SrcIP: netip.MustParseAddr("192.0.2.1"), DstIP: netip.MustParseAddr("192.0.2.2"), SrcPort: 65535, DstPort: 443, Proto: ProtoTCP, Length: 1250, Raw: make([]byte, 1078), LinkType: 1, HasLinkType: true}
	for i := range p.Raw {
		p.Raw[i] = byte(i)
	}
	p.Summary = p.String()
	legacy, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, archivePrefix+ts.Format(archiveTimeLayout)+".jsonl"), append(legacy, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	p.Time = ts.Add(time.Second)
	a, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Write(p); err != nil {
		t.Fatal(err)
	}
	path := a.cur.Name()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("record bytes: JSONL %d binary %d", len(legacy)+1, len(data))
	if len(data) >= len(legacy) {
		t.Fatal("record did not shrink")
	}
	got, err := NewArchiveReader(dir).Range(ts, p.Time)
	if err != nil || len(got) != 2 || !reflect.DeepEqual(got[1], p) || !bytes.Equal(got[0].Raw, p.Raw) {
		t.Fatalf("round trip failed %d: %v", len(got), err)
	}
	if _, _, err := readSegment(path, int64(len(data)-1)); err == nil {
		t.Fatal("accepted truncation")
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readSegment(path, int64(len(data))); err == nil {
		t.Fatal("accepted corruption")
	}
}

// TestBinaryRecovery distinguishes torn writes from storage failures and skips damaged bodies.
func TestBinaryRecovery(t *testing.T) {
	t.Parallel()
	at := time.Unix(1700000000, 0).UTC()
	original := archivePacket(at, "valid")
	valid, err := encodeBinary(nil, original)
	if err != nil {
		t.Fatal(err)
	}
	badCRC := bytes.Clone(valid)
	badCRC[len(badCRC)-1] ^= 1
	badVersion := bytes.Clone(valid)
	badVersion[versionOffset] ^= 1
	huge := bytes.Clone(valid)
	binary.LittleEndian.PutUint32(huge, maxBinarySize+1)
	broken := bytes.Clone(valid)
	broken[binaryHeaderSize] = 255
	binary.LittleEndian.PutUint32(broken[checksumOffset:], crc32.Checksum(broken[binaryHeaderSize:], checksumTable))
	fault := iotest.ErrReader(os.ErrClosed)
	for _, tc := range []struct {
		name      string
		input     io.Reader
		good, bad int
		failure   bool
	}{
		{"clean EOF", bytes.NewReader(nil), 0, 0, false},
		{"header failure", fault, 0, 0, true},
		{"body failure", io.MultiReader(bytes.NewReader(valid[:binaryHeaderSize]), fault), 0, 0, true},
		{"short header", bytes.NewReader(valid[:1]), 0, 1, false},
		{"missing body", bytes.NewReader(valid[:binaryHeaderSize]), 0, 1, false},
		{"short body", bytes.NewReader(valid[:len(valid)-1]), 0, 1, false},
		{"version", bytes.NewReader(badVersion), 0, 1, false},
		{"oversize", bytes.NewReader(huge), 0, 1, false},
		{"damaged records", bytes.NewReader(bytes.Join([][]byte{valid, badCRC, broken, valid}, nil)), 2, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, skipped, err := readBinary(tc.input)
			if len(got) != tc.good || skipped != tc.bad || errors.Is(err, os.ErrClosed) != tc.failure {
				t.Fatalf("got %d skipped %d err %v", len(got), skipped, err)
			}
			var corrupt *CorruptLinesError
			if tc.bad > 0 && (!errors.As(err, &corrupt) || corrupt.Lines != tc.bad) {
				t.Fatalf("missing warning: %v", err)
			}
			if tc.bad == 0 && !tc.failure && err != nil {
				t.Fatal(err)
			}
			for _, p := range got {
				if !reflect.DeepEqual(p, original) {
					t.Fatal("damaged record returned")
				}
			}
		})
	}
}

// TestBinaryRecordLimits checks the largest accepted record and the first rejected size.
func TestBinaryRecordLimits(t *testing.T) {
	t.Parallel()
	p := archivePacket(time.Unix(1700000000, 0).UTC(), "limit")
	p.Raw = nil
	encoded, err := encodeBinary(nil, p)
	if err != nil {
		t.Fatal(err)
	}
	p.Raw = make([]byte, maxBinarySize-(len(encoded)-binaryHeaderSize))
	encoded, err = encodeBinary(encoded, p)
	if err != nil {
		t.Fatal(err)
	}
	frames, skipped, err := readBinary(bytes.NewReader(encoded))
	if err != nil || skipped != 0 || len(frames) != 1 || !reflect.DeepEqual(frames[0], p) {
		t.Fatalf("limit: %d frames %d skipped: %v", len(frames), skipped, err)
	}
	p.Raw = append(p.Raw, 1)
	if _, err := encodeBinary(encoded, p); err == nil {
		t.Fatal("oversize record accepted")
	}
	p.Time = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	p.Raw = nil
	if _, err := encodeBinary(nil, p); err == nil {
		t.Fatal("invalid timestamp accepted")
	}
}

// TestBinaryFieldBounds exercises malformed fields with and without complete varints.
func TestBinaryFieldBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		data       []byte
		unexpected bool
	}{
		{"short length", []byte{128}, false}, {"overflow", bytes.Repeat([]byte{255}, 11), false},
		{"exact field", []byte{1, 0}, false}, {"short field", []byte{2, 0}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := decodeBinary(tc.data, nil); err == nil || errors.Is(err, io.ErrUnexpectedEOF) != tc.unexpected {
				t.Fatalf("unexpected error %v", err)
			} else if !tc.unexpected && err.Error() != "invalid field length" {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
	frame := archivePacket(time.Unix(1700000000, 0).UTC(), "sample")
	frame.Raw = nil
	encoded, err := encodeBinary(nil, frame)
	if err != nil {
		t.Fatal(err)
	}
	data := encoded[binaryHeaderSize:]
	for i := range len(data) {
		if _, _, err := decodeBinary(data[:i], nil); err == nil {
			t.Fatalf("accepted prefix %d", i)
		}
	}
}

// TestBinaryRetention checks private segments, full and metadata-only modes, and a shared disk cap.
func TestBinaryRetention(t *testing.T) {
	t.Parallel()
	const capBytes = 4096
	for _, redact := range []bool{false, true} {
		t.Run(map[bool]string{false: "full", true: "metadata"}[redact], func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			at := time.Unix(1700000000, 0).UTC()
			writeArchiveFile(t, dir, at, string(bytes.Repeat([]byte{'x'}, capBytes)))
			archive, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true, MetadataOnly: redact, MaxFileBytes: 1, MaxTotalBytes: capBytes})
			if err != nil {
				t.Fatal(err)
			}
			defer archive.Close()
			const count = 100
			for i := range count {
				p := archivePacket(at.Add(time.Duration(i+1)*time.Second), "secret")
				p.SrcIP = netip.MustParseAddr("fe80::1%eth0")
				p.HasLinkType = true
				p.LinkType = 113
				if err := archive.Write(p); err != nil {
					t.Fatal(err)
				}
			}
			if size, err := archive.TotalBytes(); err != nil || size > capBytes {
				t.Fatalf("size %d err %v", size, err)
			}
			files, err := listArchiveFiles(dir)
			if err != nil || len(files) == 0 || len(files) >= count {
				t.Fatalf("%d files: %v", len(files), err)
			}
			for _, f := range files {
				info, err := os.Stat(f.path)
				if err != nil || filepath.Ext(f.path) != binarySuffix || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
					t.Fatalf("bad segment %v %v", info, err)
				}
				data, err := os.ReadFile(f.path)
				if err != nil || bytes.Contains(data, []byte("secret")) == redact {
					t.Fatalf("privacy: %v", err)
				}
			}
			got, err := session.Reader(dir).Range(at, at.Add(count*time.Second))
			if err != nil || len(got) != len(files) {
				t.Fatalf("read %d: %v", len(got), err)
			}
			for _, p := range got {
				if p.MetadataOnly != redact || (p.Raw == nil) != redact || !p.HasLinkType || p.LinkType != 113 || p.SrcIP.Zone() != "eth0" {
					t.Fatal("record metadata changed")
				}
			}
		})
	}
}

// TestBinaryTrailer checks fixed fields, varint boundaries and flags independently of the checksum.
func TestBinaryTrailer(t *testing.T) {
	t.Parallel()
	p := archivePacket(time.Unix(1700000000, 0).UTC(), "trailer")
	p.SrcPort, p.DstPort, p.LinkType = 0x1234, 0x5678, 0x9abc
	p.HasLinkType = true
	p.Length = 0
	p.Raw = nil
	encoded, err := encodeBinary(nil, p)
	if err != nil {
		t.Fatal(err)
	}
	body := encoded[binaryHeaderSize:]
	trailer := []byte{0x34, 0x12, 0x78, 0x56, 0xbc, 0x9a, 0, linkKnown}
	if !bytes.HasSuffix(body, trailer) {
		t.Fatalf("incorrect trailer %x", body)
	}
	prefix := body[:len(body)-2]
	// All three fixed fields are complete. The missing varint must fail at the length decoder.
	if _, _, err := decodeBinary(prefix, nil); err == nil || err.Error() != "invalid packet length" {
		t.Fatalf("missing length: %v", err)
	}
	for _, tc := range []struct {
		name  string
		tail  []byte
		valid bool
	}{
		{"zero", []byte{0, linkKnown}, true},
		{"missing flags", []byte{0}, false},
		{"unterminated", []byte{0x80}, false},
		{"overflow", bytes.Repeat([]byte{0xff}, binary.MaxVarintLen64+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			record := append(bytes.Clone(prefix), tc.tail...)
			later := p.Time.Add(time.Second)
			outside, matched, decodeErr := decodeBinary(record, &packetWindow{from: later, to: later})
			if matched || (decodeErr == nil) != tc.valid {
				t.Fatalf("out-of-window match=%v error=%v", matched, decodeErr)
			}
			if tc.valid && !reflect.DeepEqual(outside, Packet{Time: p.Time}) {
				t.Fatalf("expected only index timestamp, got %+v", outside)
			}
			got, matched, err := decodeBinary(record, nil)
			if tc.valid {
				if err != nil || !matched || !reflect.DeepEqual(got, p) {
					t.Fatalf("decoded %+v, %v", got, err)
				}
			} else if err == nil {
				t.Fatal("accepted malformed trailer")
			}
		})
	}
}

// TestRecordBuffer verifies exact fits, block rollover and oversized records.
func TestRecordBuffer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		size  int
		reuse bool
	}{
		{"smaller", 7, true},
		{"exact", 8, true},
		{"rollover", 9, false},
		{"large", 100000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tail := make([]byte, 8)
			got := recordBuffer(tail[:0], tc.size)
			if len(got) != tc.size || (&got[0] == &tail[0]) != tc.reuse {
				t.Fatalf("size %d, reused %v", len(got), &got[0] == &tail[0])
			}
		})
	}
}

// TestWindowReservation excludes partial groups on both sides of the inclusive window.
func TestWindowReservation(t *testing.T) {
	t.Parallel()
	at := time.Unix(1, 0)
	w := packetWindow{from: at, to: at}
	w.reserve([]recordGroup{
		{first: at.Add(-time.Second), last: at, count: 7},
		{first: at, last: at.Add(time.Second), count: 11},
		{first: at, last: at, count: 2},
		{first: at, last: at, count: 3},
	})
	if w.reserved != 5 {
		t.Fatalf("reserved %d, want 5", w.reserved)
	}
}
