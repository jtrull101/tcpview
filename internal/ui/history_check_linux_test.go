package ui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

// historyProbe ties each sampled sequence to the same live pipeline as the disk reader.
type historyProbe struct {
	full     bool
	stride   int
	progress func() capture.Progress
}

// checkHistory reads one stride behind capture and keeps the workload intact after a failed read.
func (probe historyProbe) checkHistory(writer *store.Archive, samples <-chan store.Packet, expected int, historyLimit int64) error {
	reader := writer.HistoricalReader()
	var previous, first store.Packet
	queries, reads, failures := 0, 0, 0
	var issues []error
	for current := range samples {
		if previous.Raw == nil {
			first, previous = current, current
			continue
		}
		for pass := range 2 {
			reads++
			before := probe.progress()
			read, count := reader.SnapshotWithCount()
			matches, err := read(previous.Time, previous.Time)
			found := 0
			for _, p := range matches {
				if bytes.Equal(p.Raw, previous.Raw) {
					found++
				}
			}
			if err != nil || found != 1 {
				failures++
				if err == nil {
					err = fmt.Errorf("found %d copies", found)
				}
				// Counts identify late samples only for a lossless ordered run.
				issues = append(issues, fmt.Errorf("history query %d pass %d, sequence %d, before snapshot %d pending %d dropped %d failed at %s, %d acknowledged at snapshot, %d acknowledged after read: %w",
					queries, pass, queries*probe.stride, before.Pending, before.Dropped, before.Failed,
					previous.Time.UTC().Format(time.RFC3339Nano), count, writer.Acknowledged(), err))
			}
		}
		size, err := writer.TotalBytes()
		if err != nil || size > historyLimit {
			issues = append(issues, fmt.Errorf("archive size %d, limit %d: %v", size, historyLimit, err))
		}
		queries++
		previous = current
	}
	if queries != expected {
		issues = append(issues, fmt.Errorf("got %d historical queries, want %d", queries, expected))
	}
	expired, err := reader.Range(first.Time, first.Time)
	if probe.full {
		if err != nil || len(expired) != 1 || !bytes.Equal(expired[0].Raw, first.Raw) {
			issues = append(issues, fmt.Errorf("first sample missing or altered: %v", err))
		}
	} else if err != nil || len(expired) != 0 {
		issues = append(issues, fmt.Errorf("expected first sample eviction, found %d: %v", len(expired), err))
	}
	if len(issues) > 0 {
		return fmt.Errorf("%d failed reads out of %d: %w", failures, reads, errors.Join(issues...))
	}
	return nil
}

// TestHistoryAfterMiss verifies both reads continue through a missing sample and recovery.
func TestHistoryAfterMiss(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		copies      int
		failures    int
		retainFirst bool
	}{
		{"missing then recovered", 1, 2, false},
		{"missing then duplicate", 2, 4, false},
		{"all missing", 0, 4, false},
		{"duplicate then retention violations", 2, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: t.TempDir(), Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := writer.Close(); err != nil {
					t.Error(err)
				}
			}()
			samples := make(chan store.Packet, 3)
			for i := range cap(samples) {
				p := store.Packet{Time: time.Unix(int64(i+1), 0), Raw: []byte{byte(i)}}
				if i == 0 && tc.retainFirst {
					if err := writer.Write(p); err != nil {
						t.Fatal(err)
					}
				}
				if i == 1 {
					for range tc.copies {
						if err := writer.Write(p); err != nil {
							t.Fatal(err)
						}
					}
				}
				samples <- p
			}
			close(samples)
			const limit = 1 << 20
			sizeLimit := int64(limit)
			if tc.retainFirst {
				sizeLimit = 0
			}
			steps := []capture.Progress{
				{Pending: 100}, {Pending: 101},
				{Pending: 102, Dropped: 3, Failed: 1}, {Pending: 103, Dropped: 3, Failed: 1},
			}
			probe := historyProbe{stride: 75000, progress: func() capture.Progress { next := steps[0]; steps = steps[1:]; return next }}
			err = probe.checkHistory(writer, samples, 2, sizeLimit)
			if len(steps) != 0 {
				t.Fatalf("%d missing checkpoints", len(steps))
			}
			want := fmt.Sprintf("%d failed reads out of 4", tc.failures)
			count := writer.Acknowledged()
			counts := fmt.Sprintf(", %d acknowledged at snapshot, %d acknowledged after read:", count, count)
			if len(samples) != 0 || err == nil || !strings.Contains(err.Error(), want) || strings.Count(err.Error(), counts) != tc.failures {
				t.Fatalf("unread %d, error %v, want %s", len(samples), err, want)
			}
			if tc.copies == 0 {
				for _, want := range []string{
					"query 0 pass 0, sequence 0, before snapshot 100 pending 0 dropped 0 failed",
					"query 0 pass 1, sequence 0, before snapshot 101 pending 0 dropped 0 failed",
					"query 1 pass 0, sequence 75000, before snapshot 102 pending 3 dropped 1 failed",
					"query 1 pass 1, sequence 75000, before snapshot 103 pending 3 dropped 1 failed",
				} {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("missing %q in %v", want, err)
					}
				}
			}
			if tc.retainFirst && (strings.Count(err.Error(), "archive size") != 2 || !strings.Contains(err.Error(), "expected first sample eviction")) {
				t.Fatalf("missing retention diagnostics: %v", err)
			}
		})
	}
}
