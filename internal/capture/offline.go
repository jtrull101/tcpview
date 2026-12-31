package capture

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/store"
)

// Offline indexes decoded fields in file order. Raw frames stay in the original file.
type Offline struct {
	closed        atomic.Bool
	file          *os.File
	initial       os.FileInfo
	blocks        []recordBlock
	records       []record
	chronological bool
}

// captureHeader binds packets to a shared global header or an interface and its section.
type captureHeader struct {
	section *captureHeader
	offset  int64
	size    int64
	digest  [sha256.Size]byte
}

// indexHeader fingerprints the decoder buffer before it is reused.
func indexHeader(offset int64, data []byte, section *captureHeader) *captureHeader {
	return &captureHeader{section: section, offset: offset, size: int64(len(data)), digest: sha256.Sum256(data)}
}

// headerChunkSize bounds per-read scratch space regardless of the PCAPNG option size.
const headerChunkSize = 8 << 10

// verificationBuffer belongs to one packet read and is reused across its frame and headers.
type verificationBuffer []byte

// verificationBuffer sizes one private allocation for the frame tail and all governing headers.
func (h *captureHeader) verificationBuffer(tail int64) verificationBuffer {
	for ; h != nil; h = h.section {
		tail = max(tail, h.size)
	}
	return make(verificationBuffer, min(tail, headerChunkSize))
}

// verify checks the shared headers governing this packet.
func (h *captureHeader) verify(file *os.File, scratch verificationBuffer) error {
	for ; h != nil; h = h.section {
		if err := scratch.verifyBytes(file, nil, h.offset, h.size, h.digest); err != nil {
			return err
		}
	}
	return nil
}

// verifyBytes hashes bytes already read followed by a bounded range of the original file.
func (scratch verificationBuffer) verifyBytes(file *os.File, initial []byte, offset, size int64, want [sha256.Size]byte) error {
	if size == 0 {
		if sha256.Sum256(initial) != want {
			return errCaptureChanged
		}
		return nil
	}
	var digest [sha256.Size]byte
	hash := sha256.New()
	hash.Write(initial)
	// Bound the number of reads by the indexed size, including a partial tail.
	chunks := (size + headerChunkSize - 1) / headerChunkSize
	for i := range chunks {
		start := i * headerChunkSize
		block := scratch[:min(size-start, headerChunkSize)]
		if _, err := file.ReadAt(block, offset+start); err != nil {
			return err
		}
		hash.Write(block)
	}
	hash.Sum(digest[:0])
	if digest != want {
		return errCaptureChanged
	}
	return nil
}

// record locates a single captured frame without retaining the decoder's reusable buffer.
type record struct {
	header  *captureHeader
	digest  [sha256.Size]byte
	signals frameSignals
	packet  store.Packet
	offset  int64
	size    int
	prefix  int
	suffix  int
}

// inlineSuffix keeps option-free packet blocks in one read, including alignment and trailer.
func (r *record) inlineSuffix() int {
	const maxPadding = 3
	return min(r.suffix, trailerSize+maxPadding)
}

var errCaptureChanged = errors.New("capture changed while browsing, reopen the file")

const maxRecordSize = 16 << 20

// InspectInput captures the file ID before the path can be replaced between
// inspection and open. On Windows os.Stat can defer that lookup until SameFile.
func InspectInput(path string) (os.FileInfo, error) {
	dir, name, err := store.SplitCapturePath(path)
	if err != nil {
		return nil, err
	}
	root, err := store.OpenCaptureRoot(dir)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(name)
	return info, errors.Join(err, root.Close())
}

// OpenOffline indexes an uncompressed regular capture and retains a read-only descriptor until Close.
func OpenOffline(path string) (*Offline, error) {
	info, err := InspectInput(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("capture: expected a regular file")
	}
	f, err := store.OpenCaptureFile(path)
	if err != nil {
		return nil, err
	}
	o := &Offline{file: f, initial: info, chronological: true}
	if err := o.scan(); err != nil {
		return nil, errors.Join(fmt.Errorf("capture: index record %d: %w", o.Len()+1, err), f.Close())
	}
	return o, nil
}

// Close releases the original file without writing an archive.
func (o *Offline) Close() error { o.closed.Store(true); return o.file.Close() }

// Len reports the number of indexed records, including frames beyond the live ring.
func (o *Offline) Len() int { return len(o.blocks)*recordsPerBlock + len(o.records) }

// recordAt resolves a file-order index in the completed blocks or the current tail.
func (o *Offline) recordAt(i int) *record {
	block := i / recordsPerBlock
	if block == len(o.blocks) {
		return &o.records[i%recordsPerBlock]
	}
	return &o.blocks[block].records[i%recordsPerBlock]
}

// Metadata returns decoded fields without frame bytes for an index in [0, Len).
func (o *Offline) Metadata(i int) store.Packet { return o.recordAt(i).packet }

// View borrows filter fields at a file-order index in [0, Len).
func (o *Offline) View(i int) store.PacketView {
	block := i / recordsPerBlock
	if block == len(o.blocks) {
		return o.records[i%recordsPerBlock].packet.View()
	}
	b := &o.blocks[block]
	pos := i % recordsPerBlock
	if b.classes != nil {
		pos = int(b.classes[pos])
	}
	return b.views[pos]
}

// ViewMatcher returns a predicate for indices in [0, Len) for use by one worker.
// The field test must be deterministic because identical views share a result.
func (o *Offline) ViewMatcher(test func(store.PacketView) bool) func(int) bool {
	return ClassifyViews(o, test)
}

