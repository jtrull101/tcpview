package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// syncProgress times returned calls, including errors, separately from credited barriers.
type syncProgress struct {
	completed             atomic.Uint64
	clock                 func() time.Time
	writeNanos, syncNanos atomic.Int64
}

// syncTarget exposes the two filesystem operations that can cross a deadline.
type syncTarget interface {
	io.Writer
	Sync() error
}

// syncTraffic issues one write and persistence barrier per source milestone.
func (s *syncProgress) syncTraffic(ctx context.Context, file syncTarget, events <-chan struct{}, block []byte) error {
	now := s.clock
	if now == nil {
		now = time.Now
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, open := <-events:
			if !open {
				return ctx.Err()
			}
		}
		// Cancellation and a queued milestone can be ready together.
		if err := ctx.Err(); err != nil {
			return err
		}
		started := now()
		_, err := file.Write(block)
		s.writeNanos.Add(int64(now().Sub(started)))
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		started = now()
		err = file.Sync()
		s.syncNanos.Add(int64(now().Sub(started)))
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		s.completed.Add(1)
	}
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
			var tick time.Time
			progress := syncProgress{clock: func() time.Time { tick = tick.Add(time.Millisecond); return tick }}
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
					if err := progress.syncTraffic(t.Context(), target, events, block); !errors.Is(err, tc.want) || len(events) != count-1 {
						t.Fatalf("failure %v, remaining %d", err, len(events))
					}
					wantSync := time.Millisecond
					if tc.want == os.ErrClosed {
						wantSync = 0
					}
					if progress.writeNanos.Load() != int64(time.Millisecond) || progress.syncNanos.Load() != int64(wantSync) {
						t.Fatal("wrong failed call timings")
					}
					if n := progress.completed.Load(); n != 0 {
						t.Fatalf("counted %d failed barriers", n)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if err := progress.syncTraffic(t.Context(), target, events, block); err != nil {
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

// TestSyncDeadline prevents queued writes from leaking into shutdown after cancellation.
func TestSyncDeadline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		backlog int
	}{
		{"one outstanding", 1}, {"full soak backlog", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file, err := os.CreateTemp(t.TempDir(), "deadline")
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := file.Close(); err != nil {
					t.Error(err)
				}
			}()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var progress syncProgress
			run := func(ctx context.Context) error {
				events := make(chan struct{}, tc.backlog)
				for range tc.backlog {
					events <- struct{}{}
				}
				close(events)
				return progress.syncTraffic(ctx, file, events, []byte{1})
			}
			scenario := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{Inject: cancel, Remediate: func() { ctx = t.Context() }}},
				During: []func(*testing.T){func(t *testing.T) {
					if err := run(ctx); !errors.Is(err, context.Canceled) {
						t.Errorf("canceled worker returned %v", err)
					}
					info, err := file.Stat()
					if err != nil {
						t.Fatal(err)
					}
					if info.Size() != 0 || progress.completed.Load() != 0 {
						t.Fatalf("late writes %d syncs %d", info.Size(), progress.completed.Load())
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					events := make(chan struct{}, 1)
					events <- struct{}{}
					close(events)
					if err := progress.syncTraffic(ctx, file, events, []byte{1}); err != nil || progress.completed.Load() != 1 {
						t.Fatalf("recovery syncs %d: %v", progress.completed.Load(), err)
					}
				}}}
			scenario.Build()(t)
		})
	}
}

// TestSyncDeadlineIdle cancels a worker blocked on an open source without needing another milestone.
func TestSyncDeadlineIdle(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		events := make(chan struct{})
		var progress syncProgress
		go func() { done <- progress.syncTraffic(ctx, nil, events, nil) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("idle worker returned %v", err)
			}
		default:
			close(events)
			t.Fatal("idle worker did not stop")
		}
	})
}

// interruptedSync cancels the worker as a real file operation returns.
type interruptedSync struct {
	*os.File
	afterWrite bool
	cancel     context.CancelFunc
	syncs      int
}

