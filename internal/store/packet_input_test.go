package store

import (
	"bytes"
	"reflect"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestArchiveArgumentSize bounds the metadata passed at each stage of a high-rate batch.
func TestArchiveArgumentSize(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		stage string
		input reflect.Type
	}{
		{"append", reflect.TypeOf((*Archive).appendLocked).In(1)},
		{"format", reflect.TypeOf((*Archive).encode).In(1)},
		{"binary", reflect.TypeOf(encodeBinary).In(1)},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			t.Parallel()
			if limit := reflect.TypeFor[*Packet]().Size(); tc.input.Size() > limit {
				t.Fatalf("each frame copies %d bytes of metadata, budget %d", tc.input.Size(), limit)
			}
		})
	}
}

// TestArchiveBatchOwnership keeps caller data intact across redaction, failed encoding and rotation.
func TestArchiveBatchOwnership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		binary, metadata bool
	}{
		{"JSONL frames", false, false}, {"JSONL metadata", false, true},
		{"binary frames", true, false}, {"binary metadata", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary, MetadataOnly: tc.metadata, MaxFileBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			first := time.Unix(42, 0).UTC()
			last := first.Add(time.Second)
			invalid := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
			batch := []Packet{archivePacket(first, "first"), archivePacket(invalid, "invalid"), archivePacket(last, "last")}
			before := make([]Packet, len(batch))
			for i, p := range batch {
				before[i] = p
				before[i].Raw = bytes.Clone(p.Raw)
			}
			failed, err := writer.WriteBatch(batch)
			if !reflect.DeepEqual(batch, before) {
				t.Fatal("archive changed input")
			}
			if failed != 1 || err == nil || writer.Acknowledged() != 2 {
				t.Fatalf("failed %d, acknowledged %d, error %v", failed, writer.Acknowledged(), err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			files, err := listArchiveFiles(dir)
			if err != nil || len(files) != 2 {
				t.Fatalf("expected two segments, got %d, error %v", len(files), err)
			}
			want := []Packet{before[0], before[2]}
			if tc.metadata {
				for i := range want {
					want[i].Raw, want[i].Summary, want[i].MetadataOnly = nil, "", true
				}
			}
			got, err := NewArchiveReader(dir).Range(first, last)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("reopened %v, want %v, error %v", got, want, err)
			}
		})
	}
}
