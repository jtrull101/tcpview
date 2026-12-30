package store

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ArchiveSession scopes filenames and rewind to one capture invocation.
// The zero value retains the directory-wide reader for existing offline archives.
type ArchiveSession struct {
	suffix string
	index  *sessionIndex
}

// NewArchiveSession generates an opaque ID without recording SSH usernames or hostnames.
func NewArchiveSession() ArchiveSession {
	return ArchiveSession{suffix: "-" + rand.Text(), index: &sessionIndex{
		files: make(map[string][]recordGroup), owners: make(map[string]segmentOwner),
	}}
}

// Reader limits history to files belonging to this session before time-based pruning.
func (s ArchiveSession) Reader(dir string) *ArchiveReader {
	reader := NewArchiveReader(dir)
	reader.session = s
	return reader
}

// ArchiveOptions configures a rotating, size-capped on-disk archive.
type ArchiveOptions struct {
	HDD          bool // Schedule Linux writeback and omit exact, reconstructible binary summaries.
	Binary       bool // Write versioned binary segments. Readers always accept JSONL too.
	MetadataOnly bool // Omit raw frames and free-form summaries before encoding.
	Session      ArchiveSession
	Dir          string // directory archive files live in; created if missing

	MaxFileAge    time.Duration // rotate once the current file is older than this; 0 => default
	MaxFileBytes  int64         // explicit rotation threshold; the default keeps complete records within 32 MiB when possible
	MaxTotalBytes int64         // hard cap on combined size of all archive files; oldest deleted first; 0 => default
}

func (o ArchiveOptions) withDefaults() ArchiveOptions {
	if o.MaxFileAge <= 0 {
		o.MaxFileAge = 5 * time.Minute
	}
	if o.MaxTotalBytes <= 0 {
		o.MaxTotalBytes = 1 << 30 // 1 GiB
	}
	if o.MaxFileBytes <= 0 {
		o.MaxFileBytes = 32 << 20 // 32 MiB
		if o.HDD {
			// Leave headroom after sixteen complete writeback ranges before rotation.
			const hddSegmentBytes = 129 << 20
			o.MaxFileBytes = hddSegmentBytes
		}
		// The currently-open file is exempt from the total-size cap (see
		// enforceTotalCapLocked) - it can grow up to MaxFileBytes before
		// rotation ever gives eviction a second file to work with. Found
		// via a real sustained-load test: a small configured cap (e.g. 20
		// MiB) combined with the 32 MiB *default* file size meant the
		// archive visibly sat at ~1.5x the configured cap for the entire
		// time it took to fill that first file. Only clamp the default,
		// not an explicitly-chosen MaxFileBytes (see
		// TestArchive_Stress_CurrentFileNeverDeletedMidWrite, which
		// deliberately sets a huge MaxFileBytes to test the exemption
		// itself and would break if this silently capped it too).
		if o.MaxFileBytes > o.MaxTotalBytes {
			o.MaxFileBytes = o.MaxTotalBytes
		}
	}
	return o
}

const (
	writerMarker      = "-writer-"
	rotationSeparator = "~"
	archivePrefix     = "tcpview-"
	archiveSuffix     = ".jsonl"
	archiveTimeLayout = "20060102T150405.000000000"
)

// Archive is a rotating, total-size-capped on-disk store for packets
// evicted from a Ring. Each archive file is a JSONL or binary
// stream with a fixed-width rotation number. Session segments use the first
// packet time. Unscoped names also bound all previous records from this writer.
// Safe for concurrent use.
//
// Deliberately not real pcap format: a Ring eviction only carries
// tcpview's own decoded Packet (and, when available, the original frame in
// Packet.Raw) - encoding the fields we actually render during rewind
// directly, rather than re-deriving them from a pcap file later, sidesteps
// needing to track link-type per packet (a real concern once a user
// switches interfaces, or uses the "any" pseudo-device, mid-session).
type Archive struct {
	submitted int64
	request   func(*os.File, int64, int64) error
	// Only the writer reuses scan storage. Snapshots own their file lists.
	retention      []archiveFileInfo
	listing        directoryListing
	directory      *os.File
	directoryInfo  os.FileInfo
	retired        retirement
	closeEvicted   func(*os.File) error
	mu             sync.Mutex
	opts           ArchiveOptions
	defaultSize    bool
	filenameSuffix string
	cur            *os.File
	curPath        string
	curBuf         *bufio.Writer
	curOpenedAt    time.Time
	curBytes       int64
	pendingGroup   recordGroup
	rotation       uint64
	latest         time.Time
	hasLatest      bool
	acknowledged   uint64
	scratch        []byte
	line           bytes.Buffer
	encoder        *json.Encoder
	binary         binaryEncoder
	jsonInput      Packet
}