// Write injects cancellation at the write boundary when requested.
func (f *interruptedSync) Write(data []byte) (int, error) {
	n, err := f.File.Write(data)
	if f.afterWrite {
		f.cancel()
	}
	return n, err
}

// Sync injects cancellation before the worker can credit the barrier.
func (f *interruptedSync) Sync() error {
	f.syncs++
	err := f.File.Sync()
	f.cancel()
	return err
}

// TestSyncDeadlineInFlight rejects late completions and leaves the next milestone untouched.
func TestSyncDeadlineInFlight(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		afterWrite bool
		syncs      int
	}{
		{"write", true, 0}, {"barrier", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file, err := os.CreateTemp(t.TempDir(), "interrupted")
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := file.Close(); err != nil {
					t.Error(err)
				}
			}()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			target := &interruptedSync{File: file, afterWrite: tc.afterWrite, cancel: cancel}
			events := make(chan struct{}, 2)
			events <- struct{}{}
			events <- struct{}{}
			close(events)
			var progress syncProgress
			err = progress.syncTraffic(ctx, target, events, []byte{1})
			if !errors.Is(err, context.Canceled) || progress.completed.Load() != 0 || target.syncs != tc.syncs || len(events) != 1 {
				t.Fatalf("late barrier credit %d calls %d remaining %d: %v", progress.completed.Load(), target.syncs, len(events), err)
			}
			if err := progress.syncTraffic(t.Context(), file, events, []byte{1}); err != nil || progress.completed.Load() != 1 {
				t.Fatalf("recovery syncs %d: %v", progress.completed.Load(), err)
			}
		})
	}
}

// TestSyncTiming uses deterministic operation boundaries around real file writes and barriers.
func TestSyncTiming(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		count int
	}{{"one", 1}, {"soak", 400}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, err := os.CreateTemp(t.TempDir(), "blocks")
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, f.Close)
			events := make(chan struct{}, tc.count)
			for range tc.count {
				events <- struct{}{}
			}
			close(events)
			var calls int
			const writeTime, syncTime = 3 * time.Millisecond, 17 * time.Millisecond
			clock := func() time.Time {
				at := time.Unix(0, 0).Add(time.Duration(calls/4) * time.Second)
				offset := [...]time.Duration{0, writeTime, time.Second / 2, time.Second/2 + syncTime}
				calls++
				return at.Add(offset[(calls-1)%len(offset)])
			}
			progress := syncProgress{clock: clock}
			if err := progress.syncTraffic(t.Context(), f, events, []byte{1}); err != nil {
				t.Fatal(err)
			}
			if time.Duration(progress.writeNanos.Load()) != time.Duration(tc.count)*writeTime || time.Duration(progress.syncNanos.Load()) != time.Duration(tc.count)*syncTime || progress.completed.Load() != testsupport.Count(tc.count) {
				t.Fatalf("wrong timing totals: writes %d syncs %d completed %d", progress.writeNanos.Load(), progress.syncNanos.Load(), progress.completed.Load())
			}
		})
	}
}

// TestTrafficSize checks the exact competing workload beyond the 32-bit size boundary.
func TestTrafficSize(t *testing.T) {
	t.Parallel()
	const samples, block = 400, 16 << 20
	const expected = int64(samples) * block
	for _, tc := range []struct {
		name  string
		size  int64
		valid bool
	}{
		{"complete", expected, true}, {"missing byte", expected - 1, false}, {"extra byte", expected + 1, false}, {"missing file contents", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := verifyTrafficSize(tc.size, samples, block); (err == nil) != tc.valid {
				t.Fatalf("traffic size %d: %v", tc.size, err)
			}
		})
	}
}

// verifyTrafficSize checks the bytes on disk independently of the completed sync count.
func verifyTrafficSize(size int64, samples, block int) error {
	expected := int64(samples) * int64(block)
	if size != expected {
		return fmt.Errorf("competing file size %d, want %d", size, expected)
	}
	return nil
}
