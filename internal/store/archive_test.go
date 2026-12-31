package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

func archivePacket(t time.Time, summary string) Packet {
	p := pkt(t, summary)
	p.Raw = []byte("raw-" + summary)
	return p
}

// --- positive ---

// Captured traffic can hold credentials and other private data, so the
// archive directory and its files must not be readable by other users.
func TestArchive_CreatesPrivateDirAndFiles(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits are not enforced on Windows")
	}
	dir := filepath.Join(t.TempDir(), "archive") // does not exist yet, so NewArchive creates it
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)
	if err := a.Write(archivePacket(time.Now().UTC(), "x")); err != nil {
		t.Fatalf("Write error: %v", err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm&0o027 != 0 {
		t.Errorf("archive dir mode %o lets group write or others access it", perm)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"+archiveSuffix))
	if err != nil || len(files) == 0 {
		t.Fatalf("no archive file written (err=%v)", err)
	}
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if perm := fi.Mode().Perm(); perm&0o177 != 0 {
			t.Errorf("archive file %s mode %o is readable or writable by others", filepath.Base(f), perm)
		}
	}
}

func TestArchive_WriteAndReadBackRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	base := time.Now().UTC()
	want := []Packet{
		archivePacket(base, "a"),
		archivePacket(base.Add(time.Second), "b"),
		archivePacket(base.Add(2*time.Second), "c"),
	}
	for _, p := range want {
		if err := a.Write(p); err != nil {
			t.Fatalf("Write error: %v", err)
		}
	}
	if err := a.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}

	r := NewArchiveReader(dir)
	got, err := r.Range(base.Add(-time.Minute), base.Add(time.Minute))
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d packets, want %d", len(got), len(want))
	}
	for i, p := range got {
		if p.Summary != want[i].Summary {
			t.Fatalf("packet %d: Summary = %q, want %q", i, p.Summary, want[i].Summary)
		}
		if string(p.Raw) != string(want[i].Raw) {
			t.Fatalf("packet %d: Raw = %q, want %q", i, p.Raw, want[i].Raw)
		}
		if !p.SrcIP.IsValid() || p.SrcIP != want[i].SrcIP {
			t.Fatalf("packet %d: SrcIP = %v, want %v", i, p.SrcIP, want[i].SrcIP)
		}
		if !p.Time.Equal(want[i].Time) {
			t.Fatalf("packet %d: Time = %v, want %v", i, p.Time, want[i].Time)
		}
	}
}

// TestArchive_RotatesOnFileAge checks expiry at the exact clock and size boundaries.
func TestArchive_RotatesOnFileAge(t *testing.T) {
	t.Parallel()
	const age = 10 * time.Millisecond
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		spare   int64
		want    int
	}{
		{"one nanosecond early", age - time.Nanosecond, 1, 1},
		{"exact age", age, 1, 2},
		{"one nanosecond late", age + time.Nanosecond, 1, 2},
		{"exact size", 0, 0, 2},
		{"one byte over", 0, -1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileAge: age, MaxFileBytes: 1 << 30, MaxTotalBytes: 1 << 30})
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, a.Close)
				base := time.Now()
				if err := a.Write(archivePacket(base, "a")); err != nil {
					t.Fatal(err)
				}
				if a.curOpenedAt.IsZero() {
					t.Fatal("missing first segment open time")
				}
				a.curOpenedAt = a.curOpenedAt.Add(-tc.elapsed)
				a.opts.MaxFileBytes = a.curBytes + tc.spare
				if err := a.Write(archivePacket(base.Add(time.Second), "b")); err != nil {
					t.Fatal(err)
				}
				files, err := listArchiveFiles(dir)
				if err != nil || len(files) != tc.want {
					t.Fatalf("rotation produced %d segments, want %d: %v", len(files), tc.want, err)
				}
			})
		})
	}
}

// --- default-file-size-vs-total-cap clamping (see withDefaults) ---
//
// Found via a real sustained-load test: setting a total cap smaller than
// the 32 MiB *default* per-file size let a single file balloon well past
// the configured cap before the first rotation ever happened, since the
// in-flight file is exempt from eviction. Only the default should clamp -
// an explicitly-chosen MaxFileBytes (however large) must be left alone,
// since TestArchive_Stress_CurrentFileNeverDeletedMidWrite deliberately
// relies on that to test the exemption itself.

func TestArchiveOptions_DefaultFileSizeClampsToSmallTotalCap(t *testing.T) {
	t.Parallel()
	got := ArchiveOptions{MaxTotalBytes: 1024}.withDefaults()
	if got.MaxFileBytes != 1024 {
		t.Fatalf("MaxFileBytes = %d, want clamped to MaxTotalBytes (1024)", got.MaxFileBytes)
	}
}

func TestArchiveOptions_ExplicitFileSizeIsNeverClamped(t *testing.T) {
	t.Parallel()
	got := ArchiveOptions{MaxFileBytes: 1 << 30, MaxTotalBytes: 1}.withDefaults()
	if got.MaxFileBytes != 1<<30 {
		t.Fatalf("MaxFileBytes = %d, want the explicit 1GiB value left untouched", got.MaxFileBytes)
	}
}