// NewArchive prepares the archive directory and scans retained rotation numbers.
// Segment creation is deferred until the first Write.
func NewArchive(opts ArchiveOptions) (*Archive, error) {
	defaultSize := opts.MaxFileBytes <= 0
	opts = opts.withDefaults()
	// Default 1 GiB retention holds 32 full segments plus the new active one.
	const initialSlots = 33
	a := &Archive{defaultSize: defaultSize, opts: opts, retention: make([]archiveFileInfo, initialSlots)}
	if opts.HDD {
		if err := a.enableHDD(); err != nil {
			return nil, err
		}
	}
	if opts.Dir == "" {
		return nil, fmt.Errorf("store: archive directory required")
	}
	if err := os.MkdirAll(opts.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("store: create archive dir: %w", err)
	}
	// Keep the directory open to prevent file ID reuse even before the first rotation.
	dir, err := openArchiveReadOnly(opts.Dir, ".")
	if err != nil {
		return nil, fmt.Errorf("store: open archive directory: %w", err)
	}
	a.directory = dir
	a.directoryInfo, err = dir.Stat()
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	files, err := a.listFilesLocked(nil)
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	a.retired, a.closeEvicted, a.rotation = newRetirement(), (*os.File).Close, lastRotation(files)
	a.filenameSuffix = opts.Session.suffix
	if a.filenameSuffix == "" {
		a.filenameSuffix = writerMarker + rand.Text()
	}
	a.encoder = json.NewEncoder(&a.line)
	return a, nil
}

// Write appends p to the current archive file, rotating first if needed
// (first write ever, current file too old, or too large), then enforces
// the total-size cap across the whole archive directory.
func (a *Archive) Write(p Packet) error {
	_, err := a.WriteBatch([]Packet{p})
	return err
}

// WriteBatch flushes the segment and enforces directory retention before acknowledging the batch.
// A previous background close failure rejects the next batch before append.
// It returns the number of failed records and the last error, including a failed retention check.
func (a *Archive) WriteBatch(packets []Packet) (uint64, error) {
	return a.WriteQueued(packets, func() int { return 0 })
}

// HDD reports whether this writer uses queue pressure to schedule writeback.
func (a *Archive) HDD() bool { return a.opts.HDD }

// WriteQueued samples the pending count, including this batch, after flushing
// and only when a complete range is eligible. The callback must not reenter the writer.
// Writeback requests do not guarantee durability. Retention still runs on failure.
func (a *Archive) WriteQueued(packets []Packet, pending func() int) (uint64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.retired.report(); err != nil {
		return uint64(len(packets)), err
	}
	if err := a.verifyWriter(); err != nil {
		return uint64(len(packets)), err
	}
	if idx := a.opts.Session.index; idx != nil {
		idx.beginBatch(a.curPath, packets)
		defer idx.endBatch()
	}
	var failed uint64
	var last error
	for i := range packets {
		if err := a.appendLocked(&packets[i]); err != nil {
			failed++
			last = err
		}
	}
	var writebackErr error
	if a.cur != nil {
		if err := a.flushSegment(); err != nil {
			return uint64(len(packets)), errors.Join(last, fmt.Errorf("store: flush archive: %w", err))
		}
		writebackErr = a.writeback(pending)
	}
	if err := errors.Join(writebackErr, a.enforceTotalCapLocked(), a.retired.report()); err != nil {
		return uint64(len(packets)), errors.Join(last, err)
	}
	a.acknowledged += uint64(len(packets)) - failed
	return failed, last
}

// writeback submits at most one complete range per batch under the writer lock.
func (a *Archive) writeback(pending func() int) error {
	const stripe = 8 << 20
	const (
		regularLimit = 3072
		// Leave room for roughly 600 ms of arrivals before a 75,000-frame rewind at 105k/s.
		catchUpLimit     = 12000
		catchUpBytes     = 4 * stripe
		rotationHeadroom = 2 * stripe
	)
	remaining := a.curBytes - a.submitted
	// Rotation closes the opportunity to request the final ranges. Keep
	// the regular pressure limit for small segments that rotate frequently.
	nearRotation := a.opts.MaxFileBytes > catchUpBytes && a.opts.MaxFileBytes-a.curBytes < rotationHeadroom
	pendingLimit := regularLimit
	if remaining >= catchUpBytes || nearRotation {
		pendingLimit = catchUpLimit
	}
	// A flush can stall while capture continues filling the queue.
	if a.request == nil || remaining < stripe || pending() >= pendingLimit {
		return nil
	}
	if err := a.request(a.cur, a.submitted, stripe); err != nil {
		return fmt.Errorf("store: writeback: %w", err)
	}
	a.submitted += stripe
	return nil
}

// Acknowledged counts records accepted by this writer after flush and retention checks,
// including records since evicted. It does not measure durable storage.
func (a *Archive) Acknowledged() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.acknowledged
}