// ClassifyViews maps file-order indices to a result for one worker. The classifier
// must return the same result for identical view fields. Each compact block
// retains at most one result per distinct view, regardless of packet count.
func ClassifyViews[T comparable](o *Offline, test func(store.PacketView) T) func(int) T {
	var current *recordBlock
	var hits [maxSharedViews]T
	return func(i int) T {
		n, pos := i/recordsPerBlock, i%recordsPerBlock
		if n == len(o.blocks) {
			return test(o.records[pos].packet.View())
		}
		block := &o.blocks[n]
		if block.classes == nil {
			return test(block.views[pos])
		}
		if block != current {
			for j, view := range block.views {
				hits[j] = test(view)
			}
			current = block
		}
		return hits[block.classes[pos]]
	}
}

// Chronological reports whether every frame is timed and file order is nondecreasing.
func (o *Offline) Chronological() bool { return o.chronological }

// Timestamp returns the indexed capture time and presence without copying the packet.
func (o *Offline) Timestamp(i int) (time.Time, bool) {
	p := &o.recordAt(i).packet
	return p.Time, p.HasTime()
}

// TimedBlock holds the timestamp extrema of the timed records in a half-open range.
type TimedBlock struct {
	Start, End       int
	Earliest, Latest time.Time
	Untimed          bool
}

// TimestampBlock reports whether the record belongs to a completed block.
// Untimed blocks have no extrema and can be skipped in either direction.
func (o *Offline) TimestampBlock(i int) (TimedBlock, bool) {
	block := i / recordsPerBlock
	if block >= len(o.blocks) {
		return TimedBlock{}, false
	}
	s := &o.blocks[block].summary
	start := block * recordsPerBlock
	return TimedBlock{Start: start, End: start + recordsPerBlock, Earliest: s.First, Latest: s.Last, Untimed: s.Missing == recordsPerBlock}, true
}

// CapturedLength returns the stored frame size without reading its payload.
func (o *Offline) CapturedLength(i int) int { return o.recordAt(i).size }

// Packet reads the original bytes for an indexed frame, rejecting stale offsets after file changes.
// An index outside [0, Len) returns os.ErrInvalid without reading the file.
func (o *Offline) Packet(i int) (store.Packet, error) {
	if i < 0 || i >= o.Len() {
		return store.Packet{}, os.ErrInvalid
	}
	if err := o.verify(); err != nil {
		return store.Packet{}, err
	}
	r := o.recordAt(i)
	p := r.packet
	end := r.prefix + r.size
	inline := r.inlineSuffix()
	data := make([]byte, end+inline)
	start := r.offset - int64(r.prefix)
	if _, err := o.file.ReadAt(data, start); err != nil {
		return store.Packet{}, err
	}
	// An in-place edit can preserve size and modification time.
	tail := int64(r.suffix - inline)
	scratch := r.header.verificationBuffer(tail)
	if err := scratch.verifyBytes(o.file, data, start+int64(len(data)), tail, r.digest); err != nil {
		return store.Packet{}, err
	}
	if err := r.header.verify(o.file, scratch); err != nil {
		return store.Packet{}, err
	}
	// Exclude padding, options and the trailer even if a caller reslices Raw.
	p.Raw = data[r.prefix:end:end]
	return p, nil
}

// verify detects replacement during open and writes or truncation to the open file.
func (o *Offline) verify() error {
	if o.closed.Load() {
		return os.ErrClosed
	}
	info, err := o.file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(o.initial, info) || o.initial.Size() != info.Size() || !o.initial.ModTime().Equal(info.ModTime()) {
		return errCaptureChanged
	}
	return nil
}

const (
	classicRecordHeader             = 16
	fractionOffset, frameSizeOffset = 4, 8
	eagerReadMax                    = 256 << 10 // pcapgo v1.8.1 grows a fresh buffer above this size.
)

// classicFrames reads bodies from the same buffered input as the PCAP decoder.
type classicFrames struct {
	input   *bufio.Reader
	decoder *pcapgo.Reader
	order   binary.ByteOrder
	raw     []byte
}

// read borrows a body until the next read. Decode the peeked header before discarding it.
func (r *classicFrames) read(header []byte, offset, end int64) ([]byte, gopacket.CaptureInfo, error) {
	const wireOffset = 12
	size := r.order.Uint32(header[frameSizeOffset:])
	if size <= eagerReadMax || size > r.decoder.Snaplen() {
		return r.decoder.ZeroCopyReadPacketData()
	}
	wire := r.order.Uint32(header[wireOffset:])
	if wire < size {
		return r.decoder.ZeroCopyReadPacketData()
	}
	// Avoid growing a buffer for a truncated declaration. Match pcapgo's
	// distinction between a missing body and a partially present one.
	if int64(size) > end-offset {
		if end == offset {
			return nil, gopacket.CaptureInfo{}, io.EOF
		}
		return nil, gopacket.CaptureInfo{}, io.ErrUnexpectedEOF
	}
	seconds := int64(r.order.Uint32(header))
	fraction := int64(r.order.Uint32(header[fractionOffset:]))
	info := gopacket.CaptureInfo{
		Timestamp:     time.Unix(seconds, fraction*int64(r.decoder.Resolution().ToDuration())).UTC(),
		CaptureLength: int(size),
		Length:        int(wire),
	}
	if _, err := r.input.Discard(classicRecordHeader); err != nil {
		return nil, gopacket.CaptureInfo{}, err
	}
	if cap(r.raw) < int(size) {
		r.raw = make([]byte, size)
	}
	body := r.raw[:size:size]
	_, err := io.ReadFull(r.input, body)
	return body, info, err
}

// classicIndexCapacity reserves at most one block using the fewest records that could fill a valid file.
func classicIndexCapacity(remaining int64, snapLength uint32) int64 {
	if snapLength == 0 {
		snapLength = maxRecordSize
	}
	largest := classicRecordHeader + int64(min(snapLength, maxRecordSize))
	return min(max(remaining, 0)/largest, recordsPerBlock)
}