func TestArchiveOptions_DefaultFileSizeUnchangedWhenCapIsLarge(t *testing.T) {
	t.Parallel()
	got := ArchiveOptions{MaxTotalBytes: 10 << 30}.withDefaults() // 10 GiB cap, way above the 32 MiB default
	if got.MaxFileBytes != 32<<20 {
		t.Fatalf("MaxFileBytes = %d, want the unclamped 32 MiB default", got.MaxFileBytes)
	}
}

func TestArchive_Stress_SmallCapNeverOvershootsBeyondOneFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const capBytes = 50 * 1024 // 50 KiB total cap, well under the 32 MiB default file size
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxTotalBytes: capBytes})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	base := time.Now()
	payload := make([]byte, 500)
	for i := 0; i < 2000; i++ {
		p := archivePacket(base.Add(time.Duration(i)*time.Millisecond), "x")
		p.Raw = payload
		if err := a.Write(p); err != nil {
			t.Fatalf("Write %d error: %v", i, err)
		}
	}

	total, err := a.TotalBytes()
	if err != nil {
		t.Fatalf("TotalBytes error: %v", err)
	}
	// With the default file size now clamped to the cap itself, total
	// on-disk size should track close to the cap (plus one record's worth
	// of slack for whatever was mid-write when the cap was last checked),
	// not balloon toward the old unclamped 32 MiB default.
	if total > capBytes+4096 {
		t.Fatalf("TotalBytes() = %d, want close to the %d-byte cap (old bug: could reach the unclamped default file size)", total, capBytes)
	}
}

func TestArchive_RotatesOnFileSize(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileAge: time.Hour, MaxFileBytes: 200, MaxTotalBytes: 1 << 30})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	base := time.Now()
	for i := 0; i < 20; i++ {
		p := archivePacket(base.Add(time.Duration(i)*time.Millisecond), "payload-filler-text")
		if err := a.Write(p); err != nil {
			t.Fatalf("Write %d error: %v", i, err)
		}
	}

	files, err := listArchiveFiles(dir)
	if err != nil {
		t.Fatalf("listArchiveFiles error: %v", err)
	}
	if len(files) < 2 {
		t.Fatalf("len(files) = %d, want at least 2 (size-based rotation)", len(files))
	}
}

// --- negative ---

func TestNewArchive_EmptyDirErrors(t *testing.T) {
	t.Parallel()
	if _, err := NewArchive(ArchiveOptions{}); err == nil {
		t.Fatal("NewArchive with empty Dir returned no error")
	}
}

func TestNewArchive_UncreatableDirErrors(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("running as root - permission denial doesn't apply")
	}
	// A regular file can't have subdirectories created under it, so
	// MkdirAll must fail.
	parent := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(parent, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	if _, err := NewArchive(ArchiveOptions{Dir: filepath.Join(parent, "sub")}); err == nil {
		t.Fatal("NewArchive under a file (not a directory) returned no error")
	}
}

func TestArchive_RotateFailureSurfacesFromWrite(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("running as root - permission denial doesn't apply")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows doesn't enforce Unix permission bits, so chmod can't make this fail")
	}
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	if err := os.Chmod(dir, 0o500); err != nil { // r-x, no write
		t.Fatalf("Chmod error: %v", err)
	}
	defer testsupport.Cleanup(t, func() error { return os.Chmod(dir, 0o700) })

	if err := a.Write(archivePacket(time.Now(), "a")); err == nil {
		t.Fatal("Write into a read-only archive dir returned no error")
	}
}

func TestArchiveReader_MalformedFilenameIsSkippedByParseStart(t *testing.T) {
	t.Parallel()
	if _, ok := parseArchiveFileStart(archivePrefix + "not-a-timestamp" + archiveSuffix); ok {
		t.Fatal("parseArchiveFileStart succeeded on a malformed timestamp")
	}
}

func TestReadArchiveFile_SkipsBlankLines(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "blank.jsonl")
	content := `{"Time":"2026-01-01T00:00:00Z","Summary":"a"}` + "\n\n" + `{"Time":"2026-01-01T00:00:01Z","Summary":"b"}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	pkts, skipped, err := readArchiveFile(path)
	if err != nil || skipped != 0 {
		t.Fatalf("readArchiveFile error=%v skipped=%d", err, skipped)
	}
	if len(pkts) != 2 {
		t.Fatalf("len(pkts) = %d, want 2 (blank line skipped)", len(pkts))
	}
}

func TestArchiveReader_NoSuchDirReturnsEmptyNotError(t *testing.T) {
	t.Parallel()
	r := NewArchiveReader(filepath.Join(t.TempDir(), "does-not-exist"))
	got, err := r.Range(time.Time{}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d packets from a nonexistent dir, want 0", len(got))
	}
}

func TestArchiveReader_RangeOutsideWindowReturnsEmpty(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	base := time.Now()
	_ = a.Write(archivePacket(base, "a"))
	_ = a.Close()

	r := NewArchiveReader(dir)
	got, err := r.Range(base.Add(time.Hour), base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d packets outside the window, want 0", len(got))
	}
}

func TestReadArchiveFile_CorruptLinesSkippedAndCounted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "corrupt.jsonl")
	content := "not valid json\n" + `{"Time":"2026-01-01T00:00:00Z","Summary":"a"}` + "\n" + `{"Time":"2026-01-01T00:0` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	pkts, skipped, err := readArchiveFile(path)
	if err != nil {
		t.Fatalf("readArchiveFile error: %v", err)
	}
	if len(pkts) != 1 || skipped != 2 {
		t.Fatalf("got %d packets, %d skipped; want 1 good packet and 2 skipped lines", len(pkts), skipped)
	}
}

