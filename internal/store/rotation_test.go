package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestRotationTimestamp checks retention and stable order when the packet clock stalls.
func TestRotationTimestamp(t *testing.T) {
	t.Parallel()
	const rotations = 128
	for _, tc := range []struct {
		name           string
		binary, scoped bool
		limit          int64
		want           int
	}{
		{"legacy JSONL order", false, false, 0, rotations},
		{"session binary order", true, true, 0, rotations},
		{"session JSONL eviction", false, true, 1, 1},
		{"legacy binary eviction", true, false, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := ArchiveOptions{Dir: t.TempDir(), Binary: tc.binary, MaxFileBytes: 1, MaxTotalBytes: tc.limit}
			if tc.scoped {
				opts.Session = NewArchiveSession()
			}
			writer, err := NewArchive(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			at := time.Unix(1700000000, 123).UTC()
			for i := range rotations {
				packet := archivePacket(at, "same clock")
				packet.Length = i
				if err := writer.Write(packet); err != nil {
					t.Fatal(err)
				}
			}
			if got := writer.Acknowledged(); got != rotations {
				t.Fatalf("acknowledged %d of %d rotations", got, rotations)
			}
			files, err := listArchiveFiles(opts.Dir)
			if err != nil || len(files) != tc.want {
				t.Fatalf("segments %d want %d: %v", len(files), tc.want, err)
			}
			if files[len(files)-1].size != writer.curBytes {
				t.Fatalf("segment size %d tracked %d", files[len(files)-1].size, writer.curBytes)
			}
			for _, file := range files {
				if stamp, ok := parseArchiveFileStart(file.name); !ok || !stamp.Equal(at) {
					t.Fatalf("bad start %s", file.name)
				}
			}
			for _, reader := range []*ArchiveReader{opts.Session.Reader(opts.Dir), NewArchiveReader(opts.Dir)} {
				frames, err := reader.Range(at, at)
				if err != nil || len(frames) != tc.want {
					t.Fatalf("read %d want %d: %v", len(frames), tc.want, err)
				}
				for i, p := range frames {
					if p.Length != rotations-tc.want+i {
						t.Fatalf("rotation %d got frame %d", i, p.Length)
					}
				}
			}
		})
	}
}

// TestRotationExistingFile ensures a fresh writer never appends to an earlier segment.
func TestRotationExistingFile(t *testing.T) {
	t.Parallel()
	opts := ArchiveOptions{Dir: t.TempDir(), Session: NewArchiveSession()}
	at := time.Unix(1700000000, 123).UTC()
	firstWriter, err := NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	secondWriter, err := NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	write := func(writer *Archive, summary string) string {
		if err := writer.Write(archivePacket(at, summary)); err != nil {
			t.Fatal(err)
		}
		name := writer.cur.Name()
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return name
	}
	first := write(firstWriter, "first")
	before, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	second := write(secondWriter, "second")
	after, err := os.ReadFile(first)
	if err != nil || first == second || string(before) != string(after) {
		t.Fatalf("original segment changed: %v", err)
	}
}

