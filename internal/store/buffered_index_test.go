package store

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// pausedFlush exposes the previous file boundary and then an incomplete next record.
type pausedFlush struct {
	file          *os.File
	ready, resume chan struct{}
}

// Write leaves one byte visible before completing the flush.
func (p pausedFlush) Write(data []byte) (int, error) {
	p.ready <- struct{}{}
	<-p.resume
	n, err := p.file.Write(data[:1])
	p.ready <- struct{}{}
	<-p.resume
	if err != nil {
		return n, err
	}
	m, err := p.file.Write(data[1:])
	return n + m, err
}

// TestBufferedIndex checks the exact snapshot during a stalled flush, a partial write and recovery.
func TestBufferedIndex(t *testing.T) {
	t.Parallel()
	for _, binary := range []bool{false, true} {
		for _, count := range []int{1, recordsPerGroup, recordsPerGroup + 1} {
			t.Run(fmt.Sprintf("binary=%t/count=%d", binary, count), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				session := NewArchiveSession()
				a, err := NewArchive(ArchiveOptions{Dir: dir, Session: session, Binary: binary})
				if err != nil {
					t.Fatal(err)
				}
				defer testsupport.Cleanup(t, a.Close)
				at := time.Unix(1700000000, 0)
				packets := make([]Packet, count)
				for i := range packets {
					packets[i] = archivePacket(at, "visible")
				}
				if failed, err := a.WriteBatch(packets); err != nil || failed != 0 {
					t.Fatal(failed, err)
				}
				reader := session.Reader(dir)
				previous := a.curBytes
				pause := pausedFlush{file: a.cur, ready: make(chan struct{}), resume: make(chan struct{})}
				a.curBuf.Reset(pause)
				done := make(chan error, 1)
				var frozen func(time.Time, time.Time) ([]Packet, error)
				run := chaos.Builder{Name: "stalled segment flush", Faults: []chaos.Fault{{
					Inject: func() { go func() { done <- a.Write(archivePacket(at, "next")) }(); <-pause.ready },
					Remediate: func() {
						close(pause.resume)
						if err := <-done; err != nil {
							t.Fatal(err)
						}
						a.curBuf.Reset(a.cur)
					},
				}}, During: []func(*testing.T){func(t *testing.T) {
					frozen = reader.IndexedSnapshot()
					if frozen == nil {
						t.Error("lost complete index during flush")
					} else if got, err := frozen(at, at); err != nil || len(got) != count {
						t.Errorf("visible %d: %v", len(got), err)
					}
					pause.resume <- struct{}{}
					<-pause.ready
					if reader.IndexedSnapshot() != nil {
						t.Error("accepted a partial record")
					}
				}}, After: []func(*testing.T){func(t *testing.T) {
					if frozen != nil {
						if got, err := frozen(at, at); err != nil || len(got) != count {
							t.Errorf("deferred %d: %v", len(got), err)
						}
					}
					read := reader.IndexedSnapshot()
					if read == nil {
						t.Fatal("missing restored index")
					}
					if got, err := read(at, at); err != nil || len(got) != count+1 || got[count].Summary != "next" {
						t.Fatalf("restored %d: %v", len(got), err)
					}
				}}}.Build()
				run(t)
				if err := a.cur.Truncate(previous); err != nil {
					t.Fatal(err)
				}
				if reader.IndexedSnapshot() != nil {
					t.Fatal("reused expired batch boundary after truncation")
				}
			})
		}
	}
}
