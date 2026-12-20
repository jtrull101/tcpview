package capture

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/gopacket/gopacket"

	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/store"
)

// Offline indexes decoded fields in file order. Raw frames stay in the original file.
type Offline struct {
	closed  atomic.Bool
	file    *os.File
	initial os.FileInfo
	records []record
}

// record locates a single captured frame without retaining the decoder's reusable buffer.
type record struct {
	digest  [sha256.Size]byte
	signals frameSignals
	packet  store.Packet
	offset  int64
	size    int
}

var errCaptureChanged = errors.New("capture changed while browsing, reopen the file")

const maxRecordSize = 16 << 20

// OpenOffline indexes an uncompressed regular capture and retains a read-only descriptor until Close.
func OpenOffline(path string) (*Offline, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("capture: expected a regular file")
	}
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return nil, err
	}
	o := &Offline{file: f, initial: info}
	if err := o.scan(); err != nil {
		return nil, errors.Join(fmt.Errorf("capture: index record %d: %w", len(o.records)+1, err), f.Close())
	}
	return o, nil
}

// Close releases the original file without writing an archive.
func (o *Offline) Close() error { o.closed.Store(true); return o.file.Close() }

// Len reports the number of indexed records, including frames beyond the live ring.
func (o *Offline) Len() int { return len(o.records) }

// Metadata returns decoded fields without frame bytes for an index in [0, Len).
func (o *Offline) Metadata(i int) store.Packet { return o.records[i].packet }

// CapturedLength returns the stored frame size without reading its payload.
func (o *Offline) CapturedLength(i int) int { return o.records[i].size }

