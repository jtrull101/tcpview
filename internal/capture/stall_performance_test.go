//go:build performance

package capture

import (
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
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
			payload := stallPayloads(frames + 1)
			ring := store.NewRing(1, 0)
			written := 0
			write := func(batch []store.Packet) (uint64, error) {
				for _, packet := range batch {
					if packet.Length != written {
						t.Errorf("record %d out of sequence at %d", packet.Length, written)
					}
					if len(packet.Raw) != frameBytes || cap(packet.Raw) != allocation || &packet.Raw[0] != &payload(written)[0] {
						t.Errorf("unexpected payload for record %d", written)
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
				p.accept(store.Packet{Time: start.Add(time.Duration(i) * interval), Length: i, Raw: payload(i)})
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
			if before.PendingPayloadBytes != accepted*allocation || before.PeakPayloadBytes != accepted*allocation || before.PeakPending != accepted || after.longestDropRun != testsupport.Count(tc.dropped) || after.payloadDrops != tc.payloadDrops || after.PendingPayloadBytes != 0 {
				t.Fatalf("stalled %+v drained %+v remaining bytes %d", before, after, after.PendingPayloadBytes)
			}
			if before.Pending != accepted || after.Pending != 0 || after.Dropped != testsupport.Count(tc.dropped) || after.Failed != 0 || (after.Loss() != nil) != (tc.dropped != 0) || written != accepted {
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
			recovered := arrivals + 1
			payload := stallPayloads(recovered + 2)
			frame := func(i int) store.Packet {
				return store.Packet{Length: i, Time: time.Unix(0, int64(i)*int64(time.Second)/rate), Raw: payload(i)}
			}
			dir := t.TempDir()
			archive, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			blocked, release, resumed := make(chan struct{}), make(chan struct{}), make(chan struct{})
			written := 0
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
					if len(packet.Raw) != frameBytes || cap(packet.Raw) != allocation || &packet.Raw[0] != &payload(want)[0] {
						t.Errorf("unexpected recovery payload for frame %d", want)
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
				if stats.longestDropRun != testsupport.Count(tc.dropped) || stats.Pending != accepted || stats.Dropped != testsupport.Count(tc.dropped) || stats.payloadDrops != 0 {
					t.Fatalf("blocked %+v", stats)
				}
				at := frame(recovered).Time
				if rows := p.Preview(nil, at, at); len(rows) != 1 || rows[0].Length != recovered {
					t.Fatal("live frame unavailable during stall")
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				stats := p.Progress()
				if stats.Pending != 0 || stats.Failed != 0 || stats.Dropped != testsupport.Count(tc.dropped) || written != accepted+1 || archive.Acknowledged() != testsupport.Count(accepted+1) {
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

// TestStorageStallBurst models full and partial batches blocked during shared HDD overflow.
func TestStorageStallBurst(t *testing.T) {
	t.Parallel()
	const (
		waiting        = 125_000
		jsonDrops      = 33_914
		binaryDrops    = 75_567
		binaryBatch    = 38
		jsonStallBatch = 113
		jsonStallDrops = 76_055
		// Shared full replay lost two runs during a range submission and a batch flush.
		requestDrops = 6_887
		flushDrops   = 117_721
		frameBytes   = 1066
		markerRange  = 1 << 8
		lookback     = 75_000
	)
	for _, tc := range []struct {
		name                   string
		profile                QueueProfile
		inFlight, burst, drops int
	}{
		{"buffered overflows", BufferedQueue, ArchiveBatchSize, jsonDrops, jsonDrops},
		{"buffered binary gap", BufferedQueue, binaryBatch, binaryDrops, binaryDrops},
		{"large absorbs burst", LargeQueue, ArchiveBatchSize, jsonDrops, 0},
		{"large absorbs binary burst", LargeQueue, binaryBatch, binaryDrops, 0},
		{"buffered JSONL partial batch gap", BufferedQueue, jsonStallBatch, jsonStallDrops, jsonStallDrops},
		{"buffered shared full writeback", BufferedQueue, ArchiveBatchSize, requestDrops, requestDrops},
		{"large shared full writeback", LargeQueue, ArchiveBatchSize, requestDrops, 0},
		{"buffered shared full flush", BufferedQueue, ArchiveBatchSize, flushDrops, flushDrops},
		{"large shared full flush", LargeQueue, ArchiveBatchSize, flushDrops, 0},
		{"large absorbs partial JSONL burst", LargeQueue, jsonStallBatch, jsonStallDrops, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			written := 0
			arrivals := tc.inFlight + waiting + tc.burst
			accepted := arrivals - tc.drops
			stamp := func(i int) time.Time { return time.Unix(0, int64(i)) }
			payload := burstPayloads()
			frame := func(i int) store.Packet {
				return store.Packet{Time: stamp(i), Raw: payload(i), Length: frameBytes}
			}
			p := new(ArchiveGaps).Pipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
				for _, pkt := range batch {
					want := written
					if written == accepted {
						want = arrivals
					}
					if !pkt.Time.Equal(stamp(want)) || len(pkt.Raw) != frameBytes || cap(pkt.Raw) != frameBytes || pkt.Raw[0] != testsupport.Uint8(want%markerRange) {
						t.Errorf("record %d out of order at %v", want, pkt.Time)
						break
					}
					written++
				}
				return 0, nil
			}, tc.profile)
			for i := range tc.inFlight + 1 {
				p.accept(frame(i))
			}
			batch := make([]store.Packet, tc.inFlight)
			for i := range batch {
				batch[i] = queuedFrame(t, p)
			}
			scenario := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() {
					for i := tc.inFlight + 1; i <= arrivals; i++ {
						p.accept(frame(i))
					}
				},
				Remediate: func() {
					p.persist(batch)
					// Drain before admitting the first recovered eviction.
					p.persist([]store.Packet{queuedFrame(t, p)})
					p.accept(frame(arrivals + 1))
					input := make(chan store.Packet)
					close(input)
					p.Run(input)
				},
			}},
				During: []func(*testing.T){func(t *testing.T) {
					stats := p.Progress()
					if stats.Pending != accepted || stats.PendingPayloadBytes != accepted*frameBytes || stats.PeakPayloadBytes != accepted*frameBytes || stats.Dropped != testsupport.Count(tc.drops) || stats.longestDropRun != testsupport.Count(tc.drops) || stats.payloadDrops != 0 {
						t.Fatalf("burst accounting %+v", stats)
					}
					at := stamp(arrivals - lookback)
					rows := p.Preview(nil, at, at)
					if arrivals-lookback >= accepted {
						if len(rows) != 0 || !p.gaps.Overlaps(at, at) {
							t.Fatalf("missing gap at %v, preview returned %d rows", at, len(rows))
						}
					} else if len(rows) != 1 || !rows[0].Time.Equal(at) {
						t.Fatalf("preview at %v returned %d rows", at, len(rows))
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					stats := p.Progress()
					if stats.Pending != 0 || stats.Failed != 0 || stats.Dropped != testsupport.Count(tc.drops) || stats.PendingPayloadBytes != 0 || written != accepted+1 {
						t.Fatalf("drained %+v written %d", stats, written)
					}
					for i := range markerRange {
						var want [frameBytes]byte
						want[0] = byte(i)
						if [frameBytes]byte(payload(i)) != want {
							t.Fatalf("burst mutated payload %d", i)
						}
					}
					for _, i := range []int{accepted - 1, tc.inFlight + waiting, arrivals - 1, arrivals} {
						at := stamp(i)
						if p.gaps.Overlaps(at, at) != (i >= accepted && i < arrivals) {
							t.Fatalf("incorrect loss boundary at %d", i)
						}
					}
				}},
			}
			scenario.Build()(t)
		})
	}
}
