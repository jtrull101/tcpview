package ui

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// archiveSizeError compares the writer and directory totals against the inclusive retention range.
func archiveSizeError(size, diskBytes, minimum, limit int64, err error) error {
	if err != nil {
		return fmt.Errorf("read archive size: %w", err)
	}
	if size != diskBytes {
		return fmt.Errorf("archive reports %d bytes, directory contains %d bytes", size, diskBytes)
	}
	if size < minimum || size > limit {
		return fmt.Errorf("retained %d bytes, expected %d to %d bytes", size, minimum, limit)
	}
	return nil
}

// TestArchiveSizeBounds distinguishes under-retention from accounting and capacity failures.
func TestArchiveSizeBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                       string
		size, disk, minimum, limit int64
		want                       string
	}{
		{"minimum", 9, 9, 9, 11, ""},
		{"between", 10, 10, 9, 11, ""},
		{"maximum", 11, 11, 9, 11, ""},
		{"exact", 10, 10, 10, 10, ""},
		{"below", 8, 8, 9, 11, "retained 8 bytes, expected 9 to 11 bytes"},
		{"above", 12, 12, 9, 11, "retained 12 bytes, expected 9 to 11 bytes"},
		{"disagreement", 9, 10, 9, 11, "archive reports 9 bytes, directory contains 10 bytes"},
		{"shared soak", 26_986_973_748, 26_986_973_748, 30_720_000_000, 40 << 30,
			"retained 26986973748 bytes, expected 30720000000 to 42949672960 bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := archiveSizeError(tc.size, tc.disk, tc.minimum, tc.limit, nil)
			if (err == nil) != (tc.want == "") || err != nil && err.Error() != tc.want {
				t.Fatalf("wrong size result %v, expected %q", err, tc.want)
			}
		})
	}
}

// TestArchiveSizeRecovery checks real rotated segments before, during and after a failed size lookup.
func TestArchiveSizeRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: tc.binary, MaxFileBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			const count = 8
			for i := range count {
				p := samplePacket(i)
				p.Time = time.Unix(42, int64(i)).UTC()
				p.Raw = make([]byte, p.Length)
				if err := a.Write(p); err != nil {
					t.Fatal(err)
				}
			}
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != count {
				t.Fatalf("rotated segments %d: %v", len(entries), err)
			}
			var total int64
			for _, entry := range entries {
				info, err := entry.Info()
				if err != nil {
					t.Fatal(err)
				}
				total += info.Size()
			}
			var fault error
			check := func() error {
				size, err := a.TotalBytes()
				return archiveSizeError(size, total, total, total, errors.Join(err, fault))
			}
			healthy := func(t *testing.T) {
				t.Helper()
				if err := check(); err != nil {
					t.Fatal(err)
				}
			}
			healthy(t)
			scenario := chaos.Builder{Name: "unavailable size lookup", Faults: []chaos.Fault{{
				Inject: func() { fault = os.ErrPermission }, Remediate: func() { fault = nil },
			}},
				During: []func(*testing.T){func(t *testing.T) {
					if err := check(); !errors.Is(err, os.ErrPermission) {
						t.Fatalf("lost lookup error: %v", err)
					}
				}},
				After: []func(*testing.T){healthy},
			}
			scenario.Build()(t)
		})
	}
}