func TestReadArchiveFile_MissingFileErrors(t *testing.T) {
	t.Parallel()
	if _, _, err := readArchiveFile(filepath.Join(t.TempDir(), "nope.jsonl")); err == nil {
		t.Fatal("readArchiveFile on a missing file returned no error")
	}
}

// TestArchive_SurvivesAbruptTerminationWithoutClose models what actually
// happens on SIGTERM/SIGKILL: Close() (and all other deferred cleanup)
// never runs at all. Each Write already flushes synchronously, so the
// on-disk bytes after a real signal kill are indistinguishable from the
// on-disk bytes right here, before ever calling Close - this is a faithful,
// repeatable proxy for abrupt termination without needing to actually
// fork/signal/kill a real process from within a test.
//
// Verified for real too: sent SIGTERM and SIGKILL to an actual running
// tcpview process mid-capture and checked the resulting archive file by
// hand - every line parsed as valid JSON both times, matching what this
// test asserts.
func TestArchive_SurvivesAbruptTerminationWithoutClose(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}

	base := time.Now()
	const n = 500
	for i := 0; i < n; i++ {
		if err := a.Write(archivePacket(base.Add(time.Duration(i)*time.Millisecond), "x")); err != nil {
			t.Fatalf("Write %d error: %v", i, err)
		}
	}
	// Deliberately no a.Close() here - that's the point of this test.

	r := NewArchiveReader(dir)
	got, err := r.Range(base.Add(-time.Minute), base.Add(time.Minute))
	if err != nil {
		t.Fatalf("Range error on an archive that was never cleanly closed: %v", err)
	}
	if len(got) != n {
		t.Fatalf("read back %d packets, want all %d despite no clean Close", len(got), n)
	}

	_ = a.Close() // tidy up the test's own fd; irrelevant to the assertion above
}

func TestArchive_Close_NoWritesIsNoop(t *testing.T) {
	t.Parallel()
	a, err := NewArchive(ArchiveOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	if err := a.Close(); err != nil {
		t.Fatalf("Close on a never-written archive error: %v", err)
	}
}

func TestArchive_TotalBytes_PropagatesListError(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("running as root - permission denial doesn't apply")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows doesn't enforce Unix permission bits, so chmod can't make this fail")
	}
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatalf("Chmod error: %v", err)
	}
	defer testsupport.Cleanup(t, func() error { return os.Chmod(dir, 0o700) })

	if _, err := a.TotalBytes(); err == nil {
		t.Fatal("TotalBytes on an unreadable dir returned no error")
	}
}

func TestArchiveReader_Range_PropagatesListError(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("running as root - permission denial doesn't apply")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows doesn't enforce Unix permission bits, so chmod can't make this fail")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatalf("Chmod error: %v", err)
	}
	defer testsupport.Cleanup(t, func() error { return os.Chmod(dir, 0o700) })

	r := NewArchiveReader(dir)
	if _, err := r.Range(time.Time{}, time.Now()); err == nil {
		t.Fatal("Range on an unreadable dir returned no error")
	}
}

// --- load ---

// writeLoadPrefix checks segment reuse before bulk writes and puts two records just outside the query.
func writeLoadPrefix(t *testing.T, a *Archive, from time.Time) {
	t.Helper()
	p := archivePacket(from.Add(-time.Second), "outside window")
	if failed, err := a.WriteBatch([]Packet{p, p}); err != nil || failed != 0 {
		t.Fatalf("load prefix failed %d: %v", failed, err)
	}
	if files, err := listArchiveFiles(a.opts.Dir); err != nil || len(files) != 1 {
		t.Fatalf("two small frames produced %d segments: %v", len(files), err)
	}
}

// TestArchive_Load_ManyWritesStayFunctional verifies the full selection after sustained appends.
func TestArchive_Load_ManyWritesStayFunctional(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileBytes: 1 << 20, MaxTotalBytes: 1 << 30})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	base := time.Now()
	writeLoadPrefix(t, a, base.Add(-time.Minute))
	const n = 20_000
	for i := 0; i < n; i++ {
		p := archivePacket(base.Add(time.Duration(i)*time.Microsecond), "x")
		if err := a.Write(p); err != nil {
			t.Fatalf("Write %d error: %v", i, err)
		}
	}
	if err := a.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}

	r := NewArchiveReader(dir)
	got, err := r.Range(base.Add(-time.Minute), base.Add(time.Hour))
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != n {
		t.Fatalf("got %d packets, want %d", len(got), n)
	}
}

// --- stress ---

