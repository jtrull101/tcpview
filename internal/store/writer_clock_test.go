package store

import (
	"bytes"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// encodeBinary creates an independent fixture with a freshly formatted timestamp.
func encodeBinary(dst []byte, p *Packet, hdd bool) ([]byte, error) {
	var encoder binaryEncoder
	return encoder.encode(dst, p, hdd)
}

// TestBinaryWriterClock compares every encoded byte with an independent record after each jump.
func TestBinaryWriterClock(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		hdd  bool
	}{{"literal summary", false}, {"derived summary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			writer := Archive{opts: ArchiveOptions{Binary: true, HDD: tc.hdd}}
			epoch := time.Unix(0, 0).UTC()
			yearEnd := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
			shifted := yearEnd.In(time.FixedZone("east", 5*60*60+30*60))
			back := yearEnd.In(time.FixedZone("west", -8*60*60))
			last := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
			for _, second := range []time.Time{epoch, yearEnd, shifted, back, yearEnd, yearEnd.Add(time.Second), time.Time{}, last, epoch} {
				for _, fraction := range []time.Duration{0, time.Second - 1, 1, 10, 100, 1000, 123456000, 500000000, 0} {
					p := archivePacket(second.Add(fraction), "payload")
					p.Summary = p.String()
					want, err := encodeBinary(nil, &p, tc.hdd)
					if err != nil {
						t.Fatal(err)
					}
					got, err := writer.encode(&p)
					if err != nil || !bytes.Equal(got, want) {
						t.Fatalf("changed binary record at %v: %v", p.Time, err)
					}
				}
			}
		})
	}
}

// TestBinaryWriterRecovery rejects repeated invalid times and reopens every good record.
func TestBinaryWriterRecovery(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	for _, tc := range []struct {
		name string
		bad  time.Time
	}{
		{"same instant invalid offset", start.In(time.FixedZone("invalid", 24*60*60))},
		{"invalid year", time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			good := archivePacket(start, "before")
			if failed, err := writer.WriteBatch([]Packet{good, good}); failed != 0 || err != nil {
				t.Fatalf("initial batch: %d failed: %v", failed, err)
			}
			stamp := start
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject: func() { stamp = tc.bad }, Remediate: func() { stamp = start.Add(time.Nanosecond) },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					bad := archivePacket(stamp, "invalid")
					if failed, err := writer.WriteBatch([]Packet{bad, bad, bad}); failed != 3 || err == nil || writer.Acknowledged() != 2 {
						t.Fatalf("invalid clock: %d failures, %d accepted: %v", failed, writer.Acknowledged(), err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					fixed := archivePacket(stamp, "after")
					if failed, err := writer.WriteBatch([]Packet{fixed, fixed}); failed != 0 || err != nil || writer.Acknowledged() != 4 {
						t.Fatalf("recovered batch: %d failed: %v", failed, err)
					}
					if err := writer.Close(); err != nil {
						t.Fatal(err)
					}
					got, err := NewArchiveReader(dir).Range(start, stamp)
					if err != nil || len(got) != 4 {
						t.Fatalf("recovered %d records: %v", len(got), err)
					}
					for i, want := range []Packet{good, good, fixed, fixed} {
						if !got[i].Time.Equal(want.Time) || !bytes.Equal(got[i].Raw, want.Raw) {
							t.Fatalf("changed recovered record %d", i)
						}
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// BenchmarkBinaryWriterClock measures dense capture and one record per second separately.
func BenchmarkBinaryWriterClock(b *testing.B) {
	for _, tc := range []struct {
		name string
		step time.Duration
	}{{"100k", 10 * time.Microsecond}, {"one per second", time.Second}} {
		b.Run(tc.name, func(b *testing.B) {
			writer := Archive{opts: ArchiveOptions{Binary: true}}
			frame := archivePacket(time.Unix(42, 123000).UTC(), "test")
			frame.Raw = make([]byte, 1024)
			b.ReportAllocs()
			b.SetBytes(int64(len(frame.Raw)))
			for b.Loop() {
				frame.Time = frame.Time.Add(tc.step)
				if _, err := writer.encode(&frame); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestBinaryWriterReuse keeps sparse input on the standard formatter and scopes reuse to the current clock.
func TestBinaryWriterReuse(t *testing.T) {
	t.Parallel()
	utc := time.Unix(0, 0).UTC()
	east := utc.In(time.FixedZone("east", 60*60))
	writer := Archive{opts: ArchiveOptions{Binary: true}}
	for _, tc := range []struct {
		name   string
		at     time.Time
		cached bool
	}{
		{"first second", utc, false},
		{"matching second", utc.Add(time.Nanosecond), true},
		{"different location", east, false},
		{"matching location", east.Add(time.Millisecond), true},
		{"next second", east.Add(time.Second), false},
		{"clock jumps back", utc, false},
		{"same instant again", utc, true},
	} {
		p := archivePacket(tc.at, tc.name)
		if _, err := writer.encode(&p); err != nil {
			t.Fatal(err)
		}
		if (writer.binary.length != 0) != tc.cached {
			t.Fatalf("%s: cached length %d", tc.name, writer.binary.length)
		}
	}
}
