package store

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestHDDRequests checks range selection and exact queue boundaries.
func TestHDDRequests(t *testing.T) {
	t.Parallel()
	const stripe = 8 << 20
	for _, tc := range []struct {
		name         string
		size, offset int64
		pending      int
		want         bool
	}{
		{"short", stripe - 1, 0, 0, false},
		{"exact", stripe, 0, 3071, true},
		{"pressure", stripe, 0, 3072, false},
		{"overload", stripe * 3, 0, 125128, false},
		{"second short", 2*stripe - 1, stripe, 0, false},
		{"second exact", 2 * stripe, stripe, 0, true},
		{"one per batch", 3 * stripe, 0, 1, true},
		{"one byte below catch-up", 5*stripe - 1, stripe, 3072, false},
		{"exact catch-up", 5 * stripe, stripe, 3072, true},
		{"last catch-up slot", 5 * stripe, stripe, 11999, true},
		{"catch-up threshold", 5 * stripe, stripe, 12000, false},
		{"observed slow request backlog", 5 * stripe, stripe, 19812, false},
		{"previous catch-up slot", 5 * stripe, stripe, 23999, false},
		{"large range under pressure", 16 * stripe, 2 * stripe, 23999, false},
		{"catch-up blocked", 5 * stripe, stripe, 24000, false},
		{"large deferred range", 16 * stripe, 2 * stripe, 11999, true},
		{"full queue defers large range", 16 * stripe, 2 * stripe, 125128, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			a := Archive{curBytes: tc.size, submitted: tc.offset, request: func(f *os.File, offset, length int64) error {
				calls++
				if offset != tc.offset || length != stripe {
					t.Fatalf("request %d %d", offset, length)
				}
				return nil
			}}
			if err := a.writeback(tc.pending); err != nil {
				t.Fatal(err)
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

// TestHDDRecovery exercises failed submission, retained offset and rotation on a real filesystem.
func TestHDDRecovery(t *testing.T) {
	t.Parallel()
	const stripe = 8 << 20
	a, err := NewArchive(ArchiveOptions{Dir: t.TempDir(), Binary: true, HDD: true, MaxTotalBytes: 2 * stripe})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.opts.MaxFileBytes != 2*stripe {
		t.Fatal(a.opts.MaxFileBytes)
	}
	frame := archivePacket(time.Unix(1, 0), "disk")
	frame.Raw = make([]byte, stripe)
	small := archivePacket(frame.Time, "small")
	if failed, err := a.WriteQueued([]Packet{frame}, 3072); failed != 0 || err != nil || a.submitted != 0 {
		t.Fatal(failed, err, a.submitted)
	}
	writeArchiveFile(t, a.opts.Dir, time.Unix(0, 0), strings.Repeat(" ", stripe))
	original := a.request
	fault := errors.New("writeback failure")
	scenario := chaos.Builder{Name: "writeback unavailable", Faults: []chaos.Fault{{Inject: func() { a.request = func(*os.File, int64, int64) error { return fault } }, Remediate: func() { a.request = original }}},
		During: []func(*testing.T){func(t *testing.T) {
			if failed, err := a.WriteQueued([]Packet{small, small}, 3071); failed != 2 || !errors.Is(err, fault) || a.Acknowledged() != 1 || a.submitted != 0 {
				t.Fatal(failed, err, a.Acknowledged(), a.submitted)
			}
			if n, err := a.TotalBytes(); err != nil || n > 2*stripe {
				t.Fatal("retention after writeback error", n, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if err := a.Write(small); err != nil || a.Acknowledged() != 2 || a.submitted != stripe {
				t.Fatal(err, a.Acknowledged(), a.submitted)
			}
			old := a.curPath
			if err := a.Write(frame); err != nil || a.curPath == old || a.submitted != stripe {
				t.Fatal(err, a.curPath, a.submitted)
			}
			if n, err := a.TotalBytes(); err != nil || n > 2*stripe {
				t.Fatal(n, err)
			}
		}}}.Build()
	scenario(t)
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
	if _, err := a.WriteQueued([]Packet{p}, 3072); err != nil {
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
