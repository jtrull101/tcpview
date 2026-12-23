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

// sessionIndex is shared by a session's writer and readers, never persisted alongside captures.
type sessionIndex struct {
	mu       sync.Mutex
	files    map[string][]recordGroup
	owners   map[string]os.FileInfo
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
	path := filepath.Clean(file.Name())
	idx.boundary.batch = nil // Rotation may expose another segment in the same write.
	idx.owners[path] = info
	delete(idx.files, path)
	idx.rotated = true
	return nil
}

// add tracks actual timestamps because the capture clock can jump within a segment.
func (idx *sessionIndex) add(path string, at time.Time, start, end int64) {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	groups := idx.files[path]
	if start == 0 {
		groups = nil
		idx.rotated = true
	}
	if len(groups) == 0 || groups[len(groups)-1].count == recordsPerGroup {
		groups = append(groups, recordGroup{first: at, last: at, start: start})
		// Existing groups share their backing array. Only append changes the slice header.
		idx.files[path] = groups
	}
	current := &groups[len(groups)-1]
	if at.Before(current.first) {
		current.first = at
	}
	if at.After(current.last) {
		current.last = at
	}
	current.end = end
	current.count++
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
	owners := make(map[string]os.FileInfo, len(files))
	for _, f := range files {
		if info, ok := idx.owners[f.path]; ok {
			owners[f.path] = info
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
		idx.boundary = batchBoundary{batch: batch, owner: idx.owners[path], prefix: groups[:last], last: groups[last]}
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

// snapshotLocked copies record groups under the same lock that selected the byte boundary.
func (idx *sessionIndex) snapshotLocked(files []archiveFileInfo) error {
	for i, f := range files {
		if !os.SameFile(idx.owners[f.path], f.info) {
			return fmt.Errorf("store: session segment replaced: %s", f.path)
		}
		files[i].expected = f.info
		groups := idx.files[f.path]
		if len(groups) != 0 && groups[len(groups)-1].end == f.size {
			files[i].groups = slices.Clone(groups)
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
	if os.SameFile(idx.owners[path], info) {
		idx.owners[path] = info
	}
}

// seedHistory shares immutable groups only when the sealed generation covers the entire file.
// An active file's owner still has its initial zero size, so it cannot match a populated index.
func (idx *sessionIndex) seedHistory(entry *historicalFile) {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	groups := idx.files[entry.path]
	if len(groups) != 0 && groups[len(groups)-1].end == entry.info.Size() && entry.matches(idx.owners[entry.path]) {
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