// appendLocked borrows one packet under the writer lock and buffers its encoded bytes.
func (a *Archive) appendLocked(p *Packet) error {
	// Redact a value copy so the live ring and explicit exports retain their frames.
	if a.opts.MetadataOnly {
		redacted := *p
		p = &redacted
		p.Raw = nil
		p.Summary = ""
		p.MetadataOnly = true
	}
	data, err := a.encode(p)
	if err != nil {
		return fmt.Errorf("store: marshal archived packet: %w", err)
	}
	if a.cur == nil || time.Since(a.curOpenedAt) >= a.opts.MaxFileAge || a.curBytes >= a.opts.MaxFileBytes {
		if data, err = a.rotateRecord(p.Time, data); err != nil {
			return err
		}
	}
	// Keep two default segments within the 64 MiB retirement budget. An
	// indivisible oversized record still gets one segment of its own.
	if a.defaultSize && a.curBytes != 0 && int64(len(data)) > a.opts.MaxFileBytes-a.curBytes {
		if data, err = a.rotateRecord(p.Time, data); err != nil {
			return err
		}
	}
	n, err := a.curBuf.Write(data)
	if err != nil {
		return fmt.Errorf("store: write archive: %w", err)
	}
	start := a.curBytes
	a.curBytes += int64(n)
	if a.opts.Session.index == nil {
		if !a.hasLatest || p.Time.After(a.latest) {
			a.latest, a.hasLatest = p.Time, true
		}
	} else {
		a.indexRecord(p.Time, start)
	}
	return nil
}

// flushSegment publishes the final index bounds before explicitly flushing a batch or rotating.
func (a *Archive) flushSegment() error {
	a.publishGroup()
	return a.curBuf.Flush()
}

// rotateRecord detaches binary data from the segment buffer before a flush or reset can reclaim it.
func (a *Archive) rotateRecord(at time.Time, data []byte) ([]byte, error) {
	if a.opts.Binary {
		a.scratch = append(a.scratch[:0], data...)
		data = a.scratch
	}
	return data, a.rotateLocked(at)
}

// encode reads p without retaining it and returns writer-owned bytes valid until the next record.
func (a *Archive) encode(p *Packet) ([]byte, error) {
	if a.opts.Binary {
		// AvailableBuffer remains uncommitted until Write, so a failed encode leaves prior records intact.
		if a.curBuf != nil && a.curBuf.Available() >= binaryBufferSpace(p) {
			return a.binary.encode(a.curBuf.AvailableBuffer(), p, a.opts.HDD)
		}
		record, err := a.binary.encode(a.scratch, p, a.opts.HDD)
		a.scratch = record
		return record, err
	}
	if err := p.ValidatePayload(); err != nil {
		return nil, err
	}
	if record := appendLiveLine(a.scratch[:0], p); record != nil {
		a.scratch = record
		return record, nil
	}
	a.line.Reset()
	// Encode takes an interface. Keep its address stable under the writer
	// lock so a packet copy does not escape on every call.
	a.jsonInput = *p
	err := a.encoder.Encode(&a.jsonInput)
	a.jsonInput = Packet{}
	if err != nil {
		return nil, err
	}
	return a.line.Bytes(), nil
}

// writerRoot checks the directory handle used for creation and removal, even before the first write.
func (a *Archive) writerRoot() (*os.Root, error) {
	dir, err := OpenCaptureRoot(a.opts.Dir)
	if err != nil {
		return nil, fmt.Errorf("store: open archive directory: %w", err)
	}
	info, err := dir.Stat(".")
	if err == nil && !os.SameFile(a.directoryInfo, info) {
		err = &os.PathError{Op: "verify archive directory", Path: a.opts.Dir, Err: os.ErrInvalid}
	}
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	return dir, nil
}

// verifyWriter rejects a detached writer before appending or using a new listing for retention.
func (a *Archive) verifyWriter() error {
	dir, err := a.writerRoot()
	if err != nil {
		return err
	}
	if a.cur != nil {
		err = verifySegment(dir, a.cur)
	}
	return errors.Join(err, dir.Close())
}

// verifySegment binds the open file to the actual directory entry, including on Windows.
func verifySegment(dir *os.Root, file *os.File) error {
	held, err := file.Stat()
	if err != nil {
		return err
	}
	named, err := dir.Lstat(filepath.Base(file.Name()))
	if err != nil {
		return err
	}
	if !os.SameFile(held, named) {
		return &os.PathError{Op: "verify archive segment", Path: file.Name(), Err: os.ErrInvalid}
	}
	return nil
}

// removeSegment resolves the locked file against the original parent after any wait for closing capacity.
func (a *Archive) removeSegment(file *os.File) (err error) {
	dir, err := a.writerRoot()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if err := verifySegment(dir, file); err != nil {
		return err
	}
	return dir.Remove(filepath.Base(file.Name()))
}

