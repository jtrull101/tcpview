package ui

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// syncProgress counts completed barriers independently of the file length.
type syncProgress struct {
	completed atomic.Uint64
}

// syncTraffic issues one write and persistence barrier per source milestone.
func (s *syncProgress) syncTraffic(file *os.File, events <-chan struct{}, block []byte) error {
	for range events {
		if _, err := file.Write(block); err != nil {
			return err
		}
		if err := file.Sync(); err != nil {
			return err
		}
		s.completed.Add(1)
	}
	return nil
}

// TestSyncTraffic verifies that both failed writes and failed barriers stop the worker.
func TestSyncTraffic(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		want error
	}{
		{"closed writer", os.ErrClosed},
		{"unsyncable pipe", syscall.EINVAL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file, err := os.CreateTemp(t.TempDir(), "recovery")
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := file.Close(); err != nil {
					t.Error(err)
				}
			}()
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := reader.Close(); err != nil {
					t.Error(err)
				}
			}()
			const count = 3
			block := []byte("test")
			events := make(chan struct{}, count)
			for range count {
				events <- struct{}{}
			}
			close(events)
			var progress syncProgress
			target := file
			scenario := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{Inject: func() {
					target = writer
					if tc.want == os.ErrClosed {
						if err := writer.Close(); err != nil {
							t.Fatal(err)
						}
					}
				}, Remediate: func() {
					target = file
					if tc.want != os.ErrClosed {
						if err := writer.Close(); err != nil {
							t.Error(err)
						}
					}
				}}},
				During: []func(*testing.T){func(t *testing.T) {
					if err := progress.syncTraffic(target, events, block); !errors.Is(err, tc.want) || len(events) != count-1 {
						t.Fatalf("failure %v, remaining %d", err, len(events))
					}
					if n := progress.completed.Load(); n != 0 {
						t.Fatalf("counted %d failed barriers", n)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if err := progress.syncTraffic(target, events, block); err != nil {
						t.Fatal(err)
					}
					if n := progress.completed.Load(); n != count-1 {
						t.Fatalf("completed %d barriers after recovery, want %d", n, count-1)
					}
					info, err := file.Stat()
					if err != nil {
						t.Fatal(err)
					}
					if info.Size() != int64((count-1)*len(block)) {
						t.Errorf("unexpected recovered bytes %d", info.Size())
					}
				}},
			}
			scenario.Build()(t)
		})
	}
}

// awaitLoadWorker collects a benchmark worker's final status.
func awaitLoadWorker(ctx context.Context, result <-chan error) error {
	select {
	case <-ctx.Done():
		// A sibling may have exhausted the shared budget while this result
		// was buffered. The terminal gate independently checks elapsed time.
		select {
		case err := <-result:
			return err
		default:
			return ctx.Err()
		}
	case err := <-result:
		return err
	}
}

// TestLoadWorkerDeadline checks cancellation without relying on physical disk timing.
func TestLoadWorkerDeadline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		result error
	}{
		{"success", nil},
		{"write failed", os.ErrClosed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			scenario := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{Inject: cancel, Remediate: func() {
					result <- tc.result
				}}},
				During: []func(*testing.T){func(t *testing.T) {
					if err := awaitLoadWorker(ctx, result); !errors.Is(err, context.Canceled) {
						t.Fatalf("blocked worker: %v", err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					// A slow sibling can consume the budget after this worker finishes.
					const simultaneousCompletions = 128
					for range simultaneousCompletions {
						if err := awaitLoadWorker(ctx, result); !errors.Is(err, tc.result) {
							t.Fatalf("ready result masked by deadline: %v", err)
						}
						result <- tc.result
					}
					if err := awaitLoadWorker(t.Context(), result); !errors.Is(err, tc.result) {
						t.Fatalf("completed worker: %v", err)
					}
				}},
			}
			scenario.Build()(t)
		})
	}
}