func TestArchive_Stress_TotalSizeCapNeverExceeded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const cap_ = 50 * 1024 // 50 KiB
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileBytes: 4 * 1024, MaxTotalBytes: cap_})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	base := time.Now()
	payload := make([]byte, 200)
	for i := 0; i < 2000; i++ {
		p := archivePacket(base.Add(time.Duration(i)*time.Millisecond), "x")
		p.Raw = payload
		if err := a.Write(p); err != nil {
			t.Fatalf("Write %d error: %v", i, err)
		}

		total, err := a.TotalBytes()
		if err != nil {
			t.Fatalf("TotalBytes error at i=%d: %v", i, err)
		}
		// The actively-written file is exempt from eviction, so total can
		// exceed the cap by at most one file's worth while it's still open.
		if total > cap_+8*1024 {
			t.Fatalf("TotalBytes() = %d at i=%d, want <= cap (%d) plus one in-flight file", total, i, cap_)
		}
	}
}

func TestArchive_Stress_CurrentFileNeverDeletedMidWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A tiny total cap combined with writes that never rotate (huge
	// MaxFileBytes) should never delete the one file being actively
	// written to, even though it alone already exceeds the cap.
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileBytes: 1 << 30, MaxTotalBytes: 1})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	base := time.Now()
	for i := 0; i < 50; i++ {
		if err := a.Write(archivePacket(base.Add(time.Duration(i)*time.Millisecond), "x")); err != nil {
			t.Fatalf("Write %d error: %v", i, err)
		}
	}

	files, err := listArchiveFiles(dir)
	if err != nil {
		t.Fatalf("listArchiveFiles error: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("len(files) = %d, want exactly 1 (the in-flight file must survive)", len(files))
	}
}

// --- chaos ---

func TestArchive_Chaos_ConcurrentWriters(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileBytes: 8 * 1024, MaxTotalBytes: 256 * 1024})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	base := time.Now()
	const writers = 8
	const perWriter = 500
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				p := archivePacket(base.Add(time.Duration(w*perWriter+i)*time.Microsecond), "c")
				if err := a.Write(p); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Write failed: %v", err)
	}
}

func TestArchive_Chaos_OtherFilesInDirIgnored(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Unrelated files (and directories) in the same archive directory
	// shouldn't confuse listing, rotation accounting, or reads.
	if err := os.WriteFile(filepath.Join(dir, "README.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tcpview-garbage"+archiveSuffix+".bak"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "tcpview-subdir"+archiveSuffix), 0o755); err != nil {
		t.Fatalf("Mkdir error: %v", err)
	}

	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	base := time.Now()
	if err := a.Write(archivePacket(base, "a")); err != nil {
		t.Fatalf("Write error: %v", err)
	}
	if err := a.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}

	r := NewArchiveReader(dir)
	got, err := r.Range(base.Add(-time.Minute), base.Add(time.Minute))
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d packets, want 1 (unrelated files/dirs should be ignored)", len(got))
	}
}

