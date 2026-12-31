package store

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// fixedPending models constant pressure during one batch.
func fixedPending(n int) func() int { return func() int { return n } }

// TestHDDRequests checks range selection and exact queue boundaries.
func TestHDDRequests(t *testing.T) {
	t.Parallel()
	const (
		stripe   = 8 << 20
		segment  = 129 << 20
		boundary = segment - 2*stripe
	)
	for _, tc := range []struct {
		name                   string
		size, offset, capBytes int64
		pending                int
		want                   bool
	}{
		{"short", stripe - 1, 0, 0, 0, false},
		{"exact", stripe, 0, 0, 3071, true},
		{"pressure", stripe, 0, 0, 3072, false},
		{"overload", stripe * 3, 0, 0, 125128, false},
		{"second short", 2*stripe - 1, stripe, 0, 0, false},
		{"second exact", 2 * stripe, stripe, 0, 0, true},
		{"one per batch", 3 * stripe, 0, 0, 1, true},
		{"one byte below catch-up", 5*stripe - 1, stripe, 0, 3072, false},
		{"exact catch-up", 5 * stripe, stripe, 0, 3072, true},
		{"last catch-up slot", 5 * stripe, stripe, 0, 11999, true},
		{"catch-up threshold", 5 * stripe, stripe, 0, 12000, false},
		{"observed slow request backlog", 5 * stripe, stripe, 0, 19812, false},
		{"previous catch-up slot", 5 * stripe, stripe, 0, 23999, false},
		{"large range under pressure", 16 * stripe, 2 * stripe, 0, 23999, false},
		{"catch-up blocked", 5 * stripe, stripe, 0, 24000, false},
		{"large deferred range", 16 * stripe, 2 * stripe, 0, 11999, true},
		{"full queue defers large range", 16 * stripe, 2 * stripe, 0, 125128, false},
		{"one byte before final ranges", boundary - 1, 13 * stripe, segment, 3072, false},
		{"exactly two ranges free", boundary, 13 * stripe, segment, 3072, false},
		{"inside final ranges", boundary + 1, 13 * stripe, segment, 3072, true},
		{"near rotation last slot", boundary + 1, 13 * stripe, segment, 11999, true},
		{"near rotation limit", boundary + 1, 13 * stripe, segment, 12000, false},
		{"near rotation saturated", boundary + 1, 13 * stripe, segment, 125128, false},
		{"short last range", 16*stripe - 1, 15 * stripe, segment, 11999, false},
		{"last complete range", 16 * stripe, 15 * stripe, segment, 11999, true},
		{"one of two near rotation", 16 * stripe, 14 * stripe, segment, 11999, true},
		{"smallest eligible segment", 3 * stripe, 2 * stripe, 4*stripe + 1, 11999, true},
		{"small segment pressure", 3 * stripe, 2 * stripe, 4 * stripe, 3072, false},
		{"small segment idle", 3 * stripe, 2 * stripe, 4 * stripe, 3071, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			a := Archive{opts: ArchiveOptions{MaxFileBytes: tc.capBytes}, curBytes: tc.size, submitted: tc.offset}
			a.request = func(f *os.File, offset, length int64) error {
				calls++
				if offset != tc.offset || length != stripe {
					t.Fatalf("request %d %d", offset, length)
				}
				return nil
			}
			samples := 0
			if err := a.writeback(func() int {
				samples++
				return tc.pending
			}); err != nil {
				t.Fatal(err)
			}
			if samples > 1 || (samples == 1) != (tc.size-tc.offset >= stripe) {
				t.Fatalf("sampled pressure %d times with %d bytes available", samples, tc.size-tc.offset)
			}
			want := tc.offset
			if tc.want {
				want += stripe
			}
			if calls > 1 || (calls == 1) != tc.want || a.submitted != want {
				t.Fatalf("calls %d submitted %d want %d", calls, a.submitted, want)
			}
		})
	}
}

