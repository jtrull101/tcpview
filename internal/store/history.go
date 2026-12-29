package store

import (
	"context"
	"os"
	"sync/atomic"
	"time"
)

// packetWindow selects inclusive timestamps. A nil window requests the full segment.
type packetWindow struct {
	from, to time.Time
	reserved int
	buffer   []Packet // Empty, capacity-limited output for one indexed reader.
	groups   []recordGroup
}

// contains filters decoded records only after their validation and indexing.
func (w *packetWindow) contains(at time.Time) bool {
	return w == nil || (!at.Before(w.from) && !at.After(w.to))
}

// historicalFile shares immutable offsets between snapshots of one file generation.
type historicalFile struct {
	path   string
	info   os.FileInfo
	groups atomic.Pointer[[]recordGroup]
}

// matches rejects an append, rewrite or replacement since the directory listing.
func (h *historicalFile) matches(info os.FileInfo) bool {
	return os.SameFile(h.info, info) && h.info.Size() == info.Size() && h.info.ModTime().Equal(info.ModTime())
}

// bounds rechecks deferred snapshots because a query can outlive the directory listing.
func (h *historicalFile) bounds() []recordGroup {
	groups := h.groups.Load()
	if groups == nil {
		return nil
	}
	if !h.current() {
		return nil
	}
	return *groups
}

// current checks the generation before publishing or reusing offsets.
func (h *historicalFile) current() bool {
	info, err := os.Lstat(h.path)
	return err == nil && h.matches(info)
}

// attachHistory keeps only current numbered or session-qualified entries without mutating older snapshots.
func (r *ArchiveReader) attachHistory(files []archiveFileInfo) {
	r.historyMu.Lock()
	defer r.historyMu.Unlock()
	retained := make(map[string]*historicalFile)
	for i, f := range files {
		// A lagging directory entry cannot identify the writer’s committed generation.
		if legacySegment(f.name) || f.size != f.info.Size() {
			continue
		}
		entry := r.history[f.path]
		if entry == nil || !entry.matches(f.info) {
			entry = &historicalFile{path: f.path, info: f.info}
			if r.writer != nil {
				r.writer.opts.Session.index.seedHistory(entry)
			}
		}
		retained[f.path] = entry
		files[i].history = entry
	}
	r.history = retained
}

// readHistorical builds bounds only from a complete, undamaged first pass.
func (h *historicalFile) readHistorical(ctx context.Context, window *packetWindow) ([]Packet, int, error) {
	idx := &sessionIndex{files: make(map[string][]recordGroup)}
	packets, skipped, err := readSection(ctx, h.path, 0, h.info.Size(), idx, nil, window)
	if err == nil && skipped == 0 && h.current() {
		groups := idx.files[h.path]
		h.groups.Store(&groups)
	}
	return packets, skipped, err
}

// sessionBuffer reserves a single output for small, indexed reads. Count
// at most two uncertain edge groups across all files. More can overlap on
// clock jumps, and large parallel queries already partition their output.
func sessionBuffer(files []archiveFileInfo, from, to time.Time) []Packet {
	const edgeRecords = 2 * recordsPerGroup
	// Spend at most one group inspection per available output slot.
	budget := parallelJSONRecords
	var count, partial int
	for i := range files {
		groups := files[i].groups
		if len(groups) == 0 || len(groups) > budget {
			return nil
		}
		budget -= len(groups)
		for _, g := range groups {
			if g.last.Before(from) || g.first.After(to) {
				continue
			}
			count += g.count
			if count >= parallelJSONRecords {
				return nil
			}
			if g.first.Before(from) || g.last.After(to) {
				partial += g.count
				if partial > edgeRecords {
					return nil
				}
			}
		}
	}
	return make([]Packet, 0, count)
}

// readRange uses a local copy and an exclusive output tail for each query.
func (f archiveFileInfo) readRange(ctx context.Context, from, to time.Time, tail []Packet) ([]Packet, int, error) {
	window := &packetWindow{from: from, to: to, buffer: tail[:0]}
	if f.history != nil {
		f.groups = f.history.bounds()
		if len(f.groups) == 0 {
			return f.history.readHistorical(ctx, window)
		}
	}
	start, end, found := f.span(from, to)
	if !found {
		return nil, 0, nil
	}
	window.groups = f.groups
	window.reserve(f.groups)
	return readSection(ctx, f.path, start, end-start, nil, f.expected, window)
}

// reserve counts guaranteed matches only. Partially overlapping groups can span clock jumps.
func (w *packetWindow) reserve(groups []recordGroup) {
	for _, group := range groups {
		if w.contains(group.first) && w.contains(group.last) {
			w.reserved += group.count
		}
	}
}