// scan verifies the open descriptor before reading the magic number to choose the decoder.
func (o *Offline) scan() error {
	if err := o.verify(); err != nil {
		return err
	}
	input := bufio.NewReader(o.file)
	magic, err := input.Peek(4)
	if err != nil {
		return io.ErrUnexpectedEOF
	}
	if binary.LittleEndian.Uint32(magic) == sectionType {
		return o.scanNG(input)
	}
	if magic[0] == 0x1f && magic[1] == 0x8b {
		return errors.New("decompress the capture before browsing")
	}
	// Both big-endian PCAP magic values start with the same byte. Peek's
	// slice is only valid until the next read, so retain the order now.
	const bigEndianPrefix = 0xa1
	var order binary.ByteOrder = binary.LittleEndian
	if magic[0] == bigEndianPrefix {
		order = binary.BigEndian
	}
	const globalHeader, linkOffset = 24, 20
	global, err := input.Peek(globalHeader)
	if err != nil {
		return io.ErrUnexpectedEOF
	}
	globalRef := indexHeader(0, global, nil)
	// Read the full word before NewReader consumes the buffer and narrows the link type.
	link := order.Uint32(global[linkOffset:])
	reader, err := pcapgo.NewReader(input)
	if err != nil {
		return err
	}
	if !validPCAPLinkFlags(link) {
		return errors.New("reserved pcap link-type bits")
	}
	iface := pcapgo.NgInterface{LinkType: reader.LinkType(), Name: "pcap", SnapLength: reader.Snaplen()}
	reader.SetSnaplen(min(iface.SnapLength, maxRecordSize))
	frames := classicFrames{input: input, decoder: reader, order: order}
	ticksPerSecond := int64(time.Second / reader.Resolution().ToDuration())
	offset := int64(globalHeader)
	o.records = make([]record, 0, classicIndexCapacity(o.initial.Size()-offset, iface.SnapLength))
	for offset < o.initial.Size() {
		// pcapgo shares this buffered reader. Check the original fraction
		// before time.Unix can normalize it or scaling can overflow.
		header, err := input.Peek(classicRecordHeader)
		if err != nil {
			return io.ErrUnexpectedEOF
		}
		if int64(order.Uint32(header[fractionOffset:])) >= ticksPerSecond {
			return errors.New("invalid pcap timestamp fraction")
		}
		// With no declared limit pcapgo falls back to 256 KiB. Use this record's
		// bounded size so small packets still need only a small read buffer.
		if iface.SnapLength == 0 {
			reader.SetSnaplen(min(order.Uint32(header[frameSizeOffset:]), maxRecordSize))
		}
		// Peek aliases the reader buffer, which may refill while reading the payload.
		var prefix [classicRecordHeader]byte
		copy(prefix[:], header)
		offset += classicRecordHeader
		data, ci, err := frames.read(header, offset, o.initial.Size())
		if err != nil {
			return err
		}
		if err := o.add(prefix[:], data, nil, ci, iface, offset, globalRef); err != nil {
			return err
		}
		offset += int64(len(data))
	}
	return o.verify()
}

// validPCAPLinkFlags permits the FCS length and its presence flag alongside the 16-bit link type.
func validPCAPLinkFlags(word uint32) bool {
	const reserved = 0x0bff0000 // Reserved3 occupies bits 16–25 and R occupies bit 27.
	return word&reserved == 0
}

// shortEthernet detects captures too short for the decoder to expose any layers.
func shortEthernet(link layers.LinkType, size int) bool {
	const headerBytes = 14
	return link == layers.LinkTypeEthernet && size < headerBytes
}

// add copies decoded metadata only. A timestamp-less simple packet must not inherit the wall clock.
func (o *Offline) add(prefix, data, suffix []byte, ci gopacket.CaptureInfo, iface pcapgo.NgInterface, offset int64, header *captureHeader) error {
	if len(data) == 0 || len(data) > maxRecordSize || len(data) > ci.Length {
		return errors.New("invalid captured frame length")
	}
	// Keep both formats consistent with the interface that will be exported.
	if iface.SnapLength != 0 && int64(len(data)) > int64(iface.SnapLength) {
		return errors.New("captured frame exceeds declared snapshot length")
	}
	// Only a Simple Packet Block has this prefix and no explicit captured length.
	// pcapgo can clamp a short body at the trailer. It must reach one of the two limits above.
	if len(prefix) == blockHeader && len(data) != ci.Length && int64(len(data)) != int64(iface.SnapLength) {
		return errors.New("short simple packet data")
	}
	packet := store.Packet{Time: ci.Timestamp, Length: ci.Length, Iface: iface.Name, Proto: store.ProtoOther}
	var signals frameSignals
	if !shortEthernet(iface.LinkType, len(data)) {
		raw := gopacket.NewPacket(data, iface.LinkType, gopacket.NoCopy)
		raw.Metadata().CaptureInfo = ci
		decodeLayers(raw, &packet)
		signals = observeSignals(raw)
	}
	// Only enhanced and legacy PCAPNG packet headers carry the full timestamp prefix.
	packet.ExplicitTime = len(prefix) == packetPrefix
	packet.InterfaceOffset = header.offset
	if header.section != nil {
		packet.SectionOffset = header.section.offset
	}
	packet.SnapLength = iface.SnapLength
	packet.LinkType, packet.HasLinkType = uint16(iface.LinkType), true
	// Hash the original wire representation, including lengths and timestamp fields.
	h := sha256.New()
	h.Write(prefix)
	h.Write(data)
	h.Write(suffix)
	var digest [sha256.Size]byte
	h.Sum(digest[:0])
	o.appendRecord(record{
		packet: packet, offset: offset, size: len(data), prefix: len(prefix), suffix: len(suffix),
		signals: signals, digest: digest, header: header,
	})
	return nil
}