// TestRotationRestart keeps retained segments ahead of new ones when earlier ordinals have expired.
func TestRotationRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := time.Unix(1700000000, 123).UTC()
	opts := ArchiveOptions{Dir: dir, MaxFileBytes: 1, MaxTotalBytes: 1}
	write := func(count int, summary string) {
		writer, err := NewArchive(opts)
		if err != nil {
			t.Fatal(err)
		}
		defer testsupport.Cleanup(t, writer.Close)
		for range count {
			if err := writer.Write(archivePacket(at, summary)); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(12, "old")
	opts.MaxTotalBytes = 0
	write(1, "new")
	got, err := NewArchiveReader(dir).Range(at, at)
	if err != nil || len(got) != 2 || got[0].Summary != "old" || got[1].Summary != "new" {
		t.Fatalf("restart reordered retained segments: %v %v", got, err)
	}
}

// TestLastRotation considers both formats, unordered session names and legacy captures.
func TestLastRotation(t *testing.T) {
	t.Parallel()
	files := []archiveFileInfo{
		{name: "tcpview-20260101T000000.000000000~00000000000000000029-session.tv1"},
		{name: "tcpview-20260102T000000.000000000~00000000000000000012.jsonl"},
		{name: "tcpview-20260103T000000.000000000-session.jsonl"},
		{name: "tcpview-20260104T000000.000000000~18446744073709551615.tv1"},
	}
	if got := lastRotation(files); got != 29 {
		t.Fatalf("last ordinal %d", got)
	}
}

// TestRotationRecovery ensures a missing directory fails the write and the same writer can recover.
func TestRotationRecovery(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	moved := filepath.Join(t.TempDir(), "moved")
	opts := ArchiveOptions{Dir: dir, Session: NewArchiveSession(), MaxFileBytes: 1}
	writer, err := NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	at := time.Unix(1700000000, 123).UTC()
	rename := func(from, to string) func() {
		return func() {
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := chaos.Builder{Name: "directory offline during rotation", Faults: []chaos.Fault{{
		Inject: rename(dir, moved), Remediate: rename(moved, dir),
	}}, During: []func(*testing.T){func(t *testing.T) {
		if err := writer.Write(archivePacket(at, "lost")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing directory: %v", err)
		}
		if got := writer.Acknowledged(); got != 0 {
			t.Fatalf("acknowledged %d records during outage", got)
		}
	}}, After: []func(*testing.T){func(t *testing.T) {
		for _, label := range []string{"first", "second"} {
			if err := writer.Write(archivePacket(at, label)); err != nil {
				t.Fatal(err)
			}
		}
		if got := writer.Acknowledged(); got != 2 {
			t.Fatalf("acknowledged %d records after recovery", got)
		}
		got, err := opts.Session.Reader(dir).Range(at, at)
		if err != nil || len(got) != 2 || got[0].Summary != "first" || got[1].Summary != "second" {
			t.Fatalf("recovery: %v %v", got, err)
		}
	}}}.Build()
	run(t)
}

// TestRotationWorkingDirectory runs in an isolated process so parallel tests keep their working directory.
func TestRotationWorkingDirectory(t *testing.T) {
	t.Parallel()
	const child = "TCPVIEW_TEST_ROTATION_DIR"
	if os.Getenv(child) == "" {
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestRotationWorkingDirectory$")
		cmd.Dir = t.TempDir()
		cmd.Env = append(cmd.Environ(), child+"="+cmd.Dir)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("working directory archive: %v %s", err, output)
		}
		return
	}
	dir, err := os.Getwd()
	if err != nil || dir != os.Getenv(child) {
		t.Fatalf("unexpected test directory %q: %v", dir, err)
	}
	session := NewArchiveSession()
	writer, err := NewArchive(ArchiveOptions{Dir: ".", Session: session})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	if err := writer.Write(archivePacket(time.Unix(42, 0), "relative")); err != nil {
		t.Fatal(err)
	}
	const logicalSize = 4096
	writer.curBytes = logicalSize
	files, err := writer.listFilesLocked(nil)
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one segment: %v", err)
	}
	if files[0].size != logicalSize || len(session.index.files[files[0].path]) == 0 {
		t.Fatal("working directory segment missing from retention or index")
	}
}

// TestRotationClockJump verifies exact windows and stable ties when filenames run backward.
func TestRotationClockJump(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		binary, scoped bool
	}{
		{"directory JSONL", false, false}, {"directory binary", true, false},
		{"session JSONL", false, true}, {"session binary", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := ArchiveOptions{Dir: t.TempDir(), Binary: tc.binary}
			if tc.scoped {
				opts.Session = NewArchiveSession()
			}
			writer, err := NewArchive(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			base := time.Unix(1700000000, 0)
			later := base.Add(time.Second)
			for _, p := range []Packet{archivePacket(later, "later"), archivePacket(base, "first")} {
				if err := writer.Write(p); err != nil {
					t.Fatal(err)
				}
			}
			writer.opts.MaxFileBytes = 1
			if err := writer.Write(archivePacket(base, "second")); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			for _, reader := range []*ArchiveReader{opts.Session.Reader(opts.Dir), NewArchiveReader(opts.Dir)} {
				for _, row := range []struct {
					start, end time.Time
					want       string
				}{
					{base, base, "first second"}, {base, later, "first second later"}, {later, later, "later"}, {base, base, "first second"},
				} {
					frames, err := reader.Range(row.start, row.end)
					var labels []string
					for _, frame := range frames {
						labels = append(labels, frame.Summary)
					}
					if err != nil || strings.Join(labels, " ") != row.want {
						t.Errorf("window ending %v: got %v, want %s: %v", row.end, labels, row.want, err)
					}
				}
			}
		})
	}
}