func TestArchive_Chaos_RandomPacketsRoundTripWithoutPanicking(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileBytes: 2048, MaxTotalBytes: 1 << 20})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)

	rng := testsupport.NewSamples(13)
	base := time.Unix(100, 0).UTC()
	const records = 300
	want := make([]Packet, records)
	for i := range want {
		p := archivePacket(base.Add(time.Duration(rng.Index(1_000_000))*time.Microsecond), fmt.Sprintf("generated-%d", i))
		if rng.Index(5) == 0 {
			p.Raw = nil // no raw bytes available, e.g. a synthetic/live-only packet
		}
		if rng.Index(5) == 0 {
			p.SrcIP = p.SrcIP.WithZone("") // exercise an addr with no zone explicitly
		}
		want[i] = p
		want[i].Raw = slices.Clone(p.Raw)
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("Write panicked on iteration %d: %v", i, rec)
				}
			}()
			if err := a.Write(p); err != nil {
				t.Fatalf("Write error at i=%d: %v", i, err)
			}
		}()
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	slices.SortStableFunc(want, func(a, b Packet) int { return a.Time.Compare(b.Time) })
	got, err := NewArchiveReader(dir).Range(base, base.Add(time.Second))
	if err != nil || len(got) != len(want) {
		t.Fatalf("wrong generated record count: got %d of %d: %v", len(got), len(want), err)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("wrong generated record %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

// --- rewind query cost and corruption tolerance ---

// writeArchiveFile writes pkts as one archive file named for start, the
// way Archive.rotateLocked names them.
func writeArchiveFile(t *testing.T, dir string, start time.Time, lines ...string) {
	t.Helper()
	name := archivePrefix + start.UTC().Format(archiveTimeLayout) + archiveSuffix
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write archive file: %v", err)
	}
}

func packetLine(t *testing.T, at time.Time, summary string) string {
	t.Helper()
	b, err := json.Marshal(archivePacket(at, summary))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestArchiveReader_Range_SkipsFilesEndingBeforeWindow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	// An unreadable-if-opened "old" file: if Range opened it the query
	// would report corruption, proving it wasn't skipped.
	writeArchiveFile(t, dir, base, "garbage that would count as corrupt")
	writeArchiveFile(t, dir, base.Add(time.Minute), packetLine(t, base.Add(90*time.Second), "in-window"))

	// The next file starts before the window, so the first can't overlap it.
	got, err := NewArchiveReader(dir).Range(base.Add(80*time.Second), base.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Range error %v - the file ending before the window was read", err)
	}
	if len(got) != 1 || got[0].Summary != "in-window" {
		t.Fatalf("Range = %+v, want just the in-window packet", got)
	}
}

func TestArchiveReader_Range_ReadsFileSpanningWindowStart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	// File 1 starts before the window but runs into it; it must be read.
	writeArchiveFile(t, dir, base, packetLine(t, base, "before"), packetLine(t, base.Add(90*time.Second), "spanning"))
	writeArchiveFile(t, dir, base.Add(2*time.Minute), packetLine(t, base.Add(2*time.Minute), "later"))

	got, err := NewArchiveReader(dir).Range(base.Add(time.Minute), base.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != 2 || got[0].Summary != "spanning" || got[1].Summary != "later" {
		t.Fatalf("Range = %+v, want spanning then later", got)
	}
}

func TestArchiveReader_Range_CorruptLinesReturnPacketsAndCount(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	writeArchiveFile(t, dir, base, packetLine(t, base, "a"), `{"Time":"2026-01-01T12:00:0`, packetLine(t, base.Add(time.Second), "b"))

	got, err := NewArchiveReader(dir).Range(base.Add(-time.Minute), base.Add(time.Minute))
	var corrupt *CorruptLinesError
	if !errors.As(err, &corrupt) || corrupt.Lines != 1 {
		t.Fatalf("Range err = %v, want a CorruptLinesError counting 1 line", err)
	}
	if len(got) != 2 {
		t.Fatalf("Range returned %d packets alongside the corruption, want both good ones", len(got))
	}
	if !strings.Contains(err.Error(), "1 corrupt") {
		t.Fatalf("error text %q doesn't say how many lines were skipped", err)
	}
}

// TestArchiveReader_Load_QueryCostIndependentOfArchiveAge: a rewind query
// near the newest end must not re-read the whole archive, so it stays
// fast however much older history has piled up.
func TestArchiveReader_Load_QueryCostIndependentOfArchiveAge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileBytes: 1 << 20, MaxTotalBytes: 64 << 20})
	if err != nil {
		t.Fatalf("NewArchive error: %v", err)
	}
	defer testsupport.Cleanup(t, a.Close)
	raw := make([]byte, 200)
	base := time.Now().Add(-time.Hour)
	writeLoadPrefix(t, a, base)
	const n = 100000
	for i := 0; i < n; i++ {
		p := archivePacket(base.Add(time.Duration(i)*time.Millisecond), "p")
		p.Raw = raw
		if err := a.Write(p); err != nil {
			t.Fatalf("Write error: %v", err)
		}
	}
	_ = a.Close()

	at := base.Add(time.Duration(n-2000) * time.Millisecond)
	start := time.Now()
	got, err := NewArchiveReader(dir).Range(at.Add(-500*time.Millisecond), at.Add(500*time.Millisecond))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Range error: %v", err)
	}
	if len(got) != 1001 {
		t.Fatalf("Range returned %d packets, want 1001", len(got))
	}
	files, _ := listArchiveFiles(dir)
	t.Logf("query over %d files took %v", len(files), elapsed)
	if len(files) < 10 {
		t.Fatalf("setup only produced %d archive files; the test needs many to mean anything", len(files))
	}
	if elapsed > 2*time.Second {
		t.Fatalf("Range near the newest end took %v - it's reading files outside the window", elapsed)
	}
}

// TestArchiveReader_Chaos_FileEvictedMidQuery: the writer deletes the
// oldest file while a reader is between listing and opening it.
func TestArchiveReader_Chaos_FileEvictedMidQuery(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	writeArchiveFile(t, dir, base, packetLine(t, base, "a"))
	writeArchiveFile(t, dir, base.Add(time.Second), packetLine(t, base.Add(time.Second), "b"))

	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i == 100 {
				_ = os.Remove(filepath.Join(dir, archivePrefix+base.UTC().Format(archiveTimeLayout)+archiveSuffix))
				return
			}
			if _, err := NewArchiveReader(dir).Range(base.Add(-time.Minute), base.Add(time.Minute)); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("Range failed while a file was evicted: %v", err)
	}
}

// TestSessionRetention keeps unrelated corruption outside rewind while counting it toward the directory cap.
func TestSessionRetention(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	start := time.Unix(1700000000, 0)
	session := NewArchiveSession()
	const capBytes = 4096
	writeArchiveFile(t, dir, start, "broken legacy entry")
	if files, err := session.Reader(dir).listCommitted(); err != nil || len(files) != 0 {
		t.Fatalf("unrelated segment selected for session metadata: %d %v", len(files), err)
	}
	a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, MaxFileBytes: 1, MaxTotalBytes: capBytes})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	for i := range 50 {
		at := start.Add(time.Duration(i+1) * time.Second)
		if err := a.Write(archivePacket(at, "current")); err != nil {
			t.Fatal(err)
		}
		got, err := session.Reader(dir).Range(start, at)
		if err != nil || len(got) == 0 || !got[len(got)-1].Time.Equal(at) {
			t.Fatalf("step %d read %d frames: %v", i, len(got), err)
		}
		size, err := a.TotalBytes()
		if err != nil || size > capBytes {
			t.Fatalf("size %d: %v", size, err)
		}
	}
	files, err := listArchiveFiles(dir)
	if err != nil || len(files) >= 50 {
		t.Fatalf("retained %d files: %v", len(files), err)
	}
	for _, f := range files {
		if _, ok := parseArchiveFileStart(f.name); !ok {
			t.Fatalf("unparseable segment %s", f.name)
		}
	}
}