// appendRecord checks ordering against the previous tail before rolling over a full block.
func (o *Offline) appendRecord(r record) {
	n := len(o.records)
	if o.chronological {
		o.chronological = r.packet.HasTime() && (n == 0 || !r.packet.Time.Before(o.records[n-1].packet.Time))
	}
	// Avoid copying the entire index when a large capture outgrows its backing array.
	if n == recordsPerBlock {
		o.blocks = append(o.blocks, completeBlock(o.records))
		o.records = make([]record, 0, recordsPerBlock)
	} else if n == cap(o.records) {
		// Only the first block starts from an estimate. Double its capacity
		// without retaining space past the block boundary after rollover.
		grown := make([]record, n, min(recordsPerBlock, max(1, 2*n)))
		copy(grown, o.records)
		o.records = grown
	}
	o.records = append(o.records, r)
}

const (
	sectionType         = 0x0a0d0d0a
	byteOrderMagic      = 0x1a2b3c4d
	interfaceBlock      = 1
	simpleBlock         = 3
	nameBlock           = 4
	statisticsBlock     = 5
	secretsBlock        = 10
	enhancedBlock       = 6
	legacyBlock         = 2
	copyableCustomBlock = 0x00000bad
	localCustomBlock    = 0x40000bad
	blockHeader         = 12
	packetPrefix        = 28
	capturedOffset      = 20
	trailerSize         = 4
)

// headerFingerprint retains one small wire header for the duration of a scan.
// Repeated sections still need separate file offsets and section ownership.
type headerFingerprint struct {
	data   [sha256.BlockSize]byte
	size   int
	digest [sha256.Size]byte
}

// index reuses a checksum only for an exact match before decoder adaptation.
func (h *headerFingerprint) index(offset int64, data []byte, section *captureHeader) *captureHeader {
	if h.size > 0 && bytes.Equal(h.data[:h.size], data) {
		return &captureHeader{section: section, offset: offset, size: int64(h.size), digest: h.digest}
	}
	header := indexHeader(offset, data, section)
	if len(data) <= len(h.data) {
		h.size = copy(h.data[:], data)
		h.digest = header.digest
	}
	return header
}

// Keep storage constant even when the interface table reaches the decoder limit.
const reusableInterfaces = 4

// ngInterfaceRef keeps the label, clock, snapshot limit and file position local to one section.
type ngInterfaceRef struct {
	label      string
	header     *captureHeader
	resolution pcapgo.NgResolution
	snapLength uint32
}

// blockTail holds the unconsumed portion of a single validated decoder block.
type blockTail []byte

// Read copies at most one block, reporting EOF once the tail is exhausted.
func (p *blockTail) Read(dst []byte) (int, error) {
	if len(*p) == 0 {
		return 0, io.EOF
	}
	n := copy(dst, *p)
	*p = (*p)[n:]
	return n, nil
}

// ngBlocks feeds one block at a time to pcapgo so decoder read-ahead cannot hide frame offsets.
type ngBlocks struct {
	sectionFingerprint    headerFingerprint
	interfaceFingerprints [reusableInterfaces]headerFingerprint
	input                 *bufio.Reader
	decoder               *pcapgo.NgReader
	order                 binary.ByteOrder
	block                 []byte
	remaining             blockTail
	large                 []byte
	header                [packetPrefix + trailerSize]byte
	interfaces            []ngInterfaceRef
	unnamedIndex          int
	unnamedLabel          string
	section               *captureHeader
	sectionLength         uint64
	offset                int64
}

// newReader couples block indexing to the interfaces retained by the decoder.
func (b *ngBlocks) newReader() (*pcapgo.NgReader, error) {
	reader, err := pcapgo.NewNgReader(b, pcapgo.NgReaderOptions{WantMixedLinkType: true})
	b.decoder = reader
	return reader, err
}

// decoderPacket passes large plain frames to pcapgo as headers only. Above its
// eager-read limit pcapgo v1.8.1 grows a second copy even on zero-copy reads.
func (b *ngBlocks) decoderPacket(prefix, captured uint32) []byte {
	size := prefix + trailerSize
	if captured <= eagerReadMax || len(b.block)-int(size) != paddedSize(int(captured)) {
		return b.block
	}

	// Preserve the complete original block for offsets, metadata and hashing.
	b.large = slices.Clip(b.block[prefix : prefix+captured])
	header := b.header[:size]
	copy(header, b.block[:prefix])
	const lengthOffset = 4
	b.order.PutUint32(header[lengthOffset:], size)
	b.order.PutUint32(header[prefix:], size)
	// Simple packets have no captured length. pcapgo limits them to the bytes held.
	if prefix == packetPrefix {
		b.order.PutUint32(header[capturedOffset:], 0)
	}
	return header
}

// nextPacket borrows payload bytes until the next read, after pcapgo accepts the metadata.
func (b *ngBlocks) nextPacket() ([]byte, gopacket.CaptureInfo, error) {
	b.large = nil
	data, ci, err := b.decoder.ZeroCopyReadPacketData()
	if err == nil && b.large != nil {
		data = b.large
		ci.CaptureLength = len(data)
	}
	return data, ci, err
}

// checkSectionLength counts all blocks after the header, including unknown block types.
func (b *ngBlocks) checkSectionLength() error {
	const unspecified = ^uint64(0)
	if b.section == nil || b.sectionLength == unspecified {
		return nil
	}
	end := b.offset + int64(len(b.block))
	actual := end - b.section.offset - b.section.size
	if actual < 0 {
		return errors.New("pcapng section ends before its header")
	}
	if uint64(actual) != b.sectionLength {
		return errors.New("pcapng section length disagrees with block boundaries")
	}
	return nil
}

// Read keeps a truncated block distinct from a clean end of capture.
func (b *ngBlocks) Read(dst []byte) (int, error) {
	n, err := b.readBlock(dst)
	// pcapgo treats a bare unexpected EOF before the first delivered byte as clean EOF.
	// We validate the entire block before delivering its first byte.
	if err == io.ErrUnexpectedEOF {
		return n, fmt.Errorf("incomplete pcapng block: %w", err)
	}
	return n, err
}