// rotateLocked commits the previous segment before opening the next one.
func (a *Archive) rotateLocked(startTime time.Time) error {
	if a.cur != nil {
		if err := a.flushSegment(); err != nil {
			return err
		}
		a.opts.Session.index.seal(a.curPath, a.cur)
		err := closeSegment(a.cur)
		a.cur, a.curPath = nil, ""
		if err != nil {
			return err
		}
	}

	suffix := archiveSuffix
	if a.opts.Binary {
		suffix = binarySuffix
	}
	dir, err := a.writerRoot()
	if err != nil {
		return err
	}
	// A writer can be reused after Close. Reacquire its pin from the verified parent.
	if a.directory == nil {
		a.directory, err = dir.Open(".")
		if err != nil {
			return errors.Join(err, dir.Close())
		}
	}
	// Keep the writer’s filename upper bound for older readers.
	if a.hasLatest && a.latest.After(startTime) {
		startTime = a.latest
	}
	f, err := a.createSegment(dir, startTime, suffix)
	if err != nil {
		return errors.Join(fmt.Errorf("store: rotate archive: %w", err), dir.Close())
	}
	if err := errors.Join(pinSegment(f), dir.Close()); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := a.opts.Session.index.bind(f); err != nil {
		return errors.Join(err, closeSegment(f))
	}
	a.cur = f
	// Match the directory scan even when Root.OpenFile retains a leading "./".
	a.curPath = archiveSegmentPath(filepath.Split(f.Name()))
	// Keep a typical 128-frame batch of 1 KiB payloads in one write, including JSONL expansion.
	const bufferSize = 256 << 10
	if a.curBuf == nil {
		a.curBuf = bufio.NewWriterSize(f, bufferSize)
	} else {
		// The previous segment has already been flushed and closed.
		a.curBuf.Reset(f)
	}
	a.submitted = 0
	a.curOpenedAt = time.Now()
	a.curBytes = 0
	return nil
}

// lastRotation avoids reusing an evicted ordinal after restart. Legacy names
// have no ordinal. Reserve the high bit so a parsed number can be incremented.
func lastRotation(files []archiveFileInfo) uint64 {
	var last uint64
	for _, file := range files {
		digits := rotationDigits(file.name)
		if value, err := strconv.ParseUint(digits, 10, 63); err == nil {
			last = max(last, value)
		}
	}
	return last
}

// createSegment claims a fresh filename atomically. Fixed-width ordinals keep
// equal timestamps in rotation order even after retention removes earlier files.
func (a *Archive) createSegment(dir *os.Root, start time.Time, suffix string) (*os.File, error) {
	const privateSegment = 0600
	stem := archivePrefix + start.UTC().Format(archiveTimeLayout)
	for {
		a.rotation++
		name := fmt.Sprintf("%s%s%020d%s%s", stem, rotationSeparator, a.rotation, a.filenameSuffix, suffix)
		file, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, privateSegment)
		if !errors.Is(err, fs.ErrExist) {
			return file, err
		}
	}
}

// enforceTotalCapLocked deletes the oldest archive files (by filename,
// which sorts chronologically) until the combined on-disk size is at or
// under opts.MaxTotalBytes. The file currently being written is never
// deleted, even if that means briefly exceeding the cap - that's safer
// than truncating or corrupting an in-flight write. Caller must hold a.mu.
func (a *Archive) enforceTotalCapLocked() error {
	files, err := a.listFilesLocked(a.retention)
	if err != nil {
		return err
	}

	// Keep paths for larger archives without pinning an unbounded directory listing.
	// The next scan still inspects each candidate, including files that changed size.
	const maxRetainedSlots = 512
	if cap(files) <= maxRetainedSlots {
		a.retention = files[:cap(files)]
	}
	a.opts.Session.index.prune(files)
	var total int64
	for _, f := range files {
		total += f.size
	}

	for _, f := range files {
		if total <= a.opts.MaxTotalBytes {
			break
		}
		if f.path == a.curPath {
			continue
		}
		err := a.evictSegment(f.path)
		// A close can stall. A missing candidate is benign only if the writer is still attached.
		if ownerErr := a.verifyWriter(); ownerErr != nil {
			return errors.Join(ownerErr, err)
		}
		if errors.Is(err, segmentBusy) {
			continue
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("store: evict archive file %s: %w", f.path, err)
		}
		a.opts.Session.index.forget(f.path)
		total -= f.size
	}
	return nil
}

type archiveFileInfo struct {
	info     os.FileInfo
	expected os.FileInfo
	history  *historicalFile
	groups   []recordGroup
	path     string
	name     string
	size     int64
}

// listFilesLocked borrows storage only for writer-local scans. Snapshots pass nil.
func (a *Archive) listFilesLocked(reuse []archiveFileInfo) ([]archiveFileInfo, error) {
	files, err := a.writerFiles(reuse)
	if err := errors.Join(err, a.verifyWriter()); err != nil {
		return nil, err
	}
	// Windows directory metadata can lag writes until the file handle closes.
	for i := range files {
		if files[i].path == a.curPath {
			files[i].size = max(files[i].size, a.curBytes)
		}
	}
	return files, nil
}