// TestActiveSessionRetention verifies a competing writer cannot unlink another session's open file.
func TestActiveSessionRetention(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	start := time.Unix(1700000000, 0)
	first := NewArchiveSession()
	open := func(session ArchiveSession) *Archive {
		a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, MaxFileBytes: 1 << 20, MaxTotalBytes: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := a.Close(); err != nil {
				t.Error(err)
			}
		})
		return a
	}
	a, b := open(first), open(NewArchiveSession())
	for i, w := range []*Archive{a, b, a} {
		if err := w.Write(archivePacket(start.Add(time.Duration(i)*time.Second), "active")); err != nil {
			t.Fatal(err)
		}
	}
	got, err := first.Reader(dir).Range(start, start.Add(time.Minute))
	if err != nil || len(got) != 2 {
		t.Fatalf("active session returned %d of 2: %v", len(got), err)
	}
}

// TestDirectoryRangeOverlappingSessions covers a second session starting inside a longer segment.
func TestDirectoryRangeOverlappingSessions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	start := time.Unix(1700000000, 0)
	for _, offsets := range [][]int{{0, 100}, {10}} {
		a, err := NewArchive(ArchiveOptions{Dir: dir, Session: NewArchiveSession()})
		if err != nil {
			t.Fatal(err)
		}
		for _, offset := range offsets {
			if err := a.Write(archivePacket(start.Add(time.Duration(offset)*time.Second), "frame")); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewArchiveReader(dir).Range(start.Add(90*time.Second), start.Add(100*time.Second))
	if err != nil || len(got) != 1 {
		t.Fatalf("overlap returned %d of 1: %v", len(got), err)
	}
}

// TestLaggingDirectorySize simulates Windows returning stale size metadata for the open segment.
func TestLaggingDirectorySize(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	start := time.Unix(1700000000, 0)
	writeArchiveFile(t, dir, start, "x")
	if err := a.Write(archivePacket(start.Add(time.Second), "current")); err != nil {
		t.Fatal(err)
	}
	const logicalSize = 4096
	a.curBytes = logicalSize
	total, err := a.TotalBytes()
	if err != nil || total != logicalSize+int64(len("x\n")) {
		t.Fatalf("logical total %d: %v", total, err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	total, err = a.TotalBytes()
	if err != nil || total >= logicalSize {
		t.Fatalf("closed size %d: %v", total, err)
	}
}

// TestArchiveReadBoundary checks a deferred historical read does not absorb later appends.
func TestArchiveReadBoundary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	base := time.Unix(1700000000, 0)
	if err := a.Write(archivePacket(base, "before")); err != nil {
		t.Fatal(err)
	}
	reader := NewArchiveReader(dir)
	read := reader.Snapshot()
	if err := a.Write(archivePacket(base.Add(time.Second), "after")); err != nil {
		t.Fatal(err)
	}
	got, err := read(base, base.Add(time.Minute))
	if err != nil || len(got) != 1 || got[0].Summary != "before" {
		t.Fatalf("historical read crossed snapshot boundary: %d frames, %v", len(got), err)
	}
}

// readArchiveFile reads a whole fixture without an earlier directory snapshot.
func readArchiveFile(path string) ([]Packet, int, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	return readSegment(path, info.Size())
}

// TestArchiveBatch verifies that rotation and invalid records cannot hide adjacent valid frames.
func TestArchiveBatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		segment int64
	}{
		{"one segment", 1 << 20}, {"rotate every packet", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := NewArchive(ArchiveOptions{Dir: dir, MaxFileBytes: tc.segment})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			start := time.Unix(1700000000, 0)
			bad := archivePacket(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), "bad")
			packets := []Packet{archivePacket(start, "first"), bad, bad, archivePacket(start.Add(time.Second), "last")}
			if failed, err := a.WriteBatch(packets); failed != 2 || err == nil {
				t.Fatalf("failed=%d err=%v", failed, err)
			}
			if got := a.Acknowledged(); got != 2 {
				t.Fatalf("partial batch acknowledged %d records", got)
			}
			got, err := NewArchiveReader(dir).Range(start, start.Add(time.Second))
			if err != nil || len(got) != 2 || got[0].Summary != "first" || got[1].Summary != "last" {
				t.Fatalf("records %v err %v", got, err)
			}
		})
	}
}

// flushAction injects a fault after the writer has verified both handles.
type flushAction func([]byte) (int, error)

// Write runs the fixture's action on the actual buffered flush.
func (action flushAction) Write(data []byte) (int, error) { return action(data) }

