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

	"github.com/jtrull101/tcpview/internal/testsupport"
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
	valid, err := encodeBinary(nil, &original, false)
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
	encoded, err := encodeBinary(nil, &p, false)
	if err != nil {
		t.Fatal(err)
	}
	p.Raw = make([]byte, maxBinarySize-(len(encoded)-binaryHeaderSize))
	encoded, err = encodeBinary(encoded, &p, false)
	if err != nil {
		t.Fatal(err)
	}
	frames, skipped, err := readBinary(bytes.NewReader(encoded))
	if err != nil || skipped != 0 || len(frames) != 1 || !reflect.DeepEqual(frames[0], p) {
		t.Fatalf("limit: %d frames %d skipped: %v", len(frames), skipped, err)
	}
	p.Raw = append(p.Raw, 1)
	if _, err := encodeBinary(encoded, &p, false); err == nil {
		t.Fatal("oversize record accepted")
	}
	p.Time = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	p.Raw = nil
	if _, err := encodeBinary(nil, &p, false); err == nil {
		t.Fatal("invalid timestamp accepted")
	}
	p.Time = time.Unix(42, 0).UTC()
	p.MetadataOnly = true
	p.Raw = []byte{0}
	for _, hdd := range []bool{false, true} {
		if data, err := encodeBinary(nil, &p, hdd); !errors.Is(err, os.ErrInvalid) || data != nil {
			t.Fatalf("accepted metadata payload in binary mode HDD=%v: %v", hdd, err)
		}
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
			if _, _, err := new(binaryDecoder).decodeBinary(tc.data, nil); err == nil || errors.Is(err, io.ErrUnexpectedEOF) != tc.unexpected {
				t.Fatalf("unexpected error %v", err)
			} else if !tc.unexpected && err.Error() != "invalid field length" {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
	frame := archivePacket(time.Unix(1700000000, 0).UTC(), "sample")
	frame.Raw = nil
	encoded, err := encodeBinary(nil, &frame, false)
	if err != nil {
		t.Fatal(err)
	}
	data := encoded[binaryHeaderSize:]
	for i := range len(data) {
		if _, _, err := new(binaryDecoder).decodeBinary(data[:i], nil); err == nil {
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
			defer testsupport.Cleanup(t, archive.Close)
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
	encoded, err := encodeBinary(nil, &p, false)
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
	if _, _, err := new(binaryDecoder).decodeBinary(prefix, nil); err == nil || err.Error() != "invalid packet length" {
		t.Fatalf("missing length: %v", err)
	}
	for _, tc := range []struct {
		name  string
		tail  []byte
		valid bool
	}{
		{"zero", []byte{0, linkKnown}, true},
		{"metadata with a zero byte", []byte{0, linkKnown | metadataRecord, 0}, false},
		{"missing flags", []byte{0}, false},
		{"unterminated", []byte{0x80}, false},
		{"overflow", bytes.Repeat([]byte{0xff}, binary.MaxVarintLen64+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			record := append(bytes.Clone(prefix), tc.tail...)
			later := p.Time.Add(time.Second)
			outside, matched, decodeErr := new(binaryDecoder).decodeBinary(record, &packetWindow{from: later, to: later})
			if matched || (decodeErr == nil) != tc.valid {
				t.Fatalf("out-of-window match=%v error=%v", matched, decodeErr)
			}
			if tc.valid && !reflect.DeepEqual(outside, Packet{Time: p.Time}) {
				t.Fatalf("expected only index timestamp, got %+v", outside)
			}
			got, matched, err := new(binaryDecoder).decodeBinary(record, nil)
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
			r := recordReader{free: tail[:0]}
			got := r.recordBuffer(tc.size)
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

// TestBinaryClock compares successive timestamps with Go's parser, including invalid inputs.
func TestBinaryClock(t *testing.T) {
	t.Parallel()
	const second = "2026-12-24T01:02:03"
	for _, zone := range []string{"Z", "+05:30", "-08:00"} {
		t.Run(zone, func(t *testing.T) {
			t.Parallel()
			var clock binaryClock
			check := func(value string) {
				t.Helper()
				var want time.Time
				data := []byte(value)
				err := want.UnmarshalText(data)
				got, gotErr := clock.parse(data)
				if err == nil {
					expected, encodeErr := want.Truncate(time.Second).MarshalText()
					if encodeErr != nil && clock.text != nil || encodeErr == nil && !bytes.Equal(clock.text, expected) {
						t.Fatalf("cached second %q for %q, want %q", clock.text, value, expected)
					}
				}
				clear(data)
				if (err == nil) != (gotErr == nil) || err == nil && (!got.Equal(want) || got.Format(time.RFC3339Nano) != want.Format(time.RFC3339Nano)) {
					t.Fatalf("clock input %q got %v %v want %v %v", value, got, gotErr, want, err)
				}
			}
			for _, fraction := range []string{".000000001", ".0", ".1", ".9", ".12", ".123", ".1234", ".12345", ".123456", ".1234567", ".12345678", ".123456789", ".12345678999", ".123456789x", ".", ".0/", ".:", "", ".1.2", ",12", "X123"} {
				check(second + fraction + zone)
			}
			for _, value := range []string{"", second, second + ".1", second + ".5+05:00", second + ".2-04:00", "2024-02-29T23:59:59.99Z", "2023-02-29T23:59:59.99Z", second + ".9+24:60", second + ".7+25:00", second + ".4" + zone, second + ".02" + zone} {
				check(value)
			}
		})
	}
}

// FuzzBinaryClock checks parsed timestamps and their repeated binary encoding across fractions and zones.
func FuzzBinaryClock(f *testing.F) {
	f.Add("Z", "123456789")
	f.Add("+04:00", "12345678999")
	f.Add("-07:00", "9x")
	f.Add("+24:60", "")
	f.Fuzz(func(t *testing.T, zone, fraction string) {
		const second = "2026-12-24T01:02:03."
		var clock binaryClock
		var encoder binaryEncoder
		for _, text := range []string{second + "5Z", second + "1" + zone, second + fraction + zone, second + fraction + "Z"} {
			var want time.Time
			data := []byte(text)
			err := want.UnmarshalText(data)
			got, gotErr := clock.parse(data)
			if (err == nil) != (gotErr == nil) || err == nil && (!got.Equal(want) || got.Format(time.RFC3339Nano) != want.Format(time.RFC3339Nano)) {
				t.Fatalf("timestamp %q: got %v %v want %v %v", text, got, gotErr, want, err)
			}
			if err == nil {
				expected, formatErr := want.MarshalText()
				// Cover initial formatting, cache creation and reuse on the same timestamp.
				for range 3 {
					stamp, stampErr := encoder.appendTime(nil, want)
					if (stampErr == nil) != (formatErr == nil) || stampErr == nil && !bytes.Equal(stamp, expected) {
						t.Fatalf("format %q: got %q %v want %q %v", text, stamp, stampErr, expected, formatErr)
					}
				}
			}
		}
	})
}

// TestBinaryLabelOwnership keeps consecutive equal and changed labels independent of storage refills.
func TestBinaryLabelOwnership(t *testing.T) {
	t.Parallel()
	at := time.Unix(1700000000, 0).UTC()
	for _, tc := range []struct {
		name, iface, summary string
		proto                Proto
	}{
		{"repeat", "eth0", "alpha", ProtoTCP},
		{"same lengths", "eth1", "omega", ProtoUDP},
		{"longer", "ethernet", "other label", ProtoOther},
		{"empty", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first := archivePacket(at, "alpha")
			next := first
			next.Iface, next.Summary, next.Proto = tc.iface, tc.summary, tc.proto
			records := []Packet{first, first, next, next, first}
			var decoder binaryDecoder
			for i := range records {
				input := &records[i]
				record, err := encodeBinary(nil, input, false)
				if err != nil {
					t.Fatal(err)
				}
				got, match, err := decoder.decodeBinary(record[binaryHeaderSize:], nil)
				// Simulate overwriting the input header without touching the retained payload.
				clear(record[:len(record)-len(input.Raw)])
				if err != nil || !match || got.Iface != input.Iface || got.Proto != input.Proto || got.Summary != input.Summary {
					t.Fatalf("wrong labels at %d: %q %q %q, %v", i, got.Iface, got.Proto, got.Summary, err)
				}
			}
		})
	}
}
