package store

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/netip"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// directFrame includes every variable field, long address zones and a non-UTC timestamp.
func directFrame(size int) Packet {
	p := archivePacket(time.Unix(1700000000, 123456789).In(time.FixedZone("east", 3600)), "stored summary")
	p.SrcIP = netip.MustParseAddr("fe80::1%uplink")
	p.DstIP = netip.MustParseAddr("fe80::2%local")
	p.SrcPort, p.DstPort = 143, 8080
	p.Proto, p.Iface = ProtoTCP, "eth0"
	p.Length = size
	p.HasLinkType, p.LinkType = true, 1
	p.Raw = bytes.Repeat([]byte{0x5a}, size)
	return p
}

// TestBinaryReservation checks that ordinary frames are assembled directly into uncommitted space.
func TestBinaryReservation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		size   int
		spare  int
		direct bool
	}{
		{"one byte short", 1024, -1, false},
		{"exact", 1024, 0, true},
		{"spare", 1024, 1, true},
		{"no payload", 0, 0, true},
		{"large", 1 << 20, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := directFrame(tc.size)
			frame, err := encodeBinary(nil, &p, false)
			if err != nil {
				t.Fatal(err)
			}
			const prefix = "previously buffered data"
			// 16 header, 35 timestamp, 32 addresses, seven ten-byte varints, six port/link bytes and one flag.
			const fixed = 160
			available := fixed + len(p.SrcIP.Zone()) + len(p.DstIP.Zone()) + len(p.Iface) + len(p.Proto) + len(p.Summary) + len(p.Raw) + tc.spare
			var sink bytes.Buffer
			buffer := bufio.NewWriterSize(&sink, len(prefix)+available)
			if _, err := buffer.WriteString(prefix); err != nil {
				t.Fatal(err)
			}
			writer := Archive{opts: ArchiveOptions{Binary: true}, curBuf: buffer}
			start := buffer.AvailableBuffer()[:1]
			data, err := writer.encode(&p)
			if err != nil || !bytes.Equal(data, frame) {
				t.Fatalf("changed encoded record: %v", err)
			}
			if direct := &data[0] == &start[0]; direct != tc.direct {
				t.Fatalf("direct encoding %v at spare %d, want %v", direct, tc.spare, tc.direct)
			}
			if buffer.Buffered() != len(prefix) || sink.Len() != 0 {
				t.Fatal("committed an unvalidated frame")
			}
			if _, err := buffer.Write(data); err != nil {
				t.Fatal(err)
			}
			if err := buffer.Flush(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(sink.Bytes(), append([]byte(prefix), frame...)) {
				t.Fatal("altered pending records")
			}
		})
	}
}

// TestBinaryRotationOwnership reclaims the previous writer's free space before consuming the staged record.
func TestBinaryRotationOwnership(t *testing.T) {
	t.Parallel()
	p := directFrame(1024)
	a, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := a.rotateLocked(p.Time); err != nil {
		t.Fatal(err)
	}
	if err := a.appendLocked(&p); err != nil {
		t.Fatal(err)
	}
	available := a.curBuf.AvailableBuffer()
	want, err := encodeBinary(nil, &p, false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := a.rotateRecord(p.Time, append(available, want...))
	if err != nil {
		t.Fatal(err)
	}
	clear(available[:cap(available)])
	if !bytes.Equal(data, want) {
		t.Fatal("rotation retained borrowed bytes")
	}
}

// failedSegment rejects every flush without changing the real archive on disk.
type failedSegment struct{}

// Write simulates a disk error at the first segment boundary.
func (failedSegment) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

// TestBinaryFlushRecovery keeps failed records out of acknowledgments, including the pending next record.
func TestBinaryFlushRecovery(t *testing.T) {
	t.Parallel()
	p := directFrame(1024)
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true, MaxFileBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := a.rotateLocked(p.Time); err != nil {
		t.Fatal(err)
	}
	test := chaos.Builder{
		Name: "failed rotation flush",
		Faults: []chaos.Fault{{
			Inject: func() { a.curBuf.Reset(failedSegment{}) },
			Remediate: func() {
				if err := a.Close(); !errors.Is(err, io.ErrShortWrite) {
					t.Fatalf("close lost flush error: %v", err)
				}
			},
		}},
		During: []func(*testing.T){func(t *testing.T) {
			batch := []Packet{p, directFrame(2048)}
			failed, err := a.WriteBatch(batch)
			if !errors.Is(err, io.ErrShortWrite) || failed != 2 || a.Acknowledged() != 0 {
				t.Fatalf("failed %d, acknowledged %d: %v", failed, a.Acknowledged(), err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			last := directFrame(513)
			if err := a.Write(last); err != nil {
				t.Fatal(err)
			}
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			rows, err := NewArchiveReader(dir).Range(last.Time, last.Time)
			if err != nil || a.Acknowledged() != 1 || len(rows) != 1 || !bytes.Equal(rows[0].Raw, last.Raw) {
				t.Fatalf("read %d recovered rows, acknowledged %d: %v", len(rows), a.Acknowledged(), err)
			}
		}},
	}
	test.Build()(t)
}