// TestBatchStorageFaults distinguishes preflight failures from flush, rotation and retention errors.
func TestBatchStorageFaults(t *testing.T) {
	t.Parallel()
	closeFile := func(t *testing.T, a *Archive) error {
		t.Helper()
		if err := a.cur.Close(); err != nil {
			t.Fatal(err)
		}
		// Stat on a closed Windows handle can return a native error distinct from Close.
		var stat *os.PathError
		if _, err := a.cur.Stat(); !errors.As(err, &stat) || stat.Path != a.cur.Name() {
			t.Fatalf("closed segment stat: %v", err)
		}
		return stat.Err
	}
	type progress struct {
		advanced, buffered, released bool
	}
	for _, tc := range []struct {
		name     string
		inject   func(*testing.T, *Archive) error
		state    progress
		closeErr error
	}{
		{"closed before append", closeFile, progress{}, os.ErrClosed},
		{"closed before rotation", func(t *testing.T, a *Archive) error {
			a.curBytes = a.opts.MaxFileBytes
			return closeFile(t, a)
		}, progress{}, os.ErrClosed},
		{"directory replaced before batch", func(_ *testing.T, a *Archive) error {
			a.opts.Dir = a.cur.Name()
			return nil
		}, progress{}, nil},
		{"flush", func(_ *testing.T, a *Archive) error {
			a.curBuf.Reset(failedSegment{})
			return io.ErrShortWrite
		}, progress{advanced: true, buffered: true}, io.ErrShortWrite},
		{"rotation close", func(t *testing.T, a *Archive) error {
			a.curBytes = a.opts.MaxFileBytes
			a.curBuf.Reset(flushAction(func(data []byte) (int, error) {
				return len(data), a.cur.Close()
			}))
			// The marker triggers the close immediately before rotation releases the handle.
			if err := a.curBuf.WriteByte('\n'); err != nil {
				t.Fatal(err)
			}
			return os.ErrClosed
		}, progress{released: true}, nil},
		{"directory scan", func(_ *testing.T, a *Archive) error {
			a.curBuf.Reset(flushAction(func(data []byte) (int, error) {
				n, err := a.cur.Write(data)
				a.opts.Dir = a.cur.Name()
				return n, err
			}))
			return nil
		}, progress{advanced: true}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			p := archivePacket(time.Unix(1700000000, 0), "frame")
			if err := a.Write(p); err != nil {
				t.Fatal(err)
			}
			var writeErr error
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject: func() { writeErr = tc.inject(t, a) },
					Remediate: func() {
						a.opts.Dir = dir
						if err := a.Close(); !errors.Is(err, tc.closeErr) {
							t.Fatalf("close returned %v, want %v", err, tc.closeErr)
						}
					},
				}},
				During: []func(*testing.T){func(t *testing.T) {
					before := a.curBytes
					if n, err := a.WriteBatch([]Packet{p}); n != 1 || err == nil || writeErr != nil && !errors.Is(err, writeErr) {
						t.Fatalf("failed %d err %v, want one failure with %v", n, err, writeErr)
					}
					got := progress{advanced: a.curBytes != before, buffered: a.curBuf.Buffered() != 0, released: a.cur == nil}
					if got != tc.state {
						t.Fatalf("failed batch reached %+v, want %+v", got, tc.state)
					}
					if got := a.Acknowledged(); got != 1 {
						t.Fatalf("uncertain batch changed acknowledged count to %d", got)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					next := archivePacket(p.Time.Add(time.Second), "recovered")
					if err := a.Write(next); err != nil {
						t.Fatal(err)
					}
					if err := a.Close(); err != nil {
						t.Fatal(err)
					}
					got, err := NewArchiveReader(dir).Range(next.Time, next.Time)
					if err != nil || len(got) != 1 || got[0].Summary != next.Summary || a.Acknowledged() != 2 {
						t.Fatalf("recovery got %d rows, %d acknowledged: %v", len(got), a.Acknowledged(), err)
					}
				}},
			}.Build()
			run(t)
		})
	}
}

// TestArchiveDirectoryType distinguishes a regular file from missing or empty history.
func TestArchiveDirectoryType(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "regular-file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := listArchiveFiles(path); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("expected invalid archive directory, got %v", err)
	}
}

// TestSessionSnapshotEviction forces retention between file selection and decoding.
func TestSessionSnapshotEviction(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	session := NewArchiveSession()
	a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, MaxFileBytes: 1, MaxTotalBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	start := time.Unix(1700000000, 0)
	end := start.Add(time.Second)
	if err := a.Write(archivePacket(start, "old")); err != nil {
		t.Fatal(err)
	}
	read := session.Reader(dir).Snapshot()
	all := NewArchiveReader(dir).Snapshot()
	if err := a.Write(archivePacket(end, "new")); err != nil {
		t.Fatal(err)
	}
	if records, err := read(start, end); !errors.Is(err, os.ErrNotExist) || records != nil {
		t.Errorf("session returned %v, %v after eviction", records, err)
	}
	if records, err := all(start, end); err != nil || len(records) != 0 {
		t.Errorf("directory snapshot returned %v, %v", records, err)
	}
	if records, err := session.Reader(dir).Range(start, end); err != nil || len(records) != 1 || records[0].Summary != "new" {
		t.Errorf("fresh read returned %v, %v", records, err)
	}
}