// TestHDDPressureAfterFlush makes the queue cross each limit as the last buffered bytes reach the file.
func TestHDDPressureAfterFlush(t *testing.T) {
	t.Parallel()
	const stripe = 8 << 20
	for _, tc := range []struct {
		name           string
		stripes, limit int
		maxTotal       int64
	}{
		{"regular", 1, 3072, 0},
		{"catch-up", 4, 12000, 0},
		{"near rotation", 3, 12000, 4*stripe + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Binary: true, HDD: true, MaxTotalBytes: tc.maxTotal})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			small := archivePacket(time.Unix(1, 0), "pressure")
			encoded, err := encodeBinary(nil, &small, false)
			if err != nil {
				t.Fatal(err)
			}
			// Leave the file a few bytes short of the boundary. Only the next
			// buffered record's flush can change the pressure observation.
			large := small
			large.Raw = make([]byte, stripe-len(encoded)+len(small.Raw)-1)
			for range tc.stripes {
				if failed, err := a.WriteQueued([]Packet{large}, fixedPending(tc.limit)); err != nil || failed != 0 {
					t.Fatal(failed, err)
				}
			}
			if a.submitted != 0 || a.curBytes != int64(tc.stripes*(stripe-1)) {
				t.Fatalf("unexpected setup: %d submitted, %d written", a.submitted, a.curBytes)
			}
			pending := func() int {
				info, err := a.cur.Stat()
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() >= int64(tc.stripes*stripe) {
					return tc.limit
				}
				return tc.limit - 1
			}
			requests := 0
			a.request = func(_ *os.File, offset, length int64) error {
				requests++
				if offset != 0 || length != stripe {
					t.Fatalf("wrong deferred range: %d, %d", offset, length)
				}
				return nil
			}
			if failed, err := a.WriteQueued([]Packet{small}, pending); err != nil || failed != 0 {
				t.Fatal(failed, err)
			}
			if pending() != tc.limit || requests != 0 || a.submitted != 0 {
				t.Fatalf("writeback used stale pressure: %d requests, %d submitted", requests, a.submitted)
			}
			if failed, err := a.WriteQueued([]Packet{small}, fixedPending(tc.limit-1)); err != nil || failed != 0 {
				t.Fatal(failed, err)
			}
			if requests != 1 || a.submitted != stripe || a.Acknowledged() != testsupport.Count(tc.stripes+2) {
				t.Fatalf("recovery: %d requests, %d submitted, %d acknowledged", requests, a.submitted, a.Acknowledged())
			}
		})
	}
}

