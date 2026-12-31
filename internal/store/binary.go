package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

const binarySuffix = ".tv1"
const maxBinarySize = 16 << 20
const binarySignature = "TCPVIEW\x01"
const binaryHeaderSize = 16
const (
	linkKnown byte = 1 << iota
	metadataRecord
	derivedSummary
)
const (
	checksumOffset = 4
	versionOffset  = 8
)

var checksumTable = crc32.MakeTable(crc32.Castagnoli)

// segmentStem strips the format extension from a segment name.
func segmentStem(name string) string {
	return strings.TrimSuffix(strings.TrimSuffix(name, binarySuffix), archiveSuffix)
}

// field writes one bounded variable-length byte field.
func field(out, data []byte) []byte {
	return append(binary.AppendUvarint(out, uint64(len(data))), data...)
}

// binaryFields holds the timestamp, addresses, interface, protocol and literal summary in wire order.
type binaryFields [6][]byte

// summaryFits bounds the variable input used to reconstruct text, including address zones.
func (f *binaryFields) summaryFits() bool {
	const inputLimit = 128
	return len(f[0])+len(f[1])+len(f[2])+len(f[4]) <= inputLimit
}

// binaryBufferSpace bounds the record before encoding, including zoned addresses and a literal summary.
func binaryBufferSpace(p *Packet) int {
	// Six byte fields and the wire length use variable-length integers.
	const variableInts = len(binaryFields{}) + 1
	const portsAndLink = 6
	const flags = 1
	const fixed = binaryHeaderSize + len(time.RFC3339Nano) + 2*net.IPv6len +
		variableInts*binary.MaxVarintLen64 + portsAndLink + flags
	return fixed + len(p.SrcIP.Zone()) + len(p.DstIP.Zone()) + len(p.Iface) +
		len(p.Proto) + len(p.Summary) + len(p.Raw)
}

// binaryEncoder retains one validated zoned second under the writer lock.
type binaryEncoder struct {
	location *time.Location
	second   int64
	text     [len(time.RFC3339)]byte
	length   int
}

// appendTime preserves the RFC3339Nano spelling for each frame, including subsecond precision.
func (c *binaryEncoder) appendTime(dst []byte, at time.Time) ([]byte, error) {
	const dateLen = len("2006-01-02T15:04:05")
	current, location := at.Unix(), at.Location()
	if current != c.second || location != c.location {
		c.second, c.location, c.length = current, location, 0
		return at.AppendText(dst)
	}
	// Only repeated seconds need a cached prefix and zone.
	if c.length == 0 {
		whole, err := at.Truncate(time.Second).AppendText(c.text[:0])
		if err != nil {
			return nil, err
		}
		c.length = len(whole)
	}
	dst = append(dst, c.text[:dateLen]...)
	if nanos := at.Nanosecond(); nanos != 0 {
		// Add a leading digit so all nine decimal places survive the conversion.
		const leading = int64(time.Second)
		fraction := len(dst)
		dst = strconv.AppendInt(dst, leading+int64(nanos), 10)
		dst[fraction] = '.'
		for dst[len(dst)-1] == '0' {
			dst = dst[:len(dst)-1]
		}
	}
	return append(dst, c.text[dateLen:c.length]...), nil
}

// encode copies p into a bounded CRC32C record. Only HDD writers may elide exact v1 summaries.
func (c *binaryEncoder) encode(dst []byte, p *Packet, hdd bool) ([]byte, error) {
	if err := p.ValidatePayload(); err != nil {
		return nil, err
	}
	out := dst[:0]
	out = append(out, make([]byte, binaryHeaderSize)...)
	var text [summaryCapacity]byte
	ts, err := c.appendTime(text[:0], p.Time)
	if err != nil {
		return nil, err
	}
	// Zoned addresses may grow beyond these stack buffers.
	var srcBuf, dstBuf [net.IPv6len]byte
	src, err := p.SrcIP.AppendBinary(srcBuf[:0])
	if err != nil {
		return nil, err
	}
	dest, err := p.DstIP.AppendBinary(dstBuf[:0])
	if err != nil {
		return nil, err
	}
	values := binaryFields{ts, src, dest, []byte(p.Iface), []byte(p.Proto), []byte(p.Summary)}
	var flags byte
	if p.HasLinkType {
		flags = linkKnown
	}
	if p.MetadataOnly {
		flags |= metadataRecord
	} else if hdd && values.summaryFits() && string(p.appendSummaryV1(ts)) == p.Summary {
		values[5] = nil
		flags |= derivedSummary
	}
	for _, value := range values {
		out = field(out, value)
	}
	out = binary.LittleEndian.AppendUint16(out, p.SrcPort)
	out = binary.LittleEndian.AppendUint16(out, p.DstPort)
	out = binary.LittleEndian.AppendUint16(out, p.LinkType)
	out = binary.AppendVarint(out, int64(p.Length))
	out = append(out, flags)
	out = append(out, p.Raw...)
	body := out[binaryHeaderSize:]
	size := len(body)
	if size > maxBinarySize {
		return nil, errors.New("oversized frame")
	}
	binary.LittleEndian.PutUint32(out, uint32(size))
	copy(out[versionOffset:], binarySignature)
	binary.LittleEndian.PutUint32(out[checksumOffset:], crc32.Checksum(body, checksumTable))
	return out, nil
}

