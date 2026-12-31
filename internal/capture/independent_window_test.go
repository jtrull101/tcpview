package capture

import (
	"errors"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestIndependentWindow verifies unrelated session reads complete before a pending write resumes.
func TestIndependentWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := store.NewArchiveSession()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			older, blocked, live := pipelineFrame(1), pipelineFrame(2), pipelineFrame(3)
			if err := writer.Write(older); err != nil {
				t.Fatal(err)
			}
			entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
				close(entered)
				<-release
				return writer.WriteBatch(batch)
			})
			reader := session.Reader(dir)
			input := make(chan store.Packet, 2)
			input <- blocked
			input <- live
			close(input)
			run := chaos.Builder{Name: "unrelated stalled batch", Faults: []chaos.Fault{{
				Inject:    func() { go func() { defer close(done); p.Run(input) }(); <-entered },
				Remediate: func() { close(release); <-done },
			}}, During: []func(*testing.T){func(t *testing.T) {
				type result struct {
					frames []store.Packet
					err    error
				}
				missing := pipelineFrame(0)
				p.gaps.Record(missing.Time)
				for _, target := range []store.Packet{older, live, missing} {
					ready := make(chan result, 1)
					go func() { frames, err := p.Window(reader, target.Time, target.Time); ready <- result{frames, err} }()
					select {
					case got := <-ready:
						if target.Time.Equal(missing.Time) {
							if !errors.Is(got.err, ErrArchiveGap) || len(got.frames) != 0 {
								t.Fatalf("missing archive loss: %v", got)
							}
							continue
						}
						if got.err != nil || len(got.frames) != 1 || got.frames[0].Length != target.Length {
							t.Fatalf("window %v", got)
						}
					case <-time.After(2 * time.Second):
						t.Errorf("unrelated window %d waited for writer", target.Length)
						return
					}
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if p.batches != 1 {
					t.Fatalf("completed batches %d", p.batches)
				}
				frames, err := p.Window(reader, older.Time, live.Time)
				if err != nil || len(frames) != 3 || frames[1].Length != blocked.Length {
					t.Fatalf("drained %v: %v", frames, err)
				}
			}}}.Build()
			run(t)
		})
	}
}

// TestIndependentWindowOverlap requires the commit lock for ties and uncertain queue order.
func TestIndependentWindowOverlap(t *testing.T) {
	t.Parallel()
	reader := store.NewArchiveSession().Reader(t.TempDir())
	for _, tc := range []struct {
		name    string
		indices []int
		target  int
	}{
		{"first", []int{1, 2, 3}, 1}, {"tie", []int{2, 2, 3}, 2}, {"unordered", []int{2, 1, 3}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := NewPipeline(store.NewRing(1, 0), func([]store.Packet) (uint64, error) { return 0, nil })
			for _, i := range tc.indices {
				p.accept(pipelineFrame(i))
			}
			at := pipelineFrame(tc.target).Time
			if read, _ := p.independentWindow(reader, at, at); read != nil {
				t.Fatal("accepted uncertain pending range")
			}
			if read, _ := p.independentWindow(store.NewArchiveReader(t.TempDir()), at, at); read != nil {
				t.Fatal("accepted unindexed history")
			}
		})
	}
}

