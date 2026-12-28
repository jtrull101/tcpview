package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestHDDSummaryHistory exercises rotation, group boundaries and corruption with a real HDD-mode writer.
func TestHDDSummaryHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		redact bool
		limit  int64
	}{
		{"mixed summaries", false, 400 << 10},
		{"redacted", true, 32 << 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: true, HDD: true, MetadataOnly: tc.redact, MaxFileBytes: tc.limit})
			if err != nil {
				t.Fatal(err)
			}
			const count = 4*recordsPerGroup + 1
			input := make([]Packet, count)
			want := make([]Packet, count)
			start := time.Unix(42, 999990000).UTC()
			var expectedSize int64
			for i := range input {
				p := archivePacket(start.Add(time.Duration(i)*time.Microsecond), "")
				p.Raw = make([]byte, 1024)
				binary.LittleEndian.PutUint32(p.Raw, uint32(i))
				p.Length, p.LinkType, p.HasLinkType = len(p.Raw), 1, true
				p.Summary = p.String()
				switch i % recordsPerGroup {
				case 0:
					p.Summary = "custom"
				case 1:
					p.Summary = ""
				}
				input[i] = p
				if tc.redact {
					p.MetadataOnly, p.Raw, p.Summary = true, nil, ""
				}
				want[i] = p
				expectedSize += int64(len(binarySample(t, p, false)))
				if p.Summary == p.String() {
					expectedSize -= int64(len(p.Summary))
				}
			}
			failed, writeErr := writer.WriteBatch(input)
			if err := errors.Join(writeErr, writer.Close()); err != nil || failed != 0 {
				t.Fatalf("failed %d: %v", failed, err)
			}
			if size, err := writer.TotalBytes(); err != nil || size != expectedSize {
				t.Fatalf("stored %d bytes want %d: %v", size, expectedSize, err)
			}
			if input[2].Summary != input[2].String() || len(input[2].Raw) != 1024 || input[2].MetadataOnly {
				t.Fatal("writer modified live batch")
			}
			files, err := listArchiveFiles(dir)
			if err != nil || len(files) < 2 {
				t.Fatalf("expected rotation, got %d segments: %v", len(files), err)
			}
			end := want[count-1].Time
			readers := []*ArchiveReader{session.Reader(dir), NewArchiveReader(dir)}
			verify := func(t *testing.T) {
				t.Helper()
				for _, reader := range readers {
					got, err := reader.Range(start, end)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("round trip of %d packets failed: %v", len(got), err)
					}
					for _, i := range []int{0, 1, 2, recordsPerGroup - 1, recordsPerGroup, recordsPerGroup + 2, count - 1} {
						one, err := reader.Range(want[i].Time, want[i].Time)
						if err != nil || !reflect.DeepEqual(one, want[i:i+1]) {
							t.Fatalf("record %d: %v", i, err)
						}
					}
				}
			}
			verify(t)
			path := files[0].path
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			damaged := bytes.Clone(original)
			// The third record is the first canonical summary. Flip only its summary bit.
			offset := 0
			for range 3 {
				offset += binaryHeaderSize + int(binary.LittleEndian.Uint32(original[offset:]))
			}
			damaged[offset-1-len(want[2].Raw)] ^= summaryBit
			replace := func(data []byte) func() {
				return func() {
					if err := os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			run := chaos.Builder{
				Name:   "summary bit corrupted on disk",
				Faults: []chaos.Fault{{Inject: replace(damaged), Remediate: replace(original)}},
				During: []func(*testing.T){func(t *testing.T) {
					for _, reader := range readers {
						got, err := reader.Range(start, end)
						var corrupt *CorruptLinesError
						if !errors.As(err, &corrupt) || corrupt.Lines != 1 || len(got) != count-1 ||
							!reflect.DeepEqual(got[:2], want[:2]) || !reflect.DeepEqual(got[2:], want[3:]) {
							t.Fatalf("damaged archive returned %d packets: %v", len(got), err)
						}
					}
				}},
				After: []func(*testing.T){verify},
			}.Build()
			run(t)
		})
	}
}