// directoryScan keeps enumeration and inspection on the same directory. The supplied
// path is used for result names only, without the slash OpenCaptureRoot may append.
type directoryScan struct {
	path   string
	root   *os.Root
	cursor *os.File
}

// openDirectoryScan takes ownership of root, including on cursor failure.
func openDirectoryScan(path string, root *os.Root) (directoryScan, error) {
	cursor, err := openListing(root)
	if err != nil {
		return directoryScan{}, errors.Join(err, root.Close())
	}
	return directoryScan{path: path, root: root, cursor: cursor}, nil
}

// close releases both handles even if closing the cursor fails.
func (d directoryScan) close() error {
	return errors.Join(d.cursor.Close(), d.root.Close())
}

// writerFiles uses one verified parent for the names and sizes, even if the path changes and changes back.
func (a *Archive) writerFiles(reuse []archiveFileInfo) (_ []archiveFileInfo, err error) {
	if reuse != nil && a.cur != nil {
		if files, hit, err := a.cachedRetention(reuse); hit {
			return files, err
		}
	}
	root, err := a.writerRoot()
	if err != nil {
		return nil, err
	}
	scan, err := openDirectoryScan(a.opts.Dir, root)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, scan.close()) }()
	var names []string
	if a.cur == nil {
		names, err = sortedArchiveNames(scan.cursor)
	} else {
		names, err = a.listing.names(scan.cursor)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list archive dir: %w", err)
	}
	if reuse != nil {
		return scan.inspectRetention(names, reuse)
	}
	return scan.inspectRootEntries(names, nil)
}

// inspectRootEntries preserves snapshot identities while resolving names under the verified parent.
func (d directoryScan) inspectRootEntries(entries []string, reuse []archiveFileInfo) ([]archiveFileInfo, error) {
	return inspectCandidates(d.path, entries, reuse, func(_, name string) (archiveFileInfo, bool, error) {
		return archiveEntry(d.root.Lstat(name))
	})
}

// listArchiveFiles accepts absent history but rejects a file in place of a directory.
func listArchiveFiles(dir string) ([]archiveFileInfo, error) {
	// Windows can report an empty enumeration when asked to list a regular file.
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("store: list archive dir: %w", err)
	}

	if !info.IsDir() {
		return nil, &os.PathError{Op: "list archive directory", Path: dir, Err: os.ErrInvalid}
	}
	entries, err := archiveNames(dir)
	if err != nil {
		return nil, fmt.Errorf("store: list archive dir: %w", err)
	}
	return inspectArchiveEntries(dir, entries, nil)
}

// archiveNames sorts bare names because retention needs fresh metadata after enumeration.
func archiveNames(dir string) ([]string, error) {
	f, err := openArchiveReadOnly(dir, ".")
	if err != nil {
		return nil, err
	}
	return readArchiveNames(f)
}

// readArchiveNames owns the directory handle and rejects partial reads or failed closes.
func readArchiveNames(f *os.File) ([]string, error) {
	names, readErr := sortedArchiveNames(f)
	if err := errors.Join(readErr, f.Close()); err != nil {
		return nil, err
	}
	return names, nil
}

// sortedArchiveNames borrows a fresh directory handle and leaves it open for metadata checks.
func sortedArchiveNames(f *os.File) ([]string, error) {
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	// Other outputs must not inflate the sort or the segment metadata allocation.
	names = slices.DeleteFunc(names, func(name string) bool {
		return !strings.HasPrefix(name, archivePrefix) || (!strings.HasSuffix(name, archiveSuffix) && !strings.HasSuffix(name, binarySuffix))
	})
	slices.Sort(names)
	return names, nil
}

// inspectArchiveEntries preserves filename order while checking each candidate's current metadata.
// Reuse belongs to one archive directory. Only matching paths are reused. All metadata is read again.
func inspectArchiveEntries(dir string, entries []string, reuse []archiveFileInfo) ([]archiveFileInfo, error) {
	return inspectCandidates(dir, entries, reuse, func(path, _ string) (archiveFileInfo, bool, error) {
		return archiveEntry(os.Lstat(path))
	})
}

// archiveEntry keeps the full metadata for readers and accepts only regular files.
func archiveEntry(info os.FileInfo, err error) (archiveFileInfo, bool, error) {
	if err != nil {
		return archiveFileInfo{}, false, err
	}
	return archiveFileInfo{size: info.Size(), info: info}, info.Mode().IsRegular(), nil
}

// archiveSegmentPath appends an enumerated or generated basename. A parent
// component can cross a symlink, so leave those directories for the OS to resolve.
func archiveSegmentPath(dir, name string) string {
	for part := range strings.SplitSeq(filepath.ToSlash(dir), "/") {
		if part != ".." {
			continue
		}
		if os.IsPathSeparator(dir[len(dir)-1]) {
			return dir + name
		}
		return dir + string(filepath.Separator) + name
	}
	return filepath.Join(dir, name)
}

