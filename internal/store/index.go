package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Each group bounds the extra decoding at either edge of a monotonic time window.
const recordsPerGroup = 256

// recordGroup covers complete records within a half-open byte range and inclusive time range.
type recordGroup struct {
	first, last time.Time
	start, end  int64
	count       int
}

// batchBoundary shares immutable full groups and copies the mutable last group.
type batchBoundary struct {
	batch  []Packet
	owner  os.FileInfo
	prefix []recordGroup
	last   recordGroup
}

// segmentOwner identifies the writer's handle and records when its groups became immutable.
type segmentOwner struct {
	info   os.FileInfo
	sealed bool
}

// sessionIndex is shared by a session's writer and readers, never persisted alongside captures.
type sessionIndex struct {
	mu       sync.Mutex
	files    map[string][]recordGroup
	owners   map[string]segmentOwner
	rotated  bool
	boundary batchBoundary
}

// bind records the writer handle identity before the first indexed append.
func (idx *sessionIndex) bind(file *os.File) error {
	if idx == nil {
		return nil
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	path := archiveSegmentPath(filepath.Split(file.Name()))
	idx.boundary.batch = nil // Rotation may expose another segment in the same write.
	idx.owners[path] = segmentOwner{info: info}
	delete(idx.files, path)
	idx.rotated = true
	return nil
}

// add indexes one validated historical record.
func (idx *sessionIndex) add(path string, at time.Time, start, end int64) {
	if idx != nil {
		idx.publish(path, &recordGroup{first: at, last: at, start: start, end: end, count: 1})
	}
}

// include tracks actual extrema because the capture clock can jump within a segment.
func (g *recordGroup) include(first, last time.Time) {
	if first.Before(g.first) {
		g.first = first
	}
	if last.After(g.last) {
		g.last = last
	}
}

// publish updates only the final mutable group. Neighboring groups never fit together.
func (idx *sessionIndex) publish(path string, next *recordGroup) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	groups := idx.files[path]
	if next.start == 0 {
		groups = nil
		idx.rotated = true
	}
	if len(groups) == 0 || groups[len(groups)-1].count+next.count > recordsPerGroup {
		groups = append(groups, *next)
		idx.files[path] = groups
		return
	}
	current := &groups[len(groups)-1]
	current.include(next.first, next.last)
	current.end = next.end
	current.count += next.count
}

// indexRecord collects at most one group under the archive lock, outside the shared index lock.
func (a *Archive) indexRecord(at time.Time, start int64) {
	g := &a.pendingGroup
	if g.count == 0 {
		g.first, g.last, g.start = at, at, start
	} else {
		g.include(at, at)
	}
	g.end = a.curBytes
	g.count++
	if g.count == recordsPerGroup {
		a.publishGroup()
	}
}

// publishGroup makes the current bounds visible before a flush or a segment change.
func (a *Archive) publishGroup() {
	if a.pendingGroup.count != 0 {
		a.opts.Session.index.publish(a.curPath, &a.pendingGroup)
		a.pendingGroup = recordGroup{}
	}
}

// forget releases metadata when retention evicts a segment.
func (idx *sessionIndex) forget(path string) {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	delete(idx.files, path)
	delete(idx.owners, path)
}

// prune bounds memory after other capture processes have removed segments.
// Only the writer can reconcile its own directory listing with current index state.
func (idx *sessionIndex) prune(files []archiveFileInfo) {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if !idx.rotated {
		return
	}
	retained := make(map[string][]recordGroup, len(files))
	owners := make(map[string]segmentOwner, len(files))
	for _, f := range files {
		if owner, ok := idx.owners[f.path]; ok {
			owners[f.path] = owner
		}
		if groups, ok := idx.files[f.path]; ok {
			retained[f.path] = groups
		}
	}
	idx.files = retained
	idx.owners = owners
	idx.rotated = false
}

// beginBatch preserves the last visible record while buffered appends advance the live index.
func (idx *sessionIndex) beginBatch(path string, batch []Packet) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	groups := idx.files[path]
	if len(groups) != 0 {
		last := len(groups) - 1
		idx.boundary = batchBoundary{batch: batch, owner: idx.owners[path].info, prefix: groups[:last], last: groups[last]}
	}
}