// TestRotationUpperBound checks that a backward jump cannot prune a preceding packet.
func TestRotationUpperBound(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		binary, scoped bool
	}{
		{"unscoped JSONL", false, false}, {"unscoped binary", true, false},
		{"session JSONL", false, true}, {"session binary", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := ArchiveOptions{Dir: t.TempDir(), Binary: tc.binary}
			if tc.scoped {
				opts.Session = NewArchiveSession()
			}
			writer, err := NewArchive(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			base := time.Unix(1700000000, 0)
			peak := base.Add(10 * time.Second)
			jump := base.Add(5 * time.Second)
			for _, at := range []time.Time{base, peak, base} {
				if err := writer.Write(archivePacket(at, "before")); err != nil {
					t.Fatal(err)
				}
			}
			writer.opts.MaxFileBytes = 1
			if err := writer.Write(archivePacket(jump, "after")); err != nil {
				t.Fatal(err)
			}
			recovered := peak.Add(time.Second)
			if err := writer.Write(archivePacket(recovered, "recovered")); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			reader := NewArchiveReader(opts.Dir)
			for _, ts := range []time.Time{peak, jump, recovered} {
				got, err := reader.Range(ts, ts)
				if err != nil || len(got) != 1 || !got[0].Time.Equal(ts) {
					t.Errorf("at %v got %v, %v", ts, got, err)
				}
			}
			files, err := listArchiveFiles(opts.Dir)
			if err != nil || len(files) != 3 {
				t.Fatalf("files %d: %v", len(files), err)
			}
			if got, ok := parseArchiveFileStart(files[2].name); !ok || !got.Equal(recovered) {
				t.Errorf("recovered timestamp %v want %v", got, recovered)
			}
			if got, err := reader.Range(base, recovered); err != nil || len(got) != 5 {
				t.Errorf("expected all five packets, got %d: %v", len(got), err)
			}
			want := peak
			if tc.scoped {
				want = jump
			}
			if got, ok := parseArchiveFileStart(files[1].name); !ok || !got.Equal(want) {
				t.Errorf("rotation timestamp %v want %v", got, want)
			}
		})
	}
}

// TestRestartWindow keeps earlier packets visible when a restarted writer's clock regresses.
func TestRestartWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{
		{"JSONL", false}, {"binary", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := ArchiveOptions{Dir: t.TempDir(), Binary: tc.binary}
			base := time.Unix(1700000000, 0)
			peak := base.Add(10 * time.Second)
			for _, times := range [][]time.Time{{base, peak}, {base.Add(5 * time.Second)}} {
				writer, err := NewArchive(opts)
				if err != nil {
					t.Fatal(err)
				}
				for _, at := range times {
					if err := writer.Write(archivePacket(at, "restart")); err != nil {
						t.Fatal(err)
					}
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
			}
			reader := NewArchiveReader(opts.Dir)
			for pass := range 2 {
				got, err := reader.Range(peak, peak)
				if err != nil || len(got) != 1 || !got[0].Time.Equal(peak) {
					t.Errorf("pass %d got %v, %v", pass, got, err)
				}
			}
			if got, err := reader.Range(base, peak); err != nil || len(got) != 3 {
				t.Errorf("all packets %v, %v", got, err)
			}
		})
	}
}

