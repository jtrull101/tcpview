package store

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestMetadataPayloadWrites rejects frame bytes before rotation and acknowledges only valid records.
func TestMetadataPayloadWrites(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
		size   int
	}{
		{"JSONL one byte", false, 1},
		{"binary one byte", true, 1},
		{"JSONL large", false, 1 << 20},
		{"binary large", true, 1 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			at := time.Unix(42, 0).UTC()
			meta := pkt(at, "")
			meta.MetadataOnly = true
			bad := meta
			bad.Raw = make([]byte, tc.size)
			if err := writer.Write(bad); !errors.Is(err, os.ErrInvalid) {
				t.Fatalf("inconsistent metadata write returned %v", err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("rejected write created a segment: %v %v", entries, err)
			}
			full := archivePacket(at.Add(time.Second), "public")
			failed, err := writer.WriteBatch([]Packet{meta, bad, full})
			if !errors.Is(err, os.ErrInvalid) || failed != 1 || writer.Acknowledged() != 2 {
				t.Fatalf("failed %d, acknowledged %d: %v", failed, writer.Acknowledged(), err)
			}
			want := []Packet{meta, full}
			for _, reader := range []*ArchiveReader{session.Reader(dir), NewArchiveReader(dir)} {
				got, err := reader.Range(at, full.Time)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("read %d records after rejected write: %v", len(got), err)
				}
			}
		})
	}
}

// metadataRecordBytes builds independent legacy JSON and v1 binary fixtures, including malformed flags.
func metadataRecordBytes(t *testing.T, p Packet, suffix string) []byte {
	t.Helper()
	if suffix == archiveSuffix {
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return append(data, '\n')
	}
	const metadataBit = 0x02
	marked := p.MetadataOnly
	p.MetadataOnly = false
	data := binarySample(t, p, false)
	if marked {
		data[len(data)-len(p.Raw)-1] |= metadataBit
		binary.LittleEndian.PutUint32(data[checksumOffset:], crc32.Checksum(data[binaryHeaderSize:], checksumTable))
	}
	return data
}

// TestMetadataPayloadRecovery counts every contradictory record before filtering and retains valid neighbors.
func TestMetadataPayloadRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, suffix string
		size         int
	}{
		{"JSONL short", archiveSuffix, 1},
		{"JSONL large", archiveSuffix, 1 << 20},
		{"binary short", binarySuffix, 1},
		{"binary large", binarySuffix, 1 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			at := time.Unix(42, 0).UTC()
			dir := t.TempDir()
			path := filepath.Join(dir, archivePrefix+at.Format(archiveTimeLayout)+tc.suffix)
			meta := pkt(at, "")
			meta.MetadataOnly = true
			bad := meta
			bad.Raw = make([]byte, tc.size)
			full := archivePacket(at.Add(time.Second), "retained")
			valid := metadataRecordBytes(t, meta, tc.suffix)
			damaged := metadataRecordBytes(t, bad, tc.suffix)
			last := metadataRecordBytes(t, full, tc.suffix)
			replace := func(parts ...[]byte) {
				t.Helper()
				if err := os.WriteFile(path, bytes.Join(parts, nil), 0600); err != nil {
					t.Fatal(err)
				}
			}
			reader := NewArchiveReader(dir)
			want := []Packet{meta, full}
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { replace(damaged, valid, damaged, last) },
					Remediate: func() { replace(valid, last) },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					for i, first := range want {
						got, err := reader.Range(first.Time, full.Time)
						var corrupt *CorruptLinesError
						if !errors.As(err, &corrupt) || corrupt.Lines != 2 || !reflect.DeepEqual(got, want[i:]) {
							t.Fatalf("metadata corruption at window %d returned %d records: %v", i, len(got), err)
						}
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					got, err := reader.Range(at, full.Time)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("restored metadata returned %d records: %v", len(got), err)
					}
				}},
			}
			run.Build()(t)
		})
	}
}
