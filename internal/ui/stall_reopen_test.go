//go:build performance

package ui

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const (
	// Model the observed peak and longest consecutive rejection run together.
	stallRecords     = 125_113 + 76_055
	stallHeaderBytes = 42
	stallAllocation  = 1152
)

// stalledDatagram gives each record its own touched payload and summary.
func stalledDatagram(i int) store.Packet {
	frame := samplePacket(1)
	frame.Time = time.Unix(0, int64(i)*int64(time.Second)/offeredRate).UTC()
	frame.Proto = store.ProtoUDP
	frame.Length = stallHeaderBytes + frameBytes
	frame.Raw = make([]byte, frame.Length, stallAllocation)
	entropyUDP.fill((*[frameBytes]byte)(frame.Raw[stallHeaderBytes:]), testsupport.Count(i))
	frame.Summary = frame.String()
	return frame
}

// TestStalledArchiveReopen checks every payload after recovery, independently of writer counts.
func TestStalledArchiveReopen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: tc.binary, Session: store.NewArchiveSession()})
			if err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) { drainStalledArchive(t, writer) })
			reader := store.NewArchiveReader(dir)
			count, err := entropyUDP.verifyRetainedUDP(reader, stalledDatagram(0).Time, stalledDatagram(stallRecords-1).Time, stallRecords)
			if err != nil || count != stallRecords {
				t.Fatalf("reopened %d of %d: %v", count, stallRecords, err)
			}
		})
	}
}

// drainStalledArchive holds disk writes until the input has closed and preview has been checked.
func drainStalledArchive(t *testing.T, writer *store.Archive) {
	t.Helper()
	release := make(chan struct{})
	input := make(chan store.Packet)
	done := make(chan struct{})
	pipeline := new(capture.ArchiveGaps).Pipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
		<-release
		return writer.WriteBatch(batch)
	}, capture.LargeQueue)
	scenario := chaos.Builder{
		Name: "writer blocked through source shutdown",
		Faults: []chaos.Fault{{
			Inject: func() {
				go func() { defer close(done); pipeline.Run(input) }()
				// The final frame stays in the live ring.
				for i := range stallRecords + 1 {
					input <- stalledDatagram(i)
				}
				close(input)
				synctest.Wait()
			},
			Remediate: func() {
				close(release)
				<-done
				if err := writer.Close(); err != nil {
					t.Error(err)
				}
			},
		}},
		During: []func(*testing.T){func(t *testing.T) {
			stats := pipeline.Progress()
			if stats.Pending != stallRecords || stats.PendingPayloadBytes != stallRecords*stallAllocation || stats.PeakPayloadBytes != stallRecords*stallAllocation || stats.Dropped != 0 || writer.Acknowledged() != 0 {
				t.Fatalf("blocked archive: %+v", stats)
			}
			const target = stallRecords - 75_000
			at := stalledDatagram(target).Time
			rows := pipeline.Preview(nil, at, at)
			if len(rows) != 1 || len(rows[0].Raw) != stallHeaderBytes+frameBytes || !entropyUDP.matches(rows[0].Raw[stallHeaderBytes:], target) {
				t.Fatal("missing or incorrect pending datagram")
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			stats := pipeline.Progress()
			if stats.Loss() != nil || stats.Pending != 0 || stats.PendingPayloadBytes != 0 || writer.Acknowledged() != stallRecords {
				t.Fatalf("drained archive: %+v, acknowledged %d", stats, writer.Acknowledged())
			}
		}},
	}
	scenario.Build()(t)
}