// binaryClock holds one validated RFC3339 second and its zone within a segment scan.
type binaryClock struct {
	second time.Time
	text   []byte
}

// parse reuses the calendar and zone only for an exact match. Every fractional
// digit is checked, including digits beyond nanosecond precision.
func (c *binaryClock) parse(data []byte) (time.Time, error) {
	const dateSize = len("2006-01-02T15:04:05")
	if c.text != nil && bytes.HasPrefix(data, c.text[:dateSize]) {
		tail, decimal := bytes.CutPrefix(data[dateSize:], []byte("."))
		digits, zone := bytes.CutSuffix(tail, c.text[dateSize:])
		if decimal && zone {
			if len(digits) == 0 {
				return time.Time{}, errors.New("empty fractional timestamp")
			}
			const radix = 10
			scale := time.Second / radix
			var fraction time.Duration
			for _, digit := range digits {
				if digit < '0' || digit > '9' {
					return time.Time{}, errors.New("invalid fractional timestamp")
				}
				fraction += time.Duration(digit-'0') * scale
				scale /= radix
			}
			return c.second.Add(fraction), nil
		}
	}
	var stamp time.Time
	if err := stamp.UnmarshalText(data); err != nil {
		return time.Time{}, err
	}
	c.second = stamp.Truncate(time.Second)
	// The decoder also accepts offsets that cannot be emitted as strict RFC3339.
	text, err := c.second.AppendText(c.text[:0])
	if err != nil {
		c.text = nil
	} else {
		c.text = text
	}
	return stamp, nil
}

// binaryDecoder shares immutable labels and one calendar second within an individual read.
type binaryDecoder struct {
	clock                 binaryClock
	iface, proto, summary string
}

// reuseBinaryText copies changed labels out of the refillable record buffer.
func reuseBinaryText(previous string, field []byte) string {
	if previous == string(field) {
		return previous
	}
	return string(field)
}

// decodeBinary validates the full record and returns only its timestamp for unmatched frames.
func (d *binaryDecoder) decodeBinary(data []byte, window *packetWindow) (Packet, bool, error) {
	var p Packet
	var values binaryFields
	for i := range values {
		size, n := binary.Uvarint(data)
		if n <= 0 {
			return Packet{}, false, errors.New("invalid field length")
		}
		data = data[n:]
		if size > uint64(len(data)) {
			return Packet{}, false, io.ErrUnexpectedEOF
		}
		values[i] = data[:size]
		data = data[size:]
	}
	var err error
	p.Time, err = d.clock.parse(values[0])
	if err != nil {
		return Packet{}, false, err
	}
	if err := p.SrcIP.UnmarshalBinary(values[1]); err != nil {
		return Packet{}, false, err
	}
	if err := p.DstIP.UnmarshalBinary(values[2]); err != nil {
		return Packet{}, false, err
	}
	const portBytes = 6 // Source, destination and link type are consecutive uint16 fields.
	if len(data) < portBytes {
		return Packet{}, false, io.ErrUnexpectedEOF
	}
	p.SrcPort = binary.LittleEndian.Uint16(data)
	p.DstPort = binary.LittleEndian.Uint16(data[2:])
	p.LinkType = binary.LittleEndian.Uint16(data[4:])
	data = data[portBytes:]
	length, n := binary.Varint(data)
	if n <= 0 {
		return Packet{}, false, errors.New("invalid packet length")
	}
	if n == len(data) {
		return Packet{}, false, io.ErrUnexpectedEOF
	}
	flags := data[n]
	p.HasLinkType, p.MetadataOnly = flags&linkKnown != 0, flags&metadataRecord != 0
	raw := data[n+1:]
	if len(raw) != 0 {
		p.Raw = raw
	}
	if err := p.ValidatePayload(); err != nil {
		return Packet{}, false, err
	}
	derived := flags&derivedSummary != 0
	if derived && (p.MetadataOnly || len(values[5]) != 0 || !values.summaryFits()) {
		return Packet{}, false, errors.New("invalid derived summary")
	}
	if !window.contains(p.Time) {
		return Packet{Time: p.Time}, false, nil
	}
	d.iface = reuseBinaryText(d.iface, values[3])
	d.proto = reuseBinaryText(d.proto, values[4])
	d.summary = reuseBinaryText(d.summary, values[5])
	p.Iface, p.Proto, p.Summary = d.iface, Proto(d.proto), d.summary
	p.Length = int(length)
	if derived {
		// Parsing can normalize +00:00 to Z. Copy the exact prefix before appending into it.
		var text [summaryCapacity]byte
		p.Summary = string(p.appendSummaryV1(append(text[:0], values[0]...)))
	}
	return p, true, nil
}