// simpleLength applies the first interface's snapshot limit to the original packet length.
func (b *ngBlocks) simpleLength(header []byte) uint32 {
	const originalOffset = 8
	wire := b.order.Uint32(header[originalOffset:])
	if len(b.interfaces) != 0 {
		if snap := b.interfaces[0].snapLength; snap != 0 {
			return min(wire, snap)
		}
	}
	return wire
}

// plainPacket allows extra space only for fixed framing around a bounded, option-free packet.
func (b *ngBlocks) plainPacket(size uint32) bool {
	const enhancedFraming = packetPrefix + trailerSize
	if size > maxRecordSize+enhancedFraming {
		return false
	}
	header, err := b.input.Peek(packetPrefix)
	if err != nil {
		return false
	}
	framing := enhancedFraming
	var captured uint32
	switch b.order.Uint32(header) {
	case enhancedBlock:
		captured = b.order.Uint32(header[capturedOffset:])
	case simpleBlock:
		framing = blockHeader + trailerSize
		captured = b.simpleLength(header)
	default:
		return false
	}
	return captured <= maxRecordSize && paddedSize(int(captured)) == int(size)-framing
}

// readBlock bounds each allocation and validates both block lengths before decoding options or data.
func (b *ngBlocks) readBlock(dst []byte) (int, error) {
	for len(b.remaining) == 0 {
		header, err := b.input.Peek(blockHeader)
		if err != nil {
			if len(header) != 0 {
				return 0, io.ErrUnexpectedEOF
			}
			return 0, err
		}
		if binary.LittleEndian.Uint32(header) == sectionType {
			if err := b.checkSectionLength(); err != nil {
				return 0, err
			}
			b.order = binary.LittleEndian
			if binary.BigEndian.Uint32(header[8:]) == byteOrderMagic {
				b.order = binary.BigEndian
			}
		}
		size := b.order.Uint32(header[4:])
		if size < blockHeader || size%4 != 0 || size > maxRecordSize && !b.plainPacket(size) {
			return 0, errors.New("invalid pcapng block size")
		}
		b.offset += int64(len(b.block))
		// ReadFull replaces every byte before validation or delivery.
		b.block = slices.Grow(b.block[:0], int(size))[:size]
		if _, err := io.ReadFull(b.input, b.block); err != nil {
			return 0, err
		}
		if b.order.Uint32(b.block[len(b.block)-trailerSize:]) != size {
			return 0, errors.New("pcapng block lengths disagree")
		}
		decoder := b.block
		switch b.order.Uint32(b.block) {
		case sectionType:
			const sectionPrefix, lengthOffset = 24, 16
			if size < sectionPrefix+trailerSize {
				return 0, io.ErrUnexpectedEOF
			}
			if _, err := b.validateOptions(b.block[sectionPrefix:len(b.block)-trailerSize], sectionType); err != nil {
				return 0, err
			}
			b.interfaces = b.interfaces[:0]
			b.section = b.sectionFingerprint.index(b.offset, b.block, nil)
			b.sectionLength = b.order.Uint64(b.block[lengthOffset:])
			// PCAPNG 1.2 uses the 1.0 layout. Adapt only pcapgo's input after
			// fingerprinting the original bytes for detail and export checks.
			const majorOffset, minorOffset = 12, 14
			const currentMajor, currentMinor, compatibleMinor = 1, 0, 2
			if b.order.Uint16(b.block[majorOffset:]) == currentMajor && b.order.Uint16(b.block[minorOffset:]) == compatibleMinor {
				b.order.PutUint16(b.block[minorOffset:], currentMinor)
			}
		case interfaceBlock:
			const interfacePrefix, snapOffset = 16, 12
			if size < interfacePrefix+trailerSize {
				return 0, io.ErrUnexpectedEOF
			}
			// Once pcapgo drops an interface it drops the rest of this section's
			// descriptors. Validate them all, but fingerprint only candidates,
			// before adapting any clock options for the decoder.
			var header *captureHeader
			if b.decoder == nil || b.decoder.NInterfaces() == len(b.interfaces) {
				// Collisions only replace a hint. The complete original bytes decide a match.
				slot := len(b.interfaces) % reusableInterfaces
				header = b.interfaceFingerprints[slot].index(b.offset, b.block, b.section)
			}
			resolution, err := b.validateOptions(b.block[interfacePrefix:len(b.block)-trailerSize], interfaceBlock)
			if err != nil {
				return 0, err
			}
			if header != nil {
				b.interfaces = append(b.interfaces, ngInterfaceRef{
					header: header, resolution: resolution, snapLength: b.order.Uint32(b.block[snapOffset:]),
				})
			}
		case nameBlock:
			const recordsOffset = 8
			if err := b.validateNames(b.block[recordsOffset : len(b.block)-trailerSize]); err != nil {
				return 0, err
			}
			// The browser uses numeric addresses. Keep offsets but do not cache names in pcapgo.
			continue
		case secretsBlock:
			const secretsPrefix, lengthOffset = 16, 12
			if size < secretsPrefix+trailerSize {
				return 0, errors.New("incomplete pcapng secrets header")
			}
			length := b.order.Uint32(b.block[lengthOffset:])
			body := b.block[secretsPrefix : len(b.block)-trailerSize]
			if int64(length) > int64(len(body)) {
				return 0, errors.New("pcapng secrets data exceeds block")
			}
			if _, err := b.validateOptions(body[paddedSize(int(length)):], secretsBlock); err != nil {
				return 0, err
			}
			// Keep the original offsets without passing unused secrets to the decoder.
			continue
		case copyableCustomBlock, localCustomBlock:
			// A bare 12-byte block has no room for the mandatory enterprise number.
			if size == blockHeader {
				return 0, errors.New("missing pcapng custom block enterprise number")
			}
		case statisticsBlock:
			const statisticsPrefix = 20 // Block header, interface ID and timestamp.
			if size < statisticsPrefix+trailerSize {
				return 0, io.ErrUnexpectedEOF
			}
			if _, err := b.validateOptions(b.block[statisticsPrefix:len(b.block)-trailerSize], statisticsBlock); err != nil {
				return 0, err
			}
		case simpleBlock:
			captured := b.simpleLength(b.block)
			if size < blockHeader+trailerSize || captured > maxRecordSize {
				return 0, errors.New("invalid simple packet")
			}
			decoder = b.decoderPacket(blockHeader, captured)
		case enhancedBlock, legacyBlock:
			if size < packetPrefix+trailerSize || b.order.Uint32(b.block[capturedOffset:]) > size-packetPrefix-trailerSize {
				return 0, io.ErrUnexpectedEOF
			}
			if err := b.validatePacketOptions(); err != nil {
				return 0, err
			}
			decoder = b.decoderPacket(packetPrefix, b.order.Uint32(b.block[capturedOffset:]))
		}
		b.remaining = decoder
	}
	return b.remaining.Read(dst)
}

