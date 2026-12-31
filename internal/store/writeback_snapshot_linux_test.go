package store

import (
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestHDDStalledSnapshot keeps the pending batch out of the disk prefix while the writer is blocked.
func TestHDDStalledSnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		count int
	}{
		{"extend partial group", recordsPerGroup - 1},
		{"start new group", recordsPerGroup},
		{"extend second group", recordsPerGroup + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				checkStalledSnapshot(t, dir, tc.count)
			})
		})
	}
}

// checkStalledSnapshot blocks after flush so both the index and the file already contain the pending record.
func checkStalledSnapshot(t *testing.T, dir string, count int) {
	t.Helper()
	session := NewArchiveSession()
	a, err := NewArchive(ArchiveOptions{Binary: true, HDD: true, Dir: dir, Session: session})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, a.Close)
	reader := session.Reader(dir)
	at := time.Unix(1, 0)
	frames := make([]Packet, count)
	for i := range frames {
		frames[i] = archivePacket(at, "committed")
	}
	if failed, err := a.WriteBatch(frames); failed != 0 || err != nil {
		t.Fatal(failed, err)
	}
	const stripe = 8 << 20
	pending := []Packet{archivePacket(at, "pending")}
	pending[0].Raw = make([]byte, stripe)
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	request := a.request
	var frozen func(time.Time, time.Time) ([]Packet, error)
	var result error
	fault := chaos.Fault{
		Inject: func() {
			a.request = func(f *os.File, offset, length int64) error {
				close(entered)
				<-release
				return request(f, offset, length)
			}
			go func() { _, err := a.WriteBatch(pending); done <- err }()
		},
		Remediate: func() { close(release); result = <-done; a.request = request },
	}
	checkPrefix := func(t *testing.T) {
		t.Helper()
		rows, err := frozen(at, at)
		if err != nil || len(rows) != count || rows[count-1].Summary != "committed" {
			t.Fatalf("prefix %d want %d: %v", len(rows), count, err)
		}
	}
	scenario := chaos.Builder{
		Name:   "range submission stalled after flush",
		Faults: []chaos.Fault{fault},
		During: []func(*testing.T){func(t *testing.T) {
			synctest.Wait()
			select {
			case <-entered:
			default:
				t.Fatal("writeback did not start")
			}
			frozen = reader.PendingSnapshot(pending)
			if frozen == nil {
				t.Fatal("missing committed prefix")
			}
			checkPrefix(t)
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if result != nil || a.Acknowledged() != testsupport.Count(count+1) {
				t.Fatal(result, a.Acknowledged())
			}
			if reader.PendingSnapshot(pending) != nil {
				t.Fatal("pending boundary still active")
			}
			checkPrefix(t)
			rows, err := reader.Range(at, at)
			if err != nil || len(rows) != count+1 || rows[count].Summary != "pending" || len(rows[count].Raw) != stripe {
				t.Fatalf("recovered %d: %v", len(rows), err)
			}
		}},
	}.Build()
	scenario(t)
}
