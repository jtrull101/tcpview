//go:build performance

package capture

import (
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestStorageStallBudget checks both the original 321 ms stall and a modeled cluster of stalls.
func TestStorageStallBudget(t *testing.T) {
	t.Parallel()
	const rate = 105000
	const stallMillis = 321
	const cluster = 85294
	const allocation = 1152
	const bufferedFrames = (128 << 20) / allocation
	for _, tc := range []struct {
		name            string
		profile         QueueProfile
		payloadDrops    uint64
		frames, dropped int
	}{
		{"321 ms", DefaultQueue, 0, rate * stallMillis / 1000, 0},
		{"JSONL full queue and longest rejection run", DefaultQueue, 0, 70245, 20245},
		{"binary full queue and longest rejection run", DefaultQueue, 0, 69012, 19012},
		{"buffered JSONL rejection replay", BufferedQueue, 0, 70245, 0},
		{"buffered binary rejection replay", BufferedQueue, 0, 69012, 0},
		{"clustered stalls", DefaultQueue, 0, cluster, 35294},
		{"buffered clustered stalls", BufferedQueue, 0, cluster, 0},
		{"buffered first payload overflow", BufferedQueue, 1, bufferedFrames + 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frames := tc.frames
			const frameBytes = 1078
			ring := store.NewRing(1, 0)
			written := 0
			write := func(batch []store.Packet) (uint64, error) {
				for _, packet := range batch {
					if packet.Length != written {
						t.Errorf("record %d out of sequence at %d", packet.Length, written)
					}
					written++
				}
				return 0, nil
			}
			var p *Pipeline
			if tc.profile == DefaultQueue {
				p = NewPipeline(ring, write)
			} else {
				p = new(ArchiveGaps).Pipeline(ring, write, tc.profile)
			}
			start := time.Unix(0, 0)
			const interval = time.Second / rate
			for i := range frames + 1 {
				p.accept(store.Packet{Time: start.Add(time.Duration(i) * interval), Length: i, Raw: make([]byte, frameBytes, allocation)})
			}
			before := p.Progress()
			const lookback = 75000
			if frames >= lookback {
				target := frames - lookback
				stamp := start.Add(time.Duration(target) * interval)
				rows := p.Preview(nil, stamp, stamp)
				if len(rows) != 1 || rows[0].Length != target {
					t.Fatalf("pending rewind to %d returned %d rows or the wrong frame", target, len(rows))
				}
			}
			input := make(chan store.Packet)
			close(input)
			p.Run(input)
			after := p.Progress()
			accepted := frames - tc.dropped
			if before.PeakPayloadBytes != accepted*allocation || before.PeakPending != accepted || after.longestDropRun != uint64(tc.dropped) || after.payloadDrops != tc.payloadDrops || p.pendingBytes != 0 {
				t.Fatalf("stalled %+v drained %+v remaining bytes %d", before, after, p.pendingBytes)
			}
			if before.Pending != accepted || after.Pending != 0 || after.Dropped != uint64(tc.dropped) || after.Failed != 0 || (after.Loss() != nil) != (tc.dropped != 0) || written != accepted {
				t.Fatalf("stalled %+v drained %+v written %d", before, after, written)
			}
		})
	}
}

// TestStorageStallRecovery holds the first batch while the measured HDD backlog arrives.
func TestStorageStallRecovery(t *testing.T) {
	t.Parallel()
	const rate = 105000
	for _, tc := range []struct {
		name    string
		micros  int
		profile QueueProfile
		dropped int
	}{
		{"flush within budget", 397095, DefaultQueue, 0},
		{"slow flush", 714607, DefaultQueue, 25033},
		{"rotation", 569160, DefaultQueue, 9761},
		{"unlink", 496538, DefaultQueue, 2136},
		{"buffered slow flush", 714607, BufferedQueue, 0},
		{"buffered rotation", 569160, BufferedQueue, 0},
		{"buffered unlink", 496538, BufferedQueue, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const frameBytes, allocation = 1078, 1152
			arrivals := int(time.Duration(tc.micros) * time.Microsecond * rate / time.Second)
			frame := func(i int) store.Packet {
				return store.Packet{Length: i, Time: time.Unix(0, int64(i)*int64(time.Second)/rate), Raw: make([]byte, frameBytes, allocation)}
			}
			dir := t.TempDir()
			archive, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			blocked, release, resumed := make(chan struct{}), make(chan struct{}), make(chan struct{})
			written := 0
			recovered := arrivals + 1
			accepted := recovered - tc.dropped
			write := func(batch []store.Packet) (uint64, error) {
				switch written {
				case 0:
					close(blocked)
					<-release
				case 1:
					close(resumed)
				}
				for _, packet := range batch {
					want := written
					if written == accepted {
						want = recovered
					}
					if packet.Length != want {
						t.Errorf("frame %d got %d want %d", written, packet.Length, want)
					}
					written++
				}
				return archive.WriteBatch(batch)
			}
			p := new(ArchiveGaps).Pipeline(store.NewRing(1, 0), write, tc.profile)
			input := make(chan store.Packet)
			done := make(chan struct{})
			go func() { defer close(done); p.Run(input) }()
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() {
					input <- frame(0)
					input <- frame(1)
					<-blocked
					// The source channel stays idle until remediation, so each eviction is synchronous.
					for i := 2; i <= recovered; i++ {
						p.accept(frame(i))
					}
				},
				Remediate: func() {
					close(release)
					<-resumed
					input <- frame(recovered + 1)
					close(input)
					<-done
					if err := archive.Close(); err != nil {
						t.Error(err)
					}
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				stats := p.Progress()
				if stats.longestDropRun != uint64(tc.dropped) || stats.Pending != accepted || stats.Dropped != uint64(tc.dropped) || stats.payloadDrops != 0 {
					t.Fatalf("blocked %+v", stats)
				}
				at := frame(recovered).Time
				if rows := p.Preview(nil, at, at); len(rows) != 1 || rows[0].Length != recovered {
					t.Fatal("live frame unavailable during stall")
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				stats := p.Progress()
				if stats.Pending != 0 || stats.Failed != 0 || stats.Dropped != uint64(tc.dropped) || written != accepted+1 || archive.Acknowledged() != uint64(accepted+1) {
					t.Fatalf("drained %+v written %d acknowledged %d", stats, written, archive.Acknowledged())
				}
				at := frame(recovered).Time
				lastEviction := frame(recovered - 1).Time
				if p.gaps.Overlaps(lastEviction, lastEviction) != (tc.dropped > 0) || p.gaps.Overlaps(at, at) {
					t.Fatal("loss interval does not match the last stalled and first recovered evictions")
				}
				rows, err := store.NewArchiveReader(dir).Range(at, at)
				if err != nil || len(rows) != 1 || rows[0].Length != recovered || len(rows[0].Raw) != frameBytes {
					t.Fatalf("reopened recovery frame count %d error %v", len(rows), err)
				}
			}}}.Build()
			run(t)
		})
	}
}