// inspectCandidates refreshes every size and skips nonregular and concurrently removed entries.
func inspectCandidates(dir string, entries []string, reuse []archiveFileInfo, inspect func(path, name string) (archiveFileInfo, bool, error)) ([]archiveFileInfo, error) {
	out := reuse[:0]
	if len(entries) > len(reuse) {
		out = make([]archiveFileInfo, 0, len(entries))
	}
	for i, name := range entries {
		var path string
		if i < len(reuse) && reuse[i].name == name {
			path = reuse[i].path
		} else {
			path = archiveSegmentPath(dir, name)
		}
		entry, regular, err := inspect(path, name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // A concurrent writer evicted the segment after enumeration.
			}
			return nil, fmt.Errorf("store: inspect archive segment: %w", err)
		}
		if !regular {
			continue
		}
		entry.path, entry.name = path, name
		out = append(out, entry)
	}
	return out, nil
}

// TotalBytes returns the combined size of all archive files currently on
// disk.
func (a *Archive) TotalBytes() (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	files, err := a.listFilesLocked(nil)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, f := range files {
		total += f.size
	}
	return total, nil
}

// Close flushes and closes the current archive file, if any. Safe to call
// even if nothing has been written yet. It waits for outstanding evictions.
func (a *Archive) Close() (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		a.retired.collect(len(a.retired.pending))
		err = errors.Join(err, a.retired.report(), a.listing.close())
		if a.directory != nil {
			err = errors.Join(err, a.directory.Close())
			a.directory = nil
		}
	}()
	if a.cur == nil {
		return nil
	}
	flushErr := a.flushSegment()
	closeErr := closeSegment(a.cur)
	a.cur, a.curPath = nil, ""
	if flushErr != nil {
		return fmt.Errorf("store: flush archive on close: %w", flushErr)
	}
	if closeErr != nil {
		return fmt.Errorf("store: close archive: %w", closeErr)
	}
	return nil
}

// ArchiveReader reads archived packets back in chronological order, for
// rewind queries once data has aged out of the in-memory Ring.
type ArchiveReader struct {
	*archiveSource
	ctx context.Context
}

// archiveSource shares file ownership and historical bounds across independent queries.
type archiveSource struct {
	writer    *Archive
	historyMu sync.Mutex
	history   map[string]*historicalFile
	session   ArchiveSession
	dir       string
}

// HistoricalReader snapshots all sessions between this writer's batches.
// Other processes can still append or evict files independently.
func (a *Archive) HistoricalReader() *ArchiveReader {
	reader := NewArchiveReader(a.opts.Dir)
	reader.writer = a
	return reader
}

// listCommitted selects the session before opening handles for snapshot metadata.
func (r *ArchiveReader) listCommitted() ([]archiveFileInfo, error) {
	files, _, err := r.listAcknowledged()
	return files, err
}

// listAcknowledged pairs visible file lengths with the writer's count before releasing its lock.
func (r *ArchiveReader) listAcknowledged() ([]archiveFileInfo, uint64, error) {
	if r.writer == nil {
		files, err := listArchiveFiles(r.dir)
		if err != nil {
			return nil, 0, err
		}
		files = slices.DeleteFunc(files, func(f archiveFileInfo) bool {
			return !strings.HasSuffix(segmentStem(f.name), r.session.suffix)
		})
		files, err = snapshotMetadata(files)
		return files, 0, err
	}
	r.writer.mu.Lock()
	defer r.writer.mu.Unlock()
	files, err := r.writer.listFilesLocked(nil)
	return files, r.writer.acknowledged, err
}

// NewArchiveReader reads all sessions for directory-wide offline inspection.
func NewArchiveReader(dir string) *ArchiveReader {
	return &ArchiveReader{archiveSource: &archiveSource{dir: dir}, ctx: context.Background()}
}

// WithContext binds cancellation to this query and its snapshots without copying cache locks.
func (r *ArchiveReader) WithContext(ctx context.Context) *ArchiveReader {
	return &ArchiveReader{archiveSource: r.archiveSource, ctx: ctx}
}

// CorruptLinesError is returned by Range alongside the packets it could
// read when some archive lines didn't decode (a write cut off by a crash,
// disk corruption, a manual edit). Those lines are skipped rather than
// failing the whole query, so one bad line never hides the rest of the
// archive from rewind.
type CorruptLinesError struct {
	Lines int // how many lines were skipped
}

func (e *CorruptLinesError) Error() string {
	return fmt.Sprintf("store: skipped %d corrupt archive line(s)", e.Lines)
}

// Range returns archived packets with Time in [from, to], oldest first.
// Session readers select indexed record groups by their actual timestamp extrema.
// Directory-wide reads retain the chronological filename heuristic for legacy files.
//
// If some lines were corrupt, Range still returns every packet it could
// decode, together with a *CorruptLinesError. Any other error means the
// query itself failed and the packets are nil.
func (r *ArchiveReader) Range(from, to time.Time) ([]Packet, error) {
	return r.Snapshot()(from, to)
}