// endBatch prevents later truncation from matching an obsolete flush boundary.
func (idx *sessionIndex) endBatch() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.boundary = batchBoundary{}
}

// snapshot freezes record boundaries for deferred reads without altering the writer's index.
func (idx *sessionIndex) snapshot(files []archiveFileInfo) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	return idx.snapshotLocked(files)
}

// snapshotLocked shares sealed groups and copies active bounds before releasing the writer.
func (idx *sessionIndex) snapshotLocked(files []archiveFileInfo) error {
	for i, f := range files {
		owner := idx.owners[f.path]
		if !os.SameFile(owner.info, f.info) {
			return fmt.Errorf("store: session segment replaced: %s", f.path)
		}
		files[i].expected = f.info
		groups := idx.files[f.path]
		if len(groups) != 0 && groups[len(groups)-1].end == f.size {
			if owner.sealed {
				files[i].groups = slices.Clip(groups)
			} else {
				files[i].groups = slices.Clone(groups)
			}
		} else if saved := idx.boundary; saved.last.end == f.size && os.SameFile(saved.owner, f.info) {
			files[i].groups = append(slices.Clone(saved.prefix), saved.last)
		}
	}
	return nil
}

// span returns a contiguous section spanning every overlapping group in capture order.
// A missing or stale index requires scanning the whole snapshot.
func (f archiveFileInfo) span(from, to time.Time) (start, end int64, found bool) {
	if len(f.groups) == 0 {
		return 0, f.size, true
	}
	for _, g := range f.groups {
		if g.last.Before(from) || g.first.After(to) {
			continue
		}
		if !found {
			start = g.start
		}
		end = g.end
		found = true
	}
	return start, end, found
}

// seal records the final generation after flush. A failed stat leaves history on the full scan path.
func (idx *sessionIndex) seal(path string, file *os.File) {
	if idx == nil {
		return
	}
	info, err := file.Stat()
	if err != nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if os.SameFile(idx.owners[path].info, info) {
		idx.owners[path] = segmentOwner{info: info, sealed: true}
	}
}

// seedHistory shares immutable groups only when the sealed generation covers the entire file.
func (idx *sessionIndex) seedHistory(entry *historicalFile) {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	owner := idx.owners[entry.path]
	groups := idx.files[entry.path]
	if owner.sealed && len(groups) != 0 && groups[len(groups)-1].end == entry.info.Size() && entry.matches(owner.info) {
		entry.groups.Store(&groups)
	}
}

// IndexedSnapshot returns nil when a concurrent writer may have exposed incomplete records.
// Only session readers can prove file ownership and exact byte coverage without a writer lock.
func (r *ArchiveReader) IndexedSnapshot() func(time.Time, time.Time) ([]Packet, error) {
	if r.session.index == nil {
		return nil
	}
	files, err := r.listCommitted()
	if err != nil || r.session.index.snapshot(files) != nil {
		return nil
	}
	for _, f := range files {
		if len(f.groups) == 0 {
			return nil
		}
	}
	orderRotations(files)
	return func(from, to time.Time) ([]Packet, error) {
		return r.readWindow(files, from, to)
	}
}

// PendingSnapshot excludes an exact in-flight batch whose records the caller retains in memory.
// A nil result requires the caller to use its normal synchronized snapshot.
func (r *ArchiveReader) PendingSnapshot(batch []Packet) func(time.Time, time.Time) ([]Packet, error) {
	idx := r.session.index
	if idx == nil || len(batch) == 0 {
		return nil
	}
	files, err := r.listCommitted()
	if err != nil || !idx.freezePrefix(files, batch) {
		return nil
	}
	orderRotations(files)
	return func(from, to time.Time) ([]Packet, error) { return r.readWindow(files, from, to) }
}

// freezePrefix matches by buffer identity and length without reading mutable packet data.
func (idx *sessionIndex) freezePrefix(files []archiveFileInfo, batch []Packet) bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	saved := idx.boundary
	if len(saved.batch) != len(batch) || &saved.batch[0] != &batch[0] {
		return false
	}
	for i, f := range files {
		if os.SameFile(saved.owner, f.info) {
			if f.size < saved.last.end {
				return false
			}
			files[i].size = saved.last.end
			return idx.snapshotLocked(files) == nil
		}
	}
	return false
}