// Packet reads the original bytes for an indexed frame, rejecting stale offsets after file changes.
func (o *Offline) Packet(i int) (store.Packet, error) {
	if err := o.verify(); err != nil {
		return store.Packet{}, err
	}
	r := o.records[i]
	p := r.packet
	p.Raw = make([]byte, r.size)
	if _, err := o.file.ReadAt(p.Raw, r.offset); err != nil {
		return store.Packet{}, err
	}
	// An in-place edit can preserve size and modification time.
	if sha256.Sum256(p.Raw) != r.digest {
		return store.Packet{}, errCaptureChanged
	}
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

// scan uses the magic number rather than a filename extension to choose the decoder.
func (o *Offline) scan() error {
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
	reader, err := pcapgo.NewReader(input)
	if err != nil {
		return err
	}
	iface := pcapgo.NgInterface{LinkType: reader.LinkType(), Name: "pcap", SnapLength: reader.Snaplen()}
	reader.SetSnaplen(min(iface.SnapLength, maxRecordSize))
	const globalHeader, packetHeader, fractionOffset = 24, 16, 4
	ticksPerSecond := int64(time.Second / reader.Resolution().ToDuration())
	offset := int64(globalHeader)
	for offset < o.initial.Size() {
		// pcapgo shares this buffered reader. Check the original fraction
		// before time.Unix can normalize it or scaling can overflow.
		header, err := input.Peek(packetHeader)
		if err != nil {
			return io.ErrUnexpectedEOF
		}
		if int64(order.Uint32(header[fractionOffset:])) >= ticksPerSecond {
			return errors.New("invalid pcap timestamp fraction")
		}
		data, ci, err := reader.ZeroCopyReadPacketData()
		if err != nil {
			return err
		}
		offset += packetHeader
		if err := o.add(data, ci, iface, offset, 0, 0); err != nil {
			return err
		}
		offset += int64(len(data))
	}
	return o.verify()
}

// add copies decoded metadata only. A timestamp-less simple packet must not inherit the wall clock.
func (o *Offline) add(data []byte, ci gopacket.CaptureInfo, iface pcapgo.NgInterface, offset, interfaceOffset, sectionOffset int64) error {
	if len(data) == 0 || len(data) > maxRecordSize || len(data) > ci.Length {
		return errors.New("invalid captured frame length")
	}
	// Keep both formats consistent with the interface that will be exported.
	if iface.SnapLength != 0 && int64(len(data)) > int64(iface.SnapLength) {
		return errors.New("captured frame exceeds declared snapshot length")
	}
	raw := gopacket.NewPacket(data, iface.LinkType, gopacket.NoCopy)
	raw.Metadata().CaptureInfo = ci
	packet, err := Decode(raw, iface.Name)
	if err != nil {
		return err
	}
	packet.Time = ci.Timestamp
	packet.InterfaceOffset = interfaceOffset
	packet.SectionOffset, packet.SnapLength = sectionOffset, iface.SnapLength
	packet.Raw = nil
	packet.Summary = ""
	packet.LinkType, packet.HasLinkType = uint16(iface.LinkType), true
	o.records = append(o.records, record{
		packet: packet, offset: offset, size: len(data),
		signals: observeSignals(raw), digest: sha256.Sum256(data),
	})
	return nil
}

const (
	sectionType    = 0x0a0d0d0a
	byteOrderMagic = 0x1a2b3c4d
	interfaceBlock = 1
	simpleBlock    = 3
	enhancedBlock  = 6
	legacyBlock    = 2
	blockHeader    = 12
	packetPrefix   = 28
	capturedOffset = 20
	trailerSize    = 4
)

// ngBlocks feeds one block at a time to pcapgo so decoder read-ahead cannot hide frame offsets.
type ngBlocks struct {
	input         *bufio.Reader
	order         binary.ByteOrder
	block         []byte
	remaining     bytes.Reader
	interfaces    []int64
	sectionOffset int64
	offset        int64
}

// Read bounds each allocation and validates both block lengths before decoding options or data.
func (b *ngBlocks) Read(dst []byte) (int, error) {
	if b.remaining.Len() == 0 {
		header, err := b.input.Peek(blockHeader)
		if err != nil {
			if len(header) != 0 {
				return 0, io.ErrUnexpectedEOF
			}
			return 0, err
		}
		if binary.LittleEndian.Uint32(header) == sectionType {
			b.order = binary.LittleEndian
			if binary.BigEndian.Uint32(header[8:]) == byteOrderMagic {
				b.order = binary.BigEndian
			}
		}
		size := b.order.Uint32(header[4:])
		if size < blockHeader || size > maxRecordSize || size%4 != 0 {
			return 0, errors.New("invalid pcapng block size")
		}
		b.offset += int64(len(b.block))
		b.block = append(b.block[:0], make([]byte, size)...)
		if _, err := io.ReadFull(b.input, b.block); err != nil {
			return 0, err
		}
		if b.order.Uint32(b.block[len(b.block)-trailerSize:]) != size {
			return 0, errors.New("pcapng block lengths disagree")
		}
		switch b.order.Uint32(b.block) {
		case sectionType:
			b.interfaces = b.interfaces[:0]
			b.sectionOffset = b.offset
			if size < packetPrefix {
				return 0, io.ErrUnexpectedEOF
			}
		case interfaceBlock:
			const interfacePrefix = 16
			if size < interfacePrefix+trailerSize {
				return 0, io.ErrUnexpectedEOF
			}
			if err := b.validateOptions(b.block[interfacePrefix:len(b.block)-trailerSize], interfaceBlock); err != nil {
				return 0, err
			}
			b.interfaces = append(b.interfaces, b.offset)
		case simpleBlock:
			if size < blockHeader+trailerSize || b.order.Uint32(b.block[8:]) > maxRecordSize {
				return 0, errors.New("invalid simple packet")
			}
		case enhancedBlock, legacyBlock:
			if size < packetPrefix+trailerSize || b.order.Uint32(b.block[capturedOffset:]) > size-packetPrefix-trailerSize {
				return 0, io.ErrUnexpectedEOF
			}
			if err := b.validatePacketOptions(); err != nil {
				return 0, err
			}
		}
		b.remaining.Reset(b.block)
	}
	return b.remaining.Read(dst)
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
	return b.validateOptions(b.block[start:len(b.block)-trailerSize], b.order.Uint32(b.block))
}

// validateOptions checks aligned option bounds and adapts explicit seconds in the private decoder buffer.
func (b *ngBlocks) validateOptions(options []byte, kind uint32) error {
	const resolutionCode = 9
	const binarySeconds = 0x80
	const word = 4
	const lengthOffset = 2
	const endOfOptions = 0
	for len(options) != 0 {
		length := int(b.order.Uint16(options[lengthOffset:]))
		code := b.order.Uint16(options)
		if code == endOfOptions && length != 0 {
			return errors.New("invalid pcapng option terminator")
		}
		options = options[word:]
		if length > len(options) {
			return errors.New("pcapng option exceeds block")
		}
		if kind == interfaceBlock && code == resolutionCode {
			if length != 1 {
				return errors.New("invalid pcapng timestamp resolution length")
			}
			// pcapgo treats decimal zero as omission. Binary 2^0 is the same one tick per second.
			if options[0] == 0 {
				options[0] = binarySeconds
			}
		}
		options = options[paddedSize(length):]
	}
	return nil
}

// scanNG retains the interface and link type for each packet, including multi-section captures.
func (o *Offline) scanNG(input *bufio.Reader) error {
	blocks := &ngBlocks{input: input}
	reader, err := pcapgo.NewNgReader(blocks, pcapgo.NgReaderOptions{WantMixedLinkType: true})
	if err != nil {
		return err
	}
	for {
		data, ci, err := reader.ZeroCopyReadPacketData()
		if err == io.EOF {
			return o.verify()
		}
		if err != nil {
			return err
		}
		iface, err := reader.Interface(ci.InterfaceIndex)
		if err != nil {
			return err
		}
		name := strings.Map(printable, iface.Name)
		if name == "" {
			name = fmt.Sprintf("interface-%d", ci.InterfaceIndex)
		}
		offset, err := blocks.frameOffset(len(data))
		if err != nil {
			return err
		}
		iface.Name = name
		if err := o.add(data, ci, iface, offset, blocks.interfaces[ci.InterfaceIndex], blocks.sectionOffset); err != nil {
			return err
		}
	}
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
