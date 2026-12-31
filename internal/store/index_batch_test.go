package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestIndexBatchSpan isolates an entire group in a new batch from an earlier partial group.
func TestIndexBatchSpan(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		binary            bool
		position, damaged int
	}{
		{"JSONL", false, 0, 1},
		{"binary checksum", true, checksumOffset, 1},
		// The first bad length loses its checksum and the following record boundary.
		{"binary length", true, 0, 2},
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
			base := time.Unix(1700000000, 0).UTC()
			add := func(at time.Time, count int) int64 {
				t.Helper()
				frames := make([]Packet, count)
				for i := range frames {
					frames[i] = archivePacket(at.Add(time.Duration(i)*time.Millisecond), "batch")
				}
				if failed, err := writer.WriteBatch(frames); failed != 0 || err != nil {
					t.Fatalf("write %d failed: %d, %v", count, failed, err)
				}
				return writer.curBytes
			}
			const prefix = recordsPerGroup - 1
			start := add(base.Add(-time.Second), prefix)
			end := add(base, recordsPerGroup)
			to := base.Add(time.Second)
			reader := session.Reader(dir)
			files, err := reader.listCommitted()
			if err != nil || len(files) != 1 {
				t.Fatalf("expected one file, got %d: %v", len(files), err)
			}
			if err := session.index.snapshot(files); err != nil {
				t.Fatal(err)
			}
			if lo, hi, found := files[0].span(base, to); !found || lo != start || hi != end {
				t.Fatalf("batch span %d to %d, want %d to %d", lo, hi, start, end)
			}
			frozen := reader.Snapshot()
			add(base, 1)
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, root.Close)
			name := filepath.Base(files[0].path)
			original, err := root.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			damaged := bytes.Clone(original)
			damaged[tc.position] ^= 1
			write := func(data []byte) {
				t.Helper()
				if err := root.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(t *testing.T) {
				t.Helper()
				got, err := frozen(base, to)
				if err != nil || len(got) != recordsPerGroup {
					t.Fatalf("exact batch lost %d: %v", len(got), err)
				}
				for i, frame := range got {
					if !frame.Time.Equal(base.Add(time.Duration(i) * time.Millisecond)) {
						t.Fatalf("wrong batch record %d at %v", i, frame.Time)
					}
				}
			}
			run := chaos.Builder{
				Name: "corrupt preceding batch",
				Faults: []chaos.Fault{{
					Inject:    func() { write(damaged) },
					Remediate: func() { write(original) },
				}},
				During: []func(*testing.T){check, func(t *testing.T) {
					var corrupt *CorruptLinesError
					if _, err := frozen(base.Add(-time.Second), to); !errors.As(err, &corrupt) || corrupt.Lines != tc.damaged {
						t.Fatalf("missed earlier damage: %v", err)
					}
				}},
				After: []func(*testing.T){check, func(t *testing.T) {
					const want = prefix + recordsPerGroup + 1
					got, err := NewArchiveReader(dir).Range(base.Add(-time.Second), to)
					if err != nil || len(got) != want {
						t.Fatalf("read %d after repair, want %d: %v", len(got), want, err)
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// TestIndexBatchPacking checks that successive writes share a group only if the whole addition fits.
func TestIndexBatchPacking(t *testing.T) {
	t.Parallel()
	const full, half = recordsPerGroup, recordsPerGroup / 2
	for _, tc := range []struct {
		name          string
		batches, want []int
	}{
		{"full", []int{full}, []int{full}},
		{"exact fit", []int{1, full - 1}, []int{full}},
		{"too large", []int{2, full - 1}, []int{2, full - 1}},
		{"two and a half", []int{half, half, half, half, half}, []int{full, full, half}},
		{"spanning", []int{half, 2*full + 1, full - 1}, []int{half, full, full, full}},
		{"empty", []int{3, 0, 1}, []int{4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Session: session, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			base := time.Unix(1700000000, 0).UTC()
			var stamps []time.Time
			for _, size := range tc.batches {
				frames := make([]Packet, size)
				for i := range frames {
					step := time.Duration(len(stamps)+1) * time.Microsecond
					if i%2 == 0 {
						step = -step
					}
					frames[i] = archivePacket(base.Add(step), "alternating")
					stamps = append(stamps, frames[i].Time)
				}
				if failed, err := writer.WriteBatch(frames); failed != 0 || err != nil {
					t.Fatalf("failed writes %d: %v", failed, err)
				}
			}
			groups := session.index.files[writer.curPath]
			var counts []int
			var pos int
			var end int64
			for _, g := range groups {
				counts = append(counts, g.count)
				if g.count < 1 || g.count > full || pos+g.count > len(stamps) || g.start != end || g.end <= g.start {
					t.Fatalf("invalid batch coverage at %d: %+v", pos, g)
				}
				span := stamps[pos : pos+g.count]
				if !g.first.Equal(slices.MinFunc(span, time.Time.Compare)) || !g.last.Equal(slices.MaxFunc(span, time.Time.Compare)) {
					t.Fatalf("incorrect batch extremes at %d: %+v", pos, g)
				}
				pos += g.count
				end = g.end
			}
			if !slices.Equal(counts, tc.want) || pos != len(stamps) || end != writer.curBytes {
				t.Fatalf("batch groups %v, want %v, covered %d records in %d bytes", counts, tc.want, pos, end)
			}
		})
	}
}

// TestIndexBatchRotation ensures each partial group stops at its own segment, excluding failed records.
func TestIndexBatchRotation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary, MaxFileBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			base := time.Unix(1700000000, 0).UTC()
			pair := []Packet{archivePacket(base, "first"), archivePacket(base.Add(-time.Second), "second")}
			invalid := pair[0]
			invalid.MetadataOnly = true
			batch := []Packet{pair[0], invalid, pair[1]}
			if failed, err := writer.WriteBatch(batch); err == nil || failed != 1 || writer.Acknowledged() != 2 {
				t.Fatalf("partial batch failed %d acknowledged %d: %v", failed, writer.Acknowledged(), err)
			}
			reader := session.Reader(dir)
			files, err := reader.listCommitted()
			if err != nil || len(files) != len(pair) {
				t.Fatalf("expected two rotations, got %d: %v", len(files), err)
			}
			orderRotations(files)
			if err := session.index.snapshot(files); err != nil {
				t.Fatal(err)
			}
			for i, file := range files {
				if len(file.groups) != 1 {
					t.Fatalf("segment %d has %d published groups", i, len(file.groups))
				}
				g := file.groups[0]
				if g.count != 1 || g.start != 0 || g.end != file.size || !g.first.Equal(pair[i].Time) || !g.last.Equal(pair[i].Time) {
					t.Fatalf("wrong rotation bounds at %d: %+v", i, g)
				}
			}
			read := reader.IndexedSnapshot()
			if read == nil {
				t.Fatal("incomplete batch index after rotation")
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := read(pair[1].Time, pair[0].Time)
			if err != nil || len(got) != 2 || !bytes.Equal(got[0].Raw, pair[1].Raw) || !bytes.Equal(got[1].Raw, pair[0].Raw) {
				t.Fatalf("rotated records %v: %v", got, err)
			}
		})
	}
}