// TestSegmentUpperBounds permits pruning only for a strictly advancing, trusted neighbor.
func TestSegmentUpperBounds(t *testing.T) {
	t.Parallel()
	base := time.Unix(1700000000, 0).UTC()
	first := archivePrefix + base.Format(archiveTimeLayout)
	next := archivePrefix + base.Add(time.Second).Format(archiveTimeLayout)
	const ordinal = rotationSeparator + "00000000000000000001"
	const writer = ordinal + writerMarker + "one"
	for _, tc := range []struct {
		name, first, next string
		want              bool
	}{
		{"same writer", first + writer, next + writer, true},
		{"rollback", next + writer, first + writer, false},
		{"same timestamp", first + writer, first + writer, false},
		{"different writer", first + writer, next + ordinal + writerMarker + "two", false},
		{"old numbered", first + ordinal, next + ordinal, false},
		{"legacy pair", first, next, true},
		{"mixed", first, next + writer, false},
		{"invalid bound", first, archivePrefix + "invalid", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := endsBefore(tc.first+archiveSuffix, tc.next+binarySuffix, base.Add(2*time.Second)); got != tc.want {
				t.Fatalf("endsBefore = %t, want %t", got, tc.want)
			}
		})
	}
}

// countedSegment records buffer flushes while writing the actual archive file.
type countedSegment struct {
	file   *os.File
	writes int
}

// Write counts attempts, preserving the segment's byte count and errors.
func (s *countedSegment) Write(data []byte) (int, error) {
	s.writes++
	return s.file.Write(data)
}

// TestArchiveBatchFlush checks full UDP batches and reuse across a real segment change.
func TestArchiveBatchFlush(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			frames := blockFrames(true)
			start := frames[0].Time
			if err := writer.rotateLocked(start); err != nil {
				t.Fatal(err)
			}
			buf := writer.curBuf
			segment := &countedSegment{file: writer.cur}
			buf.Reset(segment)
			if failed, err := writer.WriteBatch(frames); err != nil || failed != 0 {
				t.Fatalf("batch failed %d: %v", failed, err)
			}
			if segment.writes != 1 {
				t.Errorf("full batch used %d file writes, want one", segment.writes)
			}
			last := frames[0]
			last.Time = start.Add(time.Second)
			if err := writer.rotateLocked(last.Time); err != nil {
				t.Fatal(err)
			}
			if writer.curBuf != buf {
				t.Error("rotation replaced the flushed buffer")
			}
			if err := writer.Write(last); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := NewArchiveReader(dir).Range(start, last.Time)
			if err != nil || len(got) != len(frames)+1 {
				t.Fatalf("read %d frames: %v", len(got), err)
			}
			for i, want := range append(frames, last) {
				if !got[i].Time.Equal(want.Time) || !bytes.Equal(got[i].Raw, want.Raw) {
					t.Fatalf("frame %d changed", i)
				}
			}
		})
	}
}

// TestRotationDefaultBoundary checks exact fits, clamped defaults and explicit thresholds on disk.
func TestRotationDefaultBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		delta           int64
		explicit        bool
		retained, files int
	}{
		{"exact fit", 0, false, 2, 1},
		{"one byte over", -1, false, 1, 1},
		{"one byte spare", 1, false, 2, 1},
		{"explicit threshold", -1, true, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			at := time.Unix(1, 0).UTC()
			first, last := archivePacket(at, "first"), archivePacket(at, "final")
			data, err := encodeBinary(nil, &first, false)
			if err != nil {
				t.Fatal(err)
			}
			limit := int64(len(data)*2) + tc.delta
			opts := ArchiveOptions{Dir: t.TempDir(), Binary: true, Session: NewArchiveSession(), MaxTotalBytes: limit}
			if tc.explicit {
				opts.MaxFileBytes = limit
				opts.MaxTotalBytes = 2 * limit
			}
			a, err := NewArchive(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			if failed, err := a.WriteBatch([]Packet{first, last}); err != nil || failed != 0 {
				t.Fatalf("write %d: %v", failed, err)
			}
			files, err := listArchiveFiles(opts.Dir)
			if err != nil || len(files) != tc.files {
				t.Fatalf("files %d: %v", len(files), err)
			}
			got, err := opts.Session.Reader(opts.Dir).Range(at, at)
			if err != nil || len(got) != tc.retained || got[len(got)-1].Summary != "final" || !bytes.Equal(got[len(got)-1].Raw, last.Raw) {
				t.Fatalf("read %d records, want %d ending in final: %v", len(got), tc.retained, err)
			}
		})
	}
}