// TestMetadataArchiveRotation checks disk bytes, round trips, and ownership across rotated batches.
func TestMetadataArchiveRotation(t *testing.T) {
	t.Parallel()
	const count = 10000
	const segmentBytes = 64 << 10
	const deadline = 15 * time.Second
	const private = "private fixture content"
	dir := t.TempDir()
	a, err := NewArchive(ArchiveOptions{Dir: dir, MetadataOnly: true, MaxFileBytes: segmentBytes})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	start := time.Unix(1700000000, 0)
	packets := make([]Packet, count)
	for i := range packets {
		packets[i] = archivePacket(start.Add(time.Duration(i)*time.Microsecond), private)
	}
	packets[0].Raw = make([]byte, 1<<20)
	before := time.Now()
	if failed, err := a.WriteBatch(packets); err != nil || failed != 0 {
		t.Fatalf("%d failed: %v", failed, err)
	}
	if time.Since(before) > deadline {
		t.Fatal("metadata batch exceeded deadline")
	}
	files, err := listArchiveFiles(dir)
	if err != nil || len(files) < 2 {
		t.Fatalf("expected rotation, got %d files: %v", len(files), err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file.path)
		if err != nil || strings.Contains(string(data), private) || strings.Contains(string(data), `"Raw":"`) {
			t.Fatalf("archive contains sensitive data or is unreadable: %v", err)
		}
	}
	got, err := NewArchiveReader(dir).Range(start, start.Add(time.Second))
	if err != nil || len(got) != count {
		t.Fatalf("got %d packets: %v", len(got), err)
	}
	for i, p := range got {
		original := packets[i]
		if !p.MetadataOnly || p.Raw != nil || p.Summary != "" || p.Length != original.Length || p.SrcIP != original.SrcIP || !p.Time.Equal(original.Time) || original.MetadataOnly || len(original.Raw) == 0 || original.Summary != private {
			t.Fatalf("redaction or ownership failed at %d", i)
		}
	}
}

// TestArchivedTimestampTies checks source order within each timestamp after packet clock jitter.
func TestArchivedTimestampTies(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	archive, err := NewArchive(ArchiveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	const pairs = 32
	start := time.Unix(1700000000, 0)
	end := start.Add(time.Millisecond)
	batch := make([]Packet, 2*pairs)
	for i := range batch {
		batch[i] = Packet{Time: []time.Time{start, end}[i%2], Length: i}
	}
	if _, err := archive.WriteBatch(batch); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := NewArchiveReader(dir).Range(start, end)
	if err != nil || len(got) != len(batch) {
		t.Fatalf("read %d: %v", len(got), err)
	}
	for i, p := range got {
		if want := 2*(i%pairs) + i/pairs; p.Length != want {
			t.Fatalf("position %d got frame %d want %d", i, p.Length, want)
		}
	}
}

// TestSessionSnapshotReplacement rejects a new segment even when its size matches.
func TestSessionSnapshotReplacement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"jsonl", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := NewArchiveSession()
			at := time.Unix(1700000000, 0)
			write := func(summary string) string {
				a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, a.Close)
				if err := a.Write(archivePacket(at, summary)); err != nil {
					t.Fatal(err)
				}
				return a.curPath
			}
			path := write("old")
			read := session.Reader(dir).Snapshot()
			saved := filepath.Join(dir, "saved")
			move := func(from, to string) {
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			move(path, saved)
			if replacement := write("new"); replacement != path {
				move(replacement, path)
			}
			if got, err := read(at, at); err == nil || got != nil {
				t.Fatalf("substituted segment returned %v, %v", got, err)
			}
			move(path, filepath.Join(dir, "other"))
			move(saved, path)
			if got, err := read(at, at); err != nil || len(got) != 1 || got[0].Summary != "old" {
				t.Fatalf("restored segment returned %v, %v", got, err)
			}
		})
	}
}

// TestArchiveNonAdvancingRotation preserves overlapping records after a clock rollback.
func TestArchiveNonAdvancingRotation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		delta time.Duration
	}{{"same", 0}, {"rollback", -time.Second}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			base := time.Unix(1700000000, 0).UTC()
			at := base.Add(time.Minute)
			for i, start := range []time.Time{base, base.Add(tc.delta)} {
				name := archivePrefix + start.Format(archiveTimeLayout) + rotationSeparator + []string{"00000000000000000001", "00000000000000000002"}[i] + archiveSuffix
				if err := os.WriteFile(filepath.Join(dir, name), []byte(packetLine(t, at, "overlap")+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := NewArchiveReader(dir).Range(at, at)
			if err != nil || len(got) != 2 {
				t.Fatalf("expected two overlapping records, got %d: %v", len(got), err)
			}
		})
	}
}

// TestHistorySnapshot keeps the count and frozen length together when a later append precedes decoding.
func TestHistorySnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := a.Close(); err != nil {
					t.Error(err)
				}
			}()
			reader := a.HistoricalReader()
			at := time.Unix(42, 0)
			first := archivePacket(at, "first")
			if err := a.Write(first); err != nil {
				t.Fatal(err)
			}
			frozen, count := reader.SnapshotWithCount()
			if err := a.Write(archivePacket(at, "second")); err != nil {
				t.Fatal(err)
			}
			rows, err := frozen(at, at)
			if err != nil || count != 1 || len(rows) != 1 || rows[0].Summary != first.Summary {
				t.Fatalf("frozen count %d rows %v error %v", count, rows, err)
			}
			current, count := reader.SnapshotWithCount()
			rows, err = current(at, at)
			if err != nil || count != 2 || len(rows) != 2 {
				t.Fatalf("current count %d rows %v error %v", count, rows, err)
			}
			if _, count := NewArchiveReader(dir).SnapshotWithCount(); count != 0 {
				t.Fatalf("detached count %d", count)
			}
		})
	}
}