// TestIndependentWindowQueued checks the first queued records outside a stalled full batch.
func TestIndependentWindowQueued(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := store.NewArchiveSession()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: session, Binary: tc.binary})
			if err != nil {
				t.Fatal(err)
			}
			reader := session.Reader(dir)
			entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			p := NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
				failed, err := writer.WriteBatch(batch)
				if batch[0].Length == 0 {
					close(entered)
					<-release
				}
				return failed, err
			})
			const first = ArchiveBatchSize
			const last = first + 2
			from, to := pipelineFrame(first).Time, pipelineFrame(last).Time
			for i := range last + 1 {
				f := pipelineFrame(i)
				if i == first+1 {
					f.Time = from
				}
				p.accept(f)
			}
			input := make(chan store.Packet)
			close(input)
			check := func(t *testing.T, rows []store.Packet, n int, err error) {
				t.Helper()
				if err != nil || len(rows) != n {
					t.Fatalf("got %d rows want %d: %v", len(rows), n, err)
				}
				for i, row := range rows {
					if row.Length != first+i {
						t.Fatalf("row %d has sequence %d", i, row.Length)
					}
				}
			}
			run := chaos.Builder{Name: "hold the first committed batch", Faults: []chaos.Fault{{
				Inject: func() { go func() { defer close(done); p.Run(input) }(); <-entered },
				Remediate: func() {
					close(release)
					<-done
					if err := writer.Close(); err != nil {
						t.Error(err)
					}
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				previous := pipelineFrame(first - 1).Time
				if read, _ := p.independentWindow(reader, previous, to); read != nil {
					t.Fatal("overlap with last in-flight row")
				}
				rows, err := reader.Range(from, to)
				if err != nil || len(rows) != 0 {
					t.Fatalf("premature disk rows %d: %v", len(rows), err)
				}
				type result struct {
					rows []store.Packet
					err  error
				}
				ready := make(chan result, 1)
				go func() { rows, err := p.Window(reader, from, to); ready <- result{rows, err} }()
				select {
				case got := <-ready:
					check(t, got.rows, 3, got.err)
				case <-time.After(2 * time.Second):
					t.Fatal("queued rewind waited for unrelated batch")
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				rows, err := store.NewArchiveReader(dir).Range(from, to)
				check(t, rows, 2, err)
				rows, err = p.Window(reader, from, to)
				check(t, rows, 3, err)
			}}}.Build()
			run(t)
		})
	}
}

// prefixReader controls when the pending batch reaches disk relative to a real session snapshot.
type prefixReader struct {
	*store.ArchiveReader
	batch  []store.Packet
	finish func()
}

// PendingSnapshot releases the writer only after freezing the preceding disk rows.
func (r prefixReader) PendingSnapshot(batch []store.Packet) func(time.Time, time.Time) ([]store.Packet, error) {
	if len(batch) != len(r.batch) || &batch[0] != &r.batch[0] {
		return nil
	}
	read := r.IndexedSnapshot()
	r.finish()
	return read
}

// TestPendingWindow rejects a changed queue generation and includes ties exactly once.
func TestPendingWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		advance bool
	}{{"pending", false}, {"already reclaimed", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			session := store.NewArchiveSession()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: session})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, writer.Close)
			older := pipelineFrame(1)
			if err := writer.Write(older); err != nil {
				t.Fatal(err)
			}
			p := NewPipeline(store.NewRing(1, 0), writer.WriteBatch)
			for _, i := range []int{2, 3, 4} {
				frame := pipelineFrame(i)
				frame.Time = older.Time
				p.accept(frame)
			}
			batch := make([]store.Packet, ArchiveBatchSize)
			batch = batch[:p.take(batch)]
			reader := prefixReader{session.Reader(dir), batch, func() {
				if tc.advance {
					p.persist(batch)
				}
			}}
			read, tail := p.independentWindow(reader, older.Time, older.Time)
			if tc.advance {
				if read != nil || tail != nil {
					t.Fatal("stale prefix accepted")
				}
			} else {
				if read == nil || len(tail) != 3 || tail[0].Length != 2 || tail[1].Length != 3 || tail[2].Length != 4 {
					t.Fatal("pending ties missing or reordered")
				}
				rows, err := read(older.Time, older.Time)
				if err != nil || len(rows) != 1 || rows[0].Length != 1 {
					t.Fatal(rows, err)
				}
				p.persist(batch)
			}
			rows, err := p.Window(reader.ArchiveReader, older.Time, older.Time)
			if err != nil || len(rows) != 4 {
				t.Fatal(rows, err)
			}
		})
	}
}
