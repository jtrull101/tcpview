package store

import (
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestRetirementLimits checks that admission precedes unlink, even when the oldest close stalls.
func TestRetirementLimits(t *testing.T) {
	t.Parallel()
	const limit = 64 << 20
	for _, tc := range []struct {
		name    string
		sizes   []int64
		next    int64
		replace bool
		resized int64
	}{
		{"replacement during wait", []int64{limit}, 1, true, 0},
		{"grow to limit", []int64{limit}, 1, false, limit},
		{"grow beyond limit", []int64{limit}, 1, false, limit + 1},
		{"shrink below limit", []int64{limit}, limit + 1, false, 1},
		{"two files", []int64{1, 1}, 1, false, 0},
		{"exact bytes", []int64{limit}, 1, false, 0},
		{"split bytes", []int64{limit / 2, limit / 2}, 1, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				a := &Archive{retired: newRetirement(), closeEvicted: func(f *os.File) error { <-release; return f.Close() }}
				start := func(size int64) (string, <-chan error) {
					f, err := os.CreateTemp(dir, "segment")
					if err != nil {
						t.Fatal(err)
					}
					if err := errors.Join(f.Truncate(size), f.Close()); err != nil {
						t.Fatal(err)
					}
					done := make(chan error, 1)
					go func() { done <- a.evictSegment(f.Name()) }()
					synctest.Wait()
					return f.Name(), done
				}
				var reserved int64
				for _, size := range tc.sizes {
					path, done := start(size)
					select {
					case err := <-done:
						if err != nil {
							t.Fatal(err)
						}
					default:
						close(release)
						t.Fatal("writer waited within budget")
					}
					reserved += size
					if a.retired.bytes != reserved {
						t.Errorf("reserved %d bytes, want %d", a.retired.bytes, reserved)
					}
					if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("still linked: %v", err)
					}
				}
				path, done := start(tc.next)
				if _, err := os.Stat(path); err != nil {
					t.Errorf("over-budget unlink: %v", err)
				}
				if tc.resized != 0 {
					if err := os.Truncate(path, tc.resized); err != nil {
						t.Fatal(err)
					}
				}
				if tc.replace {
					if err := os.Rename(path, path+".original"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, nil, 0600); err != nil {
						t.Fatal(err)
					}
				}
				close(release)
				if tc.replace {
					if err := <-done; !errors.Is(err, os.ErrNotExist) {
						t.Errorf("stale eviction returned %v", err)
					}
					if _, err := os.Stat(path); err != nil {
						t.Errorf("replacement removed: %v", err)
					}
					if err := a.Close(); err != nil {
						t.Fatal(err)
					}
					return
				}
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if tc.resized != 0 {
					want := tc.resized
					if want > limit {
						want = 0
					}
					if a.retired.bytes != want {
						t.Errorf("reserved %d after resize to %d, want %d", a.retired.bytes, tc.resized, want)
					}
				}
				if err := a.Close(); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

// TestRetirementFailures verifies that delayed errors survive eviction filtering and clear on recovery.
func TestRetirementFailures(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		size     int64
		shutdown bool
	}{
		{"next write", 1, false}, {"shutdown", 1, true}, {"oversize", 64<<20 + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := NewArchive(ArchiveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.CreateTemp(dir, "old")
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(f.Truncate(tc.size), f.Close()); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
					Inject:    func() { a.closeEvicted = func(f *os.File) error { return errors.Join(f.Close(), os.ErrNotExist) } },
					Remediate: func() { a.closeEvicted = (*os.File).Close },
				}}, During: []func(*testing.T){func(t *testing.T) {
					err := a.evictSegment(f.Name())
					synctest.Wait()
					if tc.size > 64<<20 {
						if !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("synchronous error = %v", err)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					if tc.shutdown {
						err = a.Close()
					} else {
						var failed uint64
						failed, err = a.WriteBatch([]Packet{{}, {}})
						if failed != 2 || a.Acknowledged() != 0 {
							t.Fatalf("failed %d acknowledged %d", failed, a.Acknowledged())
						}
					}
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("late error = %v", err)
					}
				}}, After: []func(*testing.T){func(t *testing.T) {
					if err := errors.Join(a.Write(Packet{}), a.Close()); err != nil {
						t.Fatal(err)
					}
					if a.Acknowledged() != 1 || a.retired.count != 0 || a.retired.bytes != 0 {
						t.Fatalf("unexpected recovery: %d %+v", a.Acknowledged(), a.retired)
					}
				}}}.Build()
				run(t)
			})
		})
	}
}

// TestRetirementAccounting checks out-of-order completion and one-shot error delivery without disk I/O.
func TestRetirementAccounting(t *testing.T) {
	t.Parallel()
	r := newRetirement()
	if cap(r.done) != 2 {
		t.Fatalf("completion capacity %d", cap(r.done))
	}
	r.count, r.bytes = 2, 9
	r.done <- closeResult{size: 7, err: os.ErrPermission}
	if err := r.report(); !errors.Is(err, os.ErrPermission) || r.count != 1 || r.bytes != 2 {
		t.Fatalf("first completion %+v: %v", r, err)
	}
	r.done <- closeResult{size: 2}
	if err := r.report(); err != nil || r.count != 0 || r.bytes != 0 {
		t.Fatalf("second completion %+v: %v", r, err)
	}
}

// TestRetirementDefaultPair checks two real default segments can close concurrently under the byte limit.
func TestRetirementDefaultPair(t *testing.T) {
	t.Parallel()
	const segment = 32 << 20
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"binary", true}, {"jsonl", false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := NewArchive(ArchiveOptions{Dir: dir, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			frame := archivePacket(time.Unix(1, 0).UTC(), "default pair")
			frame.Raw = make([]byte, 4096)
			encoded, err := a.encode(frame)
			if err != nil || segment%len(encoded) == 0 {
				t.Fatalf("need a crossing record: %d bytes, %v", len(encoded), err)
			}
			frames := make([]Packet, 2*(segment/len(encoded)+1)+1)
			for i := range frames {
				frames[i] = frame
			}
			if failed, err := a.WriteBatch(frames); err != nil || failed != 0 {
				t.Fatalf("write %d failures: %v", failed, err)
			}
			files, err := listArchiveFiles(dir)
			if err != nil || len(files) != 3 {
				t.Fatalf("got %d files: %v", len(files), err)
			}
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				a := &Archive{retired: newRetirement()}
				a.closeEvicted = func(f *os.File) error { <-release; return f.Close() }
				for i, f := range files[:2] {
					done := make(chan error, 1)
					go func() { done <- a.evictSegment(f.path) }()
					synctest.Wait()
					select {
					case err := <-done:
						if err != nil {
							close(release)
							t.Fatal(err)
						}
					default:
						close(release)
						if err := <-done; err != nil {
							t.Error(err)
						}
						t.Fatalf("eviction %d blocked with files of %d and %d bytes", i+1, files[0].size, files[1].size)
					}
				}
				if a.retired.count != 2 || a.retired.bytes > 2*segment {
					t.Errorf("reserved %d files, %d bytes", a.retired.count, a.retired.bytes)
				}
				close(release)
				a.retired.collect(a.retired.count)
				if err := a.retired.report(); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}