// TestRotationDefaultOversize preserves one indivisible record and avoids creating an empty segment.
func TestRotationDefaultOversize(t *testing.T) {
	t.Parallel()
	opts := ArchiveOptions{Dir: t.TempDir(), MaxTotalBytes: 1}
	a, err := NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	at := time.Unix(1, 0).UTC()
	if err := a.Write(archivePacket(at, "oversized")); err != nil {
		t.Fatal(err)
	}
	if a.rotation != 1 {
		t.Fatalf("opened %d segments for one record", a.rotation)
	}
	got, err := a.HistoricalReader().Range(at, at)
	if err != nil || len(got) != 1 || got[0].Summary != "oversized" {
		t.Fatalf("read %v: %v", got, err)
	}
}

// TestRotationDefaultRecovery verifies a failed boundary rotation neither acknowledges nor replays a record.
func TestRotationDefaultRecovery(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	missing := filepath.Join(t.TempDir(), "unavailable")
	at := time.Unix(1, 0).UTC()
	first := archivePacket(at, "first")
	data, err := encodeBinary(nil, &first, false)
	if err != nil {
		t.Fatal(err)
	}
	opts := ArchiveOptions{Dir: dir, Binary: true, MaxTotalBytes: int64(2*len(data) - 1), Session: NewArchiveSession()}
	writer, err := NewArchive(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	if err := writer.Write(first); err != nil {
		t.Fatal(err)
	}
	// Windows denies moving a directory containing an open segment.
	// Only the next rotation needs to encounter a missing destination.
	scenario := chaos.Builder{Name: "directory unavailable before crossing record",
		Faults: []chaos.Fault{{
			Inject:    func() { writer.opts.Dir = missing },
			Remediate: func() { writer.opts.Dir = dir },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			failed, err := writer.WriteBatch([]Packet{archivePacket(at, "fault")})
			if failed != 1 || !errors.Is(err, os.ErrNotExist) || writer.Acknowledged() != 1 {
				t.Fatalf("failed %d acknowledged %d: %v", failed, writer.Acknowledged(), err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			got, err := opts.Session.Reader(dir).Range(at, at)
			if err != nil || len(got) != 1 || got[0].Summary != "first" {
				t.Fatalf("original segment: %v %v", got, err)
			}
			if err := writer.Write(archivePacket(at, "final")); err != nil {
				t.Fatal(err)
			}
			got, err = opts.Session.Reader(dir).Range(at, at)
			if err != nil || len(got) != 1 || got[0].Summary != "final" || writer.Acknowledged() != 2 {
				t.Fatalf("recovery: %v %v", got, err)
			}
		}}}
	scenario.Build()(t)
}

// BenchmarkRotationOrder measures the common case of a 1 GiB archive in timestamp order.
func BenchmarkRotationOrder(b *testing.B) {
	const segments = 32
	files := make([]archiveFileInfo, segments)
	for i := range files {
		files[i].name = fmt.Sprintf("tcpview-20260101~%020d-session.tv1", i)
	}
	b.ReportAllocs()
	for b.Loop() {
		orderRotations(files)
	}
}

// TestRotationOrder checks that only numbered slots move and equal ordinals retain capture order.
func TestRotationOrder(t *testing.T) {
	t.Parallel()
	const (
		first  = "a~00000000000000000001-session.tv1"
		tie    = "b~00000000000000000001-other.jsonl"
		last   = "c~00000000000000000002-session.tv1"
		legacy = "old.jsonl"
	)
	for _, tc := range []struct {
		name        string
		input, want []string
	}{
		{"empty", nil, nil},
		{"legacy", []string{legacy}, []string{legacy}},
		{"ties", []string{tie, first, last}, []string{tie, first, last}},
		{"mixed ordered", []string{first, legacy, last}, []string{first, legacy, last}},
		{"jump across legacy", []string{last, legacy, tie, first}, []string{tie, legacy, first, last}},
		{"late jump", []string{first, last, tie}, []string{first, tie, last}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := make([]archiveFileInfo, len(tc.input))
			for i, name := range tc.input {
				files[i].name = name
			}
			if got, want := rotationsOrdered(files), slices.Equal(tc.input, tc.want); got != want {
				t.Fatalf("ordered %v, want %v", got, want)
			}
			orderRotations(files)
			got := make([]string, len(files))
			for i, file := range files {
				got[i] = file.name
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestArchiveDirectoryIdentity rejects a new directory at the configured path before creating a segment.
func TestArchiveDirectoryIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{
		{"JSONL", false},
		{"binary", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			dir, moved := filepath.Join(base, "archive"), filepath.Join(base, "original")
			other := retentionDirectory(t, 1)
			const candidate = "tcpview-000001.jsonl"
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary, MaxTotalBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			at := time.Unix(1700000000, 0)
			rename := func(from, to string) {
				t.Helper()
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			run := chaos.Builder{Name: "different archive before rotation", Faults: []chaos.Fault{{
				Inject:    func() { rename(dir, moved); rename(other, dir) },
				Remediate: func() { rename(dir, other); rename(moved, dir) },
			}}, During: []func(*testing.T){func(t *testing.T) {
				if err := writer.Write(archivePacket(at, "refuse")); !errors.Is(err, os.ErrInvalid) || writer.Acknowledged() != 0 {
					t.Errorf("accepted replacement before first write: %v", err)
				}
				if err := writer.rotateLocked(at); !errors.Is(err, os.ErrInvalid) || writer.cur != nil {
					t.Errorf("created segment under replacement: %v", err)
				}
				if err := writer.evictSegment(filepath.Join(dir, candidate)); !errors.Is(err, os.ErrInvalid) {
					t.Errorf("stale eviction on replacement: %v", err)
				}
				if size, err := writer.TotalBytes(); size != 0 || !errors.Is(err, os.ErrInvalid) {
					t.Errorf("counted replacement bytes: %d, %v", size, err)
				}
				if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != candidate {
					t.Errorf("replacement directory contents changed: %v, %v", entries, err)
				}
				if data, err := os.ReadFile(filepath.Join(dir, candidate)); err != nil || string(data) != "record" {
					t.Errorf("replacement file changed: %q, %v", data, err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if err := writer.Write(archivePacket(at, "recovered")); err != nil || writer.Acknowledged() != 1 {
					t.Errorf("restored directory: %v", err)
				}
				if got, err := writer.HistoricalReader().Range(at, at); err != nil || len(got) != 1 || got[0].Summary != "recovered" {
					t.Errorf("after recovery: %v, %v", got, err)
				}
			}}}.Build()
			run(t)
		})
	}
}

// TestWriterDirectoryLifetime requires one pinned directory until each close, even on writer reuse.
func TestWriterDirectoryLifetime(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		fault bool
	}{{"ordinary close", false}, {"failed directory close", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			writer, err := NewArchive(ArchiveOptions{Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			for i := range 2 {
				if err := writer.Write(archivePacket(time.Unix(int64(i), 0), "reused")); err != nil {
					t.Fatal(err)
				}
				pin := writer.directory
				if pin == nil {
					t.Fatal("unprotected archive after reuse")
				}
				if tc.fault {
					if err := pin.Close(); err != nil {
						t.Fatal(err)
					}
				}
				if err := writer.Close(); (err != nil) != tc.fault || (tc.fault && !errors.Is(err, os.ErrClosed)) {
					t.Fatalf("close: %v", err)
				}
				if _, err := pin.Stat(); !errors.Is(err, os.ErrClosed) || writer.directory != nil {
					t.Fatalf("directory retained after closing writer: %v", err)
				}
				if err := writer.Close(); err != nil {
					t.Fatalf("second close: %v", err)
				}
				if bytes, err := writer.TotalBytes(); err != nil || bytes == 0 || writer.directory != nil {
					t.Fatalf("reading a closed archive left a handle: %d bytes, %v", bytes, err)
				}
			}
		})
	}
}