// Snapshot captures file lengths before releasing the writer. Decoding happens later.
func (r *ArchiveReader) Snapshot() func(time.Time, time.Time) ([]Packet, error) {
	read, _ := r.SnapshotWithCount()
	return read
}

// SnapshotWithCount returns the frozen read and cumulative writer acknowledgments at that boundary.
// Readers without an attached writer report zero. The count includes evicted records.
func (r *ArchiveReader) SnapshotWithCount() (func(time.Time, time.Time) ([]Packet, error), uint64) {
	files, count, err := r.listAcknowledged()
	if r.session.index != nil {
		err = errors.Join(err, r.session.index.snapshot(files))
	} else {
		r.attachHistory(files)
	}
	orderRotations(files)
	return func(from, to time.Time) ([]Packet, error) {
		if err != nil {
			return nil, err
		}
		return r.readWindow(files, from, to)
	}, count
}

// readWindow decodes only the byte ranges committed at the snapshot boundary.
func (r *ArchiveReader) readWindow(files []archiveFileInfo, from, to time.Time) ([]Packet, error) {
	var parts [][]Packet
	shared := sessionBuffer(files, from, to)
	corrupt := 0
	for i, f := range files {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		if legacySegment(f.name) {
			if start, ok := parseArchiveFileStart(f.name); ok && start.After(to) {
				continue
			}
		}
		if i+1 < len(files) && endsBefore(f.name, files[i+1].name, from) {
			continue
		}
		tail := shared[len(shared):cap(shared)]
		pkts, skipped, err := f.readRange(r.ctx, from, to, tail)
		var damaged *CorruptLinesError
		if err != nil && !errors.As(err, &damaged) {
			// Directory scans are best effort. A session snapshot backs an export and must flag gaps.
			if r.session.suffix == "" && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		corrupt += skipped
		if len(pkts) == 0 {
			continue
		}
		// Changed records can spill into private storage. Keep any shared
		// prefix in capture order and stop reserving once that happens.
		if len(tail) != 0 && &pkts[0] == &tail[0] {
			shared = shared[:len(shared)+len(pkts)]
			continue
		}
		if len(shared) != 0 {
			parts = append(parts, shared)
		}
		shared = nil
		parts = append(parts, pkts)
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	// Cold and large queries still need at most one final copy.
	var out []Packet
	if len(shared) != 0 {
		out = shared
	} else if len(parts) == 1 {
		out = parts[0]
	} else {
		out = slices.Concat(parts...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	if corrupt > 0 {
		return out, &CorruptLinesError{Lines: corrupt}
	}
	return out, nil
}

// endsBefore trusts an advancing upper bound only within one writer or a legacy pair.
func endsBefore(name, next string, from time.Time) bool {
	if !legacySegment(name) || !legacySegment(next) {
		_, id, found := strings.Cut(segmentStem(name), writerMarker)
		if !found || !strings.HasSuffix(segmentStem(next), writerMarker+id) {
			return false
		}
	}
	start, _ := parseArchiveFileStart(name)
	bound, ok := parseArchiveFileStart(next)
	return ok && bound.After(start) && bound.Before(from)
}

// legacySegment identifies timestamp-only files whose neighbors bound the window.
func legacySegment(name string) bool {
	stem := segmentStem(strings.TrimPrefix(name, archivePrefix))
	return !strings.ContainsAny(stem, "-"+rotationSeparator)
}

// rotationDigits returns the fixed-width rotation number without the optional session ID.
func rotationDigits(name string) string {
	_, tail, _ := strings.Cut(segmentStem(name), rotationSeparator)
	digits, _, _ := strings.Cut(tail, "-")
	return digits
}

// rotationsOrdered checks numbered slots only, preserving ties across session boundaries.
func rotationsOrdered(files []archiveFileInfo) bool {
	var previous string
	for i := range files {
		digits := rotationDigits(files[i].name)
		if digits == "" {
			continue
		}
		if digits < previous {
			return false
		}
		previous = digits
	}
	return true
}

// orderRotations restores capture order before stable timestamp sorting. Keep unnumbered
// files in their original slots because legacy pruning depends on adjacent filenames.
func orderRotations(files []archiveFileInfo) {
	if rotationsOrdered(files) {
		return
	}
	var slots []int
	var numbered []archiveFileInfo
	for i, file := range files {
		if rotationDigits(file.name) != "" {
			slots = append(slots, i)
			numbered = append(numbered, file)
		}
	}
	slices.SortStableFunc(numbered, func(a, b archiveFileInfo) int {
		return strings.Compare(rotationDigits(a.name), rotationDigits(b.name))
	})
	for i, slot := range slots {
		files[slot] = numbered[i]
	}
}

// parseArchiveFileStart handles legacy and session-qualified segment timestamps.
func parseArchiveFileStart(name string) (time.Time, bool) {
	trimmed := segmentStem(strings.TrimPrefix(name, archivePrefix))
	stamp, _, _ := strings.Cut(trimmed, "-")
	stamp, _, _ = strings.Cut(stamp, rotationSeparator)
	t, err := time.ParseInLocation(archiveTimeLayout, stamp, time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// readSegment decodes each record of the archive file at path,
// counting invalid records and stopping at an uncertain binary boundary.
func readSegment(path string, size int64) ([]Packet, int, error) {
	return readSection(context.Background(), path, 0, size, nil, nil, nil)
}

// SplitCapturePath preserves parent traversal for the OS, including symlinks before "..".
// A trailing separator denotes a directory and must never supply a file name.
func SplitCapturePath(path string) (dir, name string, err error) {
	dir, name = filepath.Split(path)
	switch name {
	case "", ".", "..":
		return "", "", &os.PathError{Op: "open", Path: path, Err: os.ErrInvalid}
	}
	if dir == "" {
		dir = "."
	}
	return dir, name, nil
}

// OpenCaptureFile confines reads to the parent directory and avoids Linux access-time updates when permitted.
func OpenCaptureFile(path string) (*os.File, error) {
	dir, name, err := SplitCapturePath(path)
	if err != nil {
		return nil, err
	}
	return openArchiveReadOnly(dir, name)
}

// archiveInput carries a single query across sequential and parallel decoders.
type archiveInput struct {
	ctx  context.Context
	file io.ReaderAt
}

// ReadAt lets a running file read finish but stops canceled decoders at the next buffer.
func (r archiveInput) ReadAt(buf []byte, offset int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.ReadAt(buf, offset)
}

// readSection decodes complete records between the frozen snapshot boundaries.
func readSection(ctx context.Context, path string, start, size int64, idx *sessionIndex, expected os.FileInfo, window *packetWindow) (pkts []Packet, skipped int, err error) {
	f, err := OpenCaptureFile(path)
	if err != nil {
		return nil, 0, fmt.Errorf("store: open archive file %s: %w", path, err)
	}
	defer func() { _ = f.Close() }() // read-only handle; a close error here is inconsequential

	current, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !current.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("store: expected a regular archive segment %s: %w", path, os.ErrInvalid)
	}
	if expected != nil && !os.SameFile(expected, current) {
		return nil, 0, fmt.Errorf("store: session segment replaced: %s", path)
	}
	input := archiveInput{ctx: ctx, file: f}
	if window.parallelWindow(path) {
		return readIndexedWindow(input, path, start, start+size, window)
	}
	return decodeRange(input, path, start, size, idx, window)
}

// decodeRange rejects a short snapshot even when the truncated bytes end on a record boundary.
func decodeRange(f io.ReaderAt, path string, start, size int64, idx *sessionIndex, window *packetWindow) (pkts []Packet, skipped int, err error) {
	input := &io.LimitedReader{R: io.NewSectionReader(f, start, size), N: size}
	pkts, skipped, err = decodeSection(path, input, idx, window)
	if input.N != 0 && err == nil {
		return nil, 0, io.ErrUnexpectedEOF
	}
	return pkts, skipped, err
}

const archiveReadBlock = 64 << 10

// readAhead caps new storage at the bytes still available in a snapshot, including its final short block.
func readAhead(input io.Reader, limit int) int {
	if section, ok := input.(*io.LimitedReader); ok {
		return int(min(max(section.N, 0), int64(limit)))
	}
	return limit
}

// decodeSection dispatches one bounded byte range to its on-disk decoder.
func decodeSection(path string, input io.Reader, idx *sessionIndex, window *packetWindow) (pkts []Packet, skipped int, err error) {
	if strings.HasSuffix(path, binarySuffix) {
		return decodeBinarySection(input, path, idx, window)
	}
	if window != nil {
		pkts = slices.Grow(window.buffer, window.reserved)
	}
	scanner := bufio.NewScanner(input)
	var start, end int64
	// Count actual delimiters, including CRLF and a missing final newline.
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		advance, token, err := bufio.ScanLines(data, atEOF)
		start, end = end, end+int64(advance)
		return advance, token, err
	})
	// One spare byte lets ScanLines observe EOF without doubling an unterminated short line.
	scanner.Buffer(make([]byte, 1+readAhead(input, archiveReadBlock-1)), 16<<20) // allow for large payload packets
	var buffer jsonLineBuffer
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		p, decodeErr := buffer.decode(line)
		if decodeErr != nil || p.ValidatePayload() != nil {
			skipped++
			continue
		}
		idx.add(path, p.Time, start, end)
		if window.contains(p.Time) {
			pkts = append(pkts, p)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, 0, fmt.Errorf("store: scan archive file %s: %w", path, err)
	}
	return pkts, skipped, nil
}