// readBinary reads only complete frames within a fixed snapshot.
func readBinary(input io.Reader) ([]Packet, int, error) {
	return decodeBinarySection(input, "", nil, nil)
}

// decodeBinarySection tracks complete frame boundaries during historical scans.
func decodeBinarySection(input io.Reader, path string, idx *sessionIndex, window *packetWindow) ([]Packet, int, error) {
	var start int64
	r := recordReader{input: input}
	var frames []Packet
	if window != nil {
		frames = slices.Grow(window.buffer, window.reserved)
	}
	var decoder binaryDecoder
	skipped := 0
	corrupt := func() ([]Packet, int, error) { return frames, skipped + 1, &CorruptLinesError{Lines: skipped + 1} }
	for {
		header, err := r.take(binaryHeaderSize)
		if err != nil {
			if err == io.EOF {
				if skipped != 0 {
					return frames, skipped, &CorruptLinesError{Lines: skipped}
				}
				return frames, 0, nil
			}
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return corrupt()
			}
			return nil, 0, err
		}
		if string(header[versionOffset:]) != binarySignature {
			return corrupt()
		}
		size := binary.LittleEndian.Uint32(header)
		if size > maxBinarySize {
			return corrupt()
		}
		// A body crossing a block boundary can reuse the header's storage.
		expected := binary.LittleEndian.Uint32(header[checksumOffset:])
		body, err := r.take(int(size))
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return corrupt()
			}
			return nil, 0, err
		}
		if crc32.Checksum(body, checksumTable) != expected {
			skipped++
			continue
		}
		frame, match, err := decoder.decodeBinary(body, window)
		if err != nil {
			skipped++
			continue
		}
		end := start + binaryHeaderSize + int64(size)
		idx.add(path, frame.Time, start, end)
		start = end
		if match {
			frames = append(frames, frame)
			// Raw aliases the block. Never refill over a retained frame.
			r.free = r.unread[:0]
		}
	}
}

// recordReader keeps complete bodies in the block read from disk. Only split
// records need a copy of their unconsumed prefix.
type recordReader struct {
	input        io.Reader
	free, unread []byte
	err          error
}

// take returns a capacity-limited slice and defers read errors until buffered bytes run out.
func (r *recordReader) take(size int) ([]byte, error) {
	if len(r.unread) < size {
		return r.more(size)
	}
	return r.claim(size), nil
}

// claim exposes exactly one header or body already present in the current block.
func (r *recordReader) claim(size int) []byte {
	data := r.unread[:size:size]
	r.unread = r.unread[size:]
	return data
}

// more distinguishes a short final record from a clean end of the snapshot.
func (r *recordReader) more(size int) ([]byte, error) {
	if r.err == nil {
		r.fill(size)
	}
	if len(r.unread) < size {
		if r.err == io.EOF && len(r.unread) > 0 {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, r.err
	}
	return r.claim(size), nil
}

// fill reuses unclaimed space and bounds consecutive empty reads as bufio.Reader does.
func (r *recordReader) fill(size int) {
	const maxEmptyReads = 100
	r.free = r.recordBuffer(size)
	copied := copy(r.free, r.unread)
	r.unread = r.free[:copied]
	empty := 0
	for len(r.unread) < size {
		n, err := r.input.Read(r.unread[len(r.unread):cap(r.unread)])
		r.unread = r.unread[:len(r.unread)+n]
		if err != nil {
			r.err = err
			return
		}
		if n > 0 {
			empty = 0
			continue
		}
		empty++
		if empty == maxEmptyReads {
			r.err = io.ErrNoProgress
			return
		}
	}
}

// recordBuffer reuses unclaimed space and keeps a rejected jumbo body from backing a later small match.
func (r *recordReader) recordBuffer(size int) []byte {
	tail := r.free
	if cap(tail) < size || cap(tail) > archiveReadBlock {
		// A truncated record can advertise a body far larger than its snapshot.
		buffered := len(r.unread)
		limit := max(archiveReadBlock, size) - buffered
		tail = make([]byte, buffered+readAhead(r.input, limit))
	}
	return tail[:min(size, cap(tail))]
}