// validateNames separates the mandatory record terminator from the optional DNS fields.
// Block alignment guarantees a complete four-byte header on every iteration.
func (b *ngBlocks) validateNames(records []byte) error {
	const (
		end = iota
		ipv4
		ipv6
		eui48
		eui64
	)
	const header, lengthOffset = 4, 2
	const eui48Bytes, eui64Bytes = 6, 8
	for len(records) != 0 {
		kind := b.order.Uint16(records)
		size := int(b.order.Uint16(records[lengthOffset:]))
		records = records[header:]
		if size > len(records) {
			return errors.New("pcapng name record exceeds block")
		}
		var address int
		switch kind {
		case end:
			if size != 0 {
				return errors.New("invalid pcapng name record terminator")
			}
			_, err := b.validateOptions(records, nameBlock)
			return err
		case ipv4:
			address = net.IPv4len
		case ipv6:
			address = net.IPv6len
		case eui48:
			address = eui48Bytes
		case eui64:
			address = eui64Bytes
		}
		if address != 0 {
			if size <= address {
				return errors.New("missing pcapng address name")
			}
			names := records[address:size]
			for len(names) != 0 {
				name, rest, terminated := bytes.Cut(names, []byte{0})
				if !terminated || len(name) == 0 || !utf8.Valid(name) {
					return errors.New("invalid pcapng address name")
				}
				names = rest
			}
		}
		records = records[paddedSize(size):]
	}
	return errors.New("missing pcapng name record terminator")
}

// paddedSize rounds a bounded packet or option length up to a PCAPNG word.
func paddedSize(size int) int {
	const mask = 3
	return (size + mask) &^ mask
}

// validatePacketOptions checks word-aligned packet options before pcapgo skips legacy options.
func (b *ngBlocks) validatePacketOptions() error {
	// Read has already bounded the captured length and checked block alignment.
	captured := int(b.order.Uint32(b.block[capturedOffset:]))
	start := packetPrefix + paddedSize(captured)
	_, err := b.validateOptions(b.block[start:len(b.block)-trailerSize], b.order.Uint32(b.block))
	return err
}

const (
	enhancedQueue         = 6
	enhancedProcessThread = 8
)

// packetOptions tracks single-value fields within one enhanced or legacy packet.
// Queue is the last single-value option. Verdicts and process/thread pairs can repeat.
type packetOptions [enhancedQueue + 1]bool

// validate checks option widths and multiplicity while preserving opaque extensions.
func (seen *packetOptions) validate(kind uint32, code uint16, length int) error {
	const (
		flags, hash, drops, packetID, verdict = 2, 3, 4, 5, 7
		wordBytes, doubleWordBytes            = 4, 8
	)
	name := "enhanced"
	if kind == legacyBlock {
		// Only the flag word and hash options are defined for legacy packets.
		if code != flags && code != hash {
			return nil
		}
		name = "legacy"
	}
	var width int
	switch code {
	case flags, enhancedQueue:
		width = wordBytes
	case drops, packetID, enhancedProcessThread:
		width = doubleWordBytes
	case hash, verdict:
		// Each occurrence must identify its own algorithm or verdict type.
		if length == 0 {
			return fmt.Errorf("invalid pcapng %s packet option length", name)
		}
		return nil
	default:
		return nil
	}
	if length != width {
		return fmt.Errorf("invalid pcapng %s packet option length", name)
	}
	if code == enhancedProcessThread {
		return nil
	}
	if seen[code] {
		return fmt.Errorf("duplicate pcapng %s packet option", name)
	}
	seen[code] = true
	return nil
}

const interfaceZoneName = 18

// interfaceOptions tracks single-value metadata within one interface description.
type interfaceOptions [interfaceZoneName + 1]bool

// validate checks the non-clock fields in PCAPNG table 3 and leaves extensions opaque.
func (fields *interfaceOptions) validate(code uint16, length int) error {
	const (
		name, description, ipv4, ipv6            = 2, 3, 4, 5
		mac, eui, speed, zone, filter, osName    = 6, 7, 8, 10, 11, 12
		fcs, hardware, txSpeed, rxSpeed          = 13, 15, 16, 17
		addressAndMask, addressAndPrefix         = 8, 17
		macBytes, wideBytes, zoneBytes, fcsBytes = 6, 8, 4, 1
	)
	var width int
	switch code {
	case ipv4:
		width = addressAndMask
	case ipv6:
		width = addressAndPrefix
	case mac:
		width = macBytes
	case eui, speed, txSpeed, rxSpeed:
		width = wideBytes
	case zone:
		width = zoneBytes
	case fcs:
		width = fcsBytes
	case filter:
		if length == 0 {
			return errors.New("missing pcapng interface filter type")
		}
	case name, description, osName, hardware, interfaceZoneName:
	// Variable-length text.
	default:
		return nil
	}
	if width != 0 && length != width {
		return errors.New("invalid pcapng interface option length")
	}
	if code == ipv4 || code == ipv6 {
		return nil
	}
	if fields[code] {
		return errors.New("duplicate pcapng interface option")
	}
	fields[code] = true
	return nil
}