// TestHDDRecovery exercises failed submission, retained offset and rotation on a real filesystem.
func TestHDDRecovery(t *testing.T) {
	t.Parallel()
	const stripe = 8 << 20
	for _, tc := range []struct {
		name        string
		capBytes    int64
		seed, limit int
	}{
		{"small segment", 2 * stripe, 1, 3072},
		{"near rotation", 4*stripe + 1, 3, 12000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Binary: true, HDD: true, MaxTotalBytes: tc.capBytes})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			if a.opts.MaxFileBytes != tc.capBytes {
				t.Fatal(a.opts.MaxFileBytes)
			}
			frame := archivePacket(time.Unix(1, 0), "disk")
			frame.Raw = make([]byte, stripe)
			small := archivePacket(frame.Time, "small")
			var submitted int64
			for i := range tc.seed {
				pending := tc.limit
				if i == 0 && tc.seed > 1 {
					// Submit the first range to catch a retry that restarts from zero.
					pending, submitted = 0, stripe
				}
				if failed, err := a.WriteQueued([]Packet{frame}, fixedPending(pending)); failed != 0 || err != nil || a.submitted != submitted {
					t.Fatal(failed, err, a.submitted)
				}
			}
			previous := testsupport.Count(tc.seed)
			eligible := fixedPending(tc.limit - 1)
			writeArchiveFile(t, a.opts.Dir, time.Unix(0, 0), strings.Repeat(" ", stripe))
			original := a.request
			fault := errors.New("writeback failure")
			scenario := chaos.Builder{Name: "writeback unavailable", Faults: []chaos.Fault{{Inject: func() { a.request = func(*os.File, int64, int64) error { return fault } }, Remediate: func() { a.request = original }}},
				During: []func(*testing.T){func(t *testing.T) {
					if failed, err := a.WriteQueued([]Packet{small, small}, eligible); failed != 2 || !errors.Is(err, fault) || a.Acknowledged() != previous || a.submitted != submitted {
						t.Fatal(failed, err, a.Acknowledged(), a.submitted)
					}
					if n, err := a.TotalBytes(); err != nil || n > tc.capBytes {
						t.Fatal("retention after writeback error", n, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if failed, err := a.WriteQueued([]Packet{small}, eligible); failed != 0 || err != nil || a.Acknowledged() != previous+1 || a.submitted != submitted+stripe {
						t.Fatal(failed, err, a.Acknowledged(), a.submitted)
					}
					old := a.curPath
					if err := a.Write(frame); err != nil || a.curPath == old || a.submitted != stripe || a.Acknowledged() != previous+2 {
						t.Fatal(err, a.curPath, a.submitted)
					}
					if n, err := a.TotalBytes(); err != nil || n > tc.capBytes {
						t.Fatal(n, err)
					}
				}}}.Build()
			scenario(t)
		})
	}
}

// TestHDDClosed skips pending ranges once their descriptor has been released.
func TestHDDClosed(t *testing.T) {
	t.Parallel()
	a, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), HDD: true, Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	if !a.HDD() || a.opts.MaxFileBytes != 129<<20 {
		t.Fatal(a.opts)
	}
	p := archivePacket(time.Unix(1, 0), "pending")
	p.Raw = make([]byte, 8<<20)
	if _, err := a.WriteQueued([]Packet{p}, fixedPending(3072)); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WriteBatch(nil); err != nil {
		t.Fatal(err)
	}
}

// TestHDDFormat rejects text before creating storage.
func TestHDDFormat(t *testing.T) {
	t.Parallel()
	if _, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), HDD: true}); err == nil {
		t.Fatal("accepted text archive")
	}
}

// TestArchiveReplacementDuringFlush moves the active path after the batch reaches its handle.
func TestArchiveReplacementDuringFlush(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		parent bool
	}{
		{"parent moved before retention", true},
		{"segment moved before retention", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := NewArchive(ArchiveOptions{Dir: dir, Binary: true, HDD: true})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			at := time.Unix(1700000000, 0)
			large := archivePacket(at, "in progress")
			const stripe = 8 << 20
			large.Raw = make([]byte, stripe)
			large.Length = stripe
			var moved string
			send := writer.request
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() {
					writer.request = func(f *os.File, _, _ int64) error {
						moved = f.Name()
						if tc.parent {
							moved = dir
						}
						return os.Rename(moved, moved+".saved")
					}
				},
				Remediate: func() {
					writer.request = send
					if err := os.Rename(moved+".saved", moved); err != nil {
						t.Fatal(err)
					}
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				if err := writer.Write(large); !errors.Is(err, os.ErrNotExist) || writer.Acknowledged() != 0 || moved == "" {
					t.Errorf("detached batch acknowledged: %v", err)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if err := writer.Write(archivePacket(at, "next")); err != nil || writer.Acknowledged() != 1 {
					t.Errorf("recovered write: %v", err)
				}
				got, err := writer.HistoricalReader().Range(at, at)
				if err != nil || len(got) != 2 || got[0].Summary != "in progress" || got[1].Summary != "next" {
					t.Errorf("flushed and recovered records: %d, %v", len(got), err)
				}
			}}}.Build()
			run(t)
		})
	}
}
