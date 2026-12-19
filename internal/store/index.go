package store

import (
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

// sessionIndex is shared by a session's writer and readers, never persisted alongside captures.
type sessionIndex struct {
	mu      sync.Mutex
	files   map[string][]recordGroup
	rotated bool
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
	idx.files[path] = groups
}

// forget releases metadata when retention evicts a segment.
func (idx *sessionIndex) forget(path string) {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	delete(idx.files, path)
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
	for _, f := range files {
		if groups, ok := idx.files[f.path]; ok {
			retained[f.path] = groups
		}
	}
	idx.files = retained
	idx.rotated = false
}

// snapshot freezes record boundaries for deferred reads without altering the writer's index.
func (idx *sessionIndex) snapshot(files []archiveFileInfo) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	for i, f := range files {
		files[i].expected = f.info
		groups := idx.files[f.path]
		if len(groups) != 0 && groups[len(groups)-1].end == f.size {
			files[i].groups = slices.Clone(groups)
		}
	}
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