// validateOptions checks aligned option bounds and returns the interface clock before decoder adaptation.
func (b *ngBlocks) validateOptions(options []byte, kind uint32) (pcapgo.NgResolution, error) {
	const defaultClock, decoderLimit, decoderNanoseconds = 6, 63, 9
	clock := pcapgo.NgResolution(defaultClock)
	const resolutionCode = 9
	const offsetCode, offsetSize = 14, 8
	const binarySeconds = 0x80
	const word = 4
	const lengthOffset = 2
	const endOfOptions = 0
	const copyableText, copyableBinary, localText, localBinary = 2988, 2989, 19372, 19373
	const startTime, delivered, statisticSize = 2, 8, 8
	var seenStatistics [delivered + 1]bool
	const dnsName, dnsIPv4, dnsIPv6 = 2, 3, 4
	var seenMetadata uint16
	var seenResolution, seenOffset bool
	var packetFields packetOptions
	var metadata interfaceOptions
	for len(options) != 0 {
		length := int(b.order.Uint16(options[lengthOffset:]))
		code := b.order.Uint16(options)
		if code == endOfOptions && (length != 0 || len(options) != word) {
			return 0, errors.New("invalid pcapng option terminator")
		}
		options = options[word:]
		if length > len(options) {
			return 0, errors.New("pcapng option exceeds block")
		}
		switch code {
		case copyableText, copyableBinary, localText, localBinary:
			// Alignment padding is outside the option's enterprise number.
			if length < word {
				return 0, errors.New("incomplete pcapng custom option enterprise number")
			}
		}
		if kind == interfaceBlock {
			if err := metadata.validate(code, length); err != nil {
				return 0, err
			}
		}
		if kind == enhancedBlock || kind == legacyBlock {
			if err := packetFields.validate(kind, code, length); err != nil {
				return 0, err
			}
		}
		// Section hardware, OS and application use the same three single-value
		// codes as the DNS server name and addresses in name resolution blocks.
		if (kind == sectionType || kind == nameBlock) && code >= dnsName && code <= dnsIPv6 {
			mask := uint16(1) << code
			if seenMetadata&mask != 0 {
				return 0, errors.New("duplicate pcapng metadata option")
			}
			seenMetadata |= mask
		}
		if kind == nameBlock && (code == dnsIPv4 && length != net.IPv4len || code == dnsIPv6 && length != net.IPv6len) {
			return 0, errors.New("invalid pcapng DNS address length")
		}
		// The two timestamps and five standard counters each occupy eight bytes.
		if kind == statisticsBlock && code >= startTime && code <= delivered {
			if length != statisticSize {
				return 0, errors.New("invalid pcapng statistics option length")
			}
			if seenStatistics[code] {
				return 0, errors.New("duplicate pcapng statistics option")
			}
			seenStatistics[code] = true
		}
		if kind == interfaceBlock && code == offsetCode {
			if seenOffset {
				return 0, errors.New("duplicate pcapng timestamp offset")
			}
			seenOffset = true
			if length != offsetSize {
				return 0, errors.New("invalid pcapng timestamp offset length")
			}
		}
		if kind == interfaceBlock && code == resolutionCode {
			if seenResolution {
				return 0, errors.New("duplicate pcapng timestamp resolution")
			}
			seenResolution = true
			if length != 1 {
				return 0, errors.New("invalid pcapng timestamp resolution length")
			}
			// pcapgo treats decimal zero as omission. Binary 2^0 is the same one tick per second.
			if options[0] == 0 {
				options[0] = binarySeconds
			}
			clock = pcapgo.NgResolution(options[0])
			// pcapgo requires a denominator that fits uint64. packetTime uses
			// the original clock and raw words, ignoring this placeholder.
			if clock.Exponent() > decoderLimit {
				options[0] = decoderNanoseconds
			}
		}
		options = options[paddedSize(length):]
	}
	return clock, nil
}

// splitTicks returns unsigned whole seconds and truncates only the subnanosecond fraction.
func splitTicks(ticks uint64, resolution pcapgo.NgResolution) (uint64, uint64) {
	const nanos = uint64(time.Second)
	exponent := resolution.Exponent()
	if resolution.Binary() {
		// Align the fraction at the top of a word. The high product keeps
		// whole nanoseconds. Apply any exponent beyond the word afterwards.
		const word = 64
		digits := min(exponent, word)
		fraction, _ := bits.Mul64(ticks<<(word-digits), nanos)
		return ticks >> exponent, fraction >> (exponent - digits)
	}
	// Discard subnanosecond decimal digits before scaling to avoid overflow.
	const base, precision = 10, 9
	digits := min(exponent, precision)
	for range exponent - digits {
		ticks /= base
	}
	frequency := uint64(1)
	for range digits {
		frequency *= base
	}
	return ticks / frequency, (ticks % frequency) * (nanos / frequency)
}

// packetTime scales a full tick count before dropping subnanosecond precision.
// The decoder's integer scale factors are exact for the usual decimal clocks.
func (b *ngBlocks) packetTime(iface pcapgo.NgInterface, decoded time.Time) (time.Time, error) {
	const microseconds, nanoseconds = 6, 9
	switch iface.TimestampResolution {
	case microseconds, nanoseconds:
		// Offset addition in the decoder can wrap before conversion to signed seconds.
		if iface.TimestampOffset == 0 {
			return decoded, nil
		}
	}
	if b.order.Uint32(b.block) == simpleBlock {
		return time.Time{}, nil
	}
	const highOffset, lowOffset, wordBits = 12, 16, 32
	high := uint64(b.order.Uint32(b.block[highOffset:]))
	low := uint64(b.order.Uint32(b.block[lowOffset:]))
	ticks := high<<wordBits | low
	seconds, nanos := splitTicks(ticks, iface.TimestampResolution)
	return clockInstant(iface.TimestampOffset, seconds, nanos)
}

// clockInstant adds an unsigned elapsed time to signed offset bits without normalizing invalid fractions.
func clockInstant(offset, seconds, nanos uint64) (time.Time, error) {
	if nanos >= uint64(time.Second) {
		return time.Time{}, errors.New("invalid pcapng timestamp fraction")
	}
	// Bias the signed offset into unsigned order. Adding unsigned seconds
	// can exceed the signed range only by carrying out of this word.
	const sign uint64 = 1 << 63
	biased, carry := bits.Add64(offset^sign, seconds, 0)
	if carry != 0 {
		return time.Time{}, errors.New("pcapng timestamp exceeds signed seconds")
	}
	unix := int64(biased & math.MaxInt64)
	if biased < sign {
		unix |= math.MinInt64
	}
	// time.Time compares seconds since year one. The epoch adjustment
	// must still fit even when the Unix second itself fits in int64.
	if unix > math.MaxInt64+(time.Time{}).Unix() {
		return time.Time{}, errors.New("pcapng timestamp exceeds time range")
	}
	return time.Unix(unix, int64(nanos)).UTC(), nil
}

const recordsPerBlock = 32_768

// initialIndexCapacity bounds speculative allocation even for sparse files and long options.
func initialIndexCapacity(size int64) int64 {
	const estimatedRecordBytes = 128
	// Avoid copying most of a block for a small underestimate.
	const headroom = recordsPerBlock / 4
	estimate := size / estimatedRecordBytes
	if estimate >= recordsPerBlock-headroom {
		return recordsPerBlock
	}
	return estimate
}

// initialCapacity counts the first packet once, then estimates the unseen tail.
// A file that grew after inspection fails verification at the end of the scan.
func (b *ngBlocks) initialCapacity(size int64) int64 {
	remaining := size - b.offset - int64(len(b.block))
	return min(recordsPerBlock, 1+initialIndexCapacity(max(remaining, 0)))
}

// scanNG retains the interface and link type for each packet, including multi-section captures.
func (o *Offline) scanNG(input *bufio.Reader) error {
	blocks := &ngBlocks{input: input}
	reader, err := blocks.newReader()
	if err != nil {
		return err
	}
	for {
		data, ci, err := blocks.nextPacket()
		if err == io.EOF {
			if err := blocks.checkSectionLength(); err != nil {
				return err
			}
			return o.verify()
		}
		if err != nil {
			return err
		}
		iface, err := reader.Interface(ci.InterfaceIndex)
		if err != nil {
			return err
		}
		offset, err := blocks.frameOffset(len(data))
		if err != nil {
			return err
		}
		if o.records == nil {
			o.records = make([]record, 0, blocks.initialCapacity(o.initial.Size()))
		}
		ref := &blocks.interfaces[ci.InterfaceIndex]
		iface.TimestampResolution = ref.resolution
		ci.Timestamp, err = blocks.packetTime(iface, ci.Timestamp)
		if err != nil {
			return err
		}
		iface.Name = blocks.displayName(iface.Name, ci.InterfaceIndex)
		start := offset - blocks.offset
		suffix := blocks.block[start+int64(len(data)):]
		if err := o.add(blocks.block[:start], data, suffix, ci, iface, offset, ref.header); err != nil {
			return err
		}
	}
}

// displayName shares a printable label for the valid UTF-8 prefix before the first zero byte.
func (b *ngBlocks) displayName(name string, index int) string {
	ref := &b.interfaces[index]
	if ref.label == "" {
		// A short name must not keep a large suffix alive after indexing.
		if end := strings.IndexByte(name, '\x00'); end >= 0 {
			name = strings.Clone(name[:end])
		}
		// Replacing each invalid byte could exceed the PCAPNG option length on re-export.
		if utf8.ValidString(name) {
			ref.label = strings.Map(printable, name)
		}
		if ref.label == "" {
			ref.label = b.unnamed(index)
		}
	}
	return ref.label
}

// unnamed shares the last generated name across sections without carrying over any input text.
func (b *ngBlocks) unnamed(index int) string {
	if index == 0 {
		return "interface-0"
	}
	if index != b.unnamedIndex {
		b.unnamedLabel = "interface-" + strconv.Itoa(index)
		b.unnamedIndex = index
	}
	return b.unnamedLabel
}

// printable keeps untrusted capture labels from emitting terminal control sequences.
func printable(r rune) rune {
	if unicode.IsPrint(r) {
		return r
	}
	return '?'
}

// frameOffset checks that the decoded payload fits the current block before saving a file offset.
func (b *ngBlocks) frameOffset(captured int) (int64, error) {
	prefix := packetPrefix
	switch b.order.Uint32(b.block) {
	case simpleBlock:
		prefix = blockHeader
		// Simple packets have no options. Only word alignment can follow the payload.
		const maxPadding = 3
		if len(b.block)-trailerSize-prefix-captured > maxPadding {
			return 0, errors.New("excess simple packet data")
		}
	case enhancedBlock, legacyBlock:
	default:
		return 0, errors.New("unexpected pcapng packet block")
	}
	if prefix+captured > len(b.block)-trailerSize {
		return 0, io.ErrUnexpectedEOF
	}
	return b.offset + int64(prefix), nil
}
