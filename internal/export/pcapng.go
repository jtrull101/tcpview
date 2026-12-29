// Package export writes tcpview's own Packet values out to a standard
// pcapng file that other tools (tcpdump, Wireshark, etc) can open. Kept
// separate from internal/store, which deliberately stays free of any
// gopacket dependency (see store/archive.go's doc comment) - export's
// whole purpose is producing pcapng output, so that dependency belongs
// here instead.
package export

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/store"
)

// fallbackLinkType labels packets that don't record their own link type
// (archives from before store.Packet.LinkType existed, hand-built
// Packets). Ethernet is what nearly every real interface uses.
const fallbackLinkType = layers.LinkTypeEthernet

// ifaceKey identifies one pcapng Interface Description Block: a pcapng
// file can hold frames of several link types, but each IDB has exactly
// one. Distinct interface, link type and clock windows require separate IDBs.
type ifaceKey struct {
	epoch           int64
	interfaceOffset int64
	snapLength      uint32
	name            string
	linkType        layers.LinkType
}

// keyOf identifies the source interface before choosing a timestamp offset.
func keyOf(p store.Packet) ifaceKey {
	lt := fallbackLinkType
	if p.HasLinkType {
		lt = layers.LinkType(p.LinkType)
	}
	return ifaceKey{interfaceOffset: p.InterfaceOffset, snapLength: p.SnapLength, name: p.Iface, linkType: lt}
}

// Result describes what WritePcapNG wrote.
type Result struct {
	Packets   int // packets written (those with raw frame bytes)
	LinkTypes int // distinct link types among them
}

// WritePcapNG syncs the completed file before exclusive publication and requests owner-only access.
// It writes pkts to a new pcapng file at path, in order, skipping
// any packet with no raw frame bytes (store.Packet.Raw) since those can't
// be reconstructed into a valid frame.
//
// Each packet is written under an interface block carrying its own link
// type, so frames from Linux's "any" device (Linux cooked capture, not
// Ethernet) or macOS loopback (BSD null) are labeled correctly - classic
// pcap, with one hardcoded Ethernet header, mislabeled them. A file whose
// packets share one link type (any single-interface export) opens in
// Wireshark and tcpdump alike. One mixing link types (a rewound view
// spanning a tab switch between, say, eth0 and any) is valid pcapng that
// Wireshark reads, but libpcap-based tools such as tcpdump refuse it;
// Result.LinkTypes lets the caller say so.
func WritePcapNG(path string, pkts []store.Packet) (res Result, err error) {
	return WriteSnapshot(path, len(pkts), func(i int) *store.Packet { return &pkts[i] })
}

// WriteSnapshot reads the same immutable selection twice for interface planning and packet output.
// The provider must return a non-nil packet for every position in [0, count).
func WriteSnapshot(path string, count int, at func(int) *store.Packet) (Result, error) {
	return writeFrames(path, (*os.File).Sync, count,
		func(i int) (store.Packet, bool) {
			p := at(i)
			return *p, len(p.Raw) != 0
		},
		func(i int) (store.Packet, error) { return *at(i), nil },
	)
}

// IndexedFrames provides cheap metadata and lazy reads for complete capture files.
type IndexedFrames interface {
	Metadata(int) store.Packet
	Packet(int) (store.Packet, error)
}

// WriteSelection streams matched frames in file order without holding the payloads in memory.
func WriteSelection(path string, file IndexedFrames, matches []int) (Result, error) {
	return writeFrames(path, (*os.File).Sync, len(matches),
		func(i int) (store.Packet, bool) { return file.Metadata(matches[i]), true },
		func(i int) (store.Packet, error) { return file.Packet(matches[i]) },
	)
}

// writeFrames collects interface descriptions, streams the selection and syncs it before publication.
func writeFrames(path string, syncStage func(*os.File) error, count int,
	metadata func(int) (store.Packet, bool), load func(int) (store.Packet, error),
) (res Result, err error) {
	// Simple Packet Blocks always refer to interface zero. Reserve it even
	// when a timed packet from another interface is selected first.
	plans := map[int64]sectionPlan{}
	linkTypes := map[layers.LinkType]bool{}
	for i := range count {
		p, ok := metadata(i)
		if !ok {
			continue
		}
		k := keyOf(p)
		linkTypes[k.linkType] = true
		plan := plans[p.SectionOffset]
		if !p.HasTime() {
			plan.untimed = k
			plan.reserve = true
		} else {
			if plan.clocks == nil {
				plan.clocks = make(map[ifaceKey]clockRange)
			}
			clock, exists := plan.clocks[k]
			second := p.Time.Unix()
			if !exists {
				clock = clockRange{earliest: second, latest: second}
			} else {
				clock.earliest = min(clock.earliest, second)
				clock.latest = max(clock.latest, second)
			}
			plan.clocks[k] = clock
		}
		plans[p.SectionOffset] = plan
	}
	parent, name, err := store.SplitCapturePath(path)
	if err != nil {
		return Result{}, fmt.Errorf("export: open destination: %w", err)
	}
	dir, err := store.OpenCaptureRoot(parent)
	if err != nil {
		return Result{}, fmt.Errorf("export: open destination: %w", err)
	}
	defer func() {
		err = errors.Join(err, dir.Close())
	}()
	const privateCapture = 0o600
	stage := ".tcpview-" + rand.Text() + ".tmp"
	f, err := dir.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, privateCapture)
	if err != nil {
		return Result{}, fmt.Errorf("export: stage %s: %w", path, err)
	}
	// A panicking frame provider also runs deferred cleanup with a nil error.
	flushed := false
	defer func() {
		err = errors.Join(err, f.Close())
		if !flushed || err != nil {
			err = errors.Join(err, dir.Remove(stage))
			return
		}
		if publishErr := publishCapture(dir, stage, name, renameExclusive); publishErr != nil {
			err = fmt.Errorf("export: publish %s: %w", path, publishErr)
		}
	}()

	stream := newSectionWriter(f, count)
	for i := range count {
		p, err := load(i)
		if err != nil {
			return res, fmt.Errorf("export: read frame %d: %w", i, err)
		}
		if err := p.ValidatePayload(); err != nil {
			return res, fmt.Errorf("export: frame %d: %w", i, err)
		}
		if len(p.Raw) == 0 {
			continue
		}
		if err := stream.write(p, plans[p.SectionOffset]); err != nil {
			return res, fmt.Errorf("export: write packet %d: %w", res.Packets, err)
		}
		res.Packets++
	}
	if stream.writer == nil {
		if err := stream.begin(ifaceKey{name: "tcpview", linkType: fallbackLinkType}); err != nil {
			return res, err
		}
	}
	res.LinkTypes = len(linkTypes)
	if err := stream.finish(); err != nil {
		return res, fmt.Errorf("export: flush %s: %w", path, err)
	}
	// Delayed write errors must leave only the private stage for cleanup.
	if err := syncStage(f); err != nil {
		return res, fmt.Errorf("export: sync %s: %w", path, err)
	}
	flushed = true
	return res, nil
}

// publishCapture consumes the staging name. Only an unsupported rename permits
// a hard-link attempt. Neither operation replaces an existing destination.
func publishCapture(dir *os.Root, stage, target string, rename func(*os.Root, string, string) error) error {
	return finishPublication(dir, stage, target, rename(dir, stage, target), dir.Link)
}

// finishRename preserves the exact fallback signal only after a clean handle close.
func finishRename(err, closeErr error) error {
	if closeErr == nil {
		return err
	}
	return errors.Join(err, closeErr)
}

// finishPublication releases staging even if the filesystem cannot link files.
func finishPublication(dir *os.Root, stage, target string, err error, link func(string, string) error) error {
	if err == nil {
		return nil
	}
	// An adapter returns this sentinel alone for an unsupported operation.
	// A joined error can include a failed close and must never trigger a second publication.
	if err == errors.ErrUnsupported {
		err = link(stage, target)
	}
	return errors.Join(err, dir.Remove(stage))
}

// ngInterface rejects unrepresentable names and encodes link metadata for one clock window.
func ngInterface(k ifaceKey) (pcapgo.NgInterface, error) {
	// pcapgo narrows the option length to uint16 but writes the entire string.
	if len(k.name) > math.MaxUint16 {
		return pcapgo.NgInterface{}, fmt.Errorf("interface name exceeds %d bytes", math.MaxUint16)
	}
	if strings.IndexByte(k.name, '\x00') >= 0 {
		return pcapgo.NgInterface{}, fmt.Errorf("interface name contains a NUL byte: %w", os.ErrInvalid)
	}
	if !utf8.ValidString(k.name) {
		return pcapgo.NgInterface{}, fmt.Errorf("interface name is not valid UTF-8: %w", os.ErrInvalid)
	}
	intf := pcapgo.DefaultNgInterface
	// The section identifies this exporter. A remote or imported interface
	// can belong to a different OS, which the packet does not record.
	intf.OS = ""
	intf.Name = k.name
	// PCAPNG specifies signed seconds. pcapgo exposes their bits as uint64.
	intf.TimestampOffset = uint64(k.epoch & math.MaxInt64)
	if k.epoch < 0 {
		intf.TimestampOffset |= 1 << 63
	}
	intf.SnapLength = k.snapLength
	intf.LinkType = k.linkType
	return intf, nil
}

// sectionPlan reserves interface zero and keeps unrelated capture clocks independent.
type sectionPlan struct {
	clocks  map[ifaceKey]clockRange
	untimed ifaceKey
	reserve bool
}

// clockRange determines whether a source interface needs a nonzero timestamp origin.
type clockRange struct {
	earliest int64
	latest   int64
}

// clock returns a signed interface offset and a packet time safe for the writer's UnixNano conversion.
func (plan clockRange) clock(stamp time.Time, timed bool) (int64, time.Time) {
	// Each window fits 33 whole bits of seconds plus a full fractional second.
	const windowMask = 1<<33 - 1
	base := plan.earliest
	if plan.latest <= windowMask {
		base = min(base, 0)
	}
	if !timed {
		return base, stamp
	}
	relative := (stamp.Unix() - base) & windowMask
	return stamp.Unix() - relative, time.Unix(relative, int64(stamp.Nanosecond()))
}

// sectionWriter keeps PCAPNG interface numbers local to each source section.
type sectionWriter struct {
	stage          *bufio.Writer
	output         io.Writer
	writer         *pcapgo.NgWriter
	section        int64
	index          map[ifaceKey]int
	interfaceBytes int
}

// newSectionWriter batches file writes for large selections while keeping small exports lightweight.
func newSectionWriter(dst io.Writer, count int) sectionWriter {
	const (
		batchThreshold = 256 // Even 256 empty Simple Packet Blocks occupy 4 KiB.
		batchBytes     = 64 << 10
	)
	if count < batchThreshold {
		return sectionWriter{output: dst}
	}
	// pcapgo reuses a supplied *bufio.Writer. Give each section its own
	// buffer so flushing for an untimed block does not also flush the file.
	stage := bufio.NewWriterSize(dst, batchBytes)
	return sectionWriter{output: struct{ io.Writer }{stage}, stage: stage}
}

// finish drains the last section and any partial file batch before sync.
func (s *sectionWriter) finish() error {
	if err := s.writer.Flush(); err != nil {
		return err
	}
	if s.stage != nil {
		return s.stage.Flush()
	}
	return nil
}

// reserveInterface accounts for each new interface before writing a packet that depends on it.
func (s *sectionWriter) reserveInterface(key ifaceKey) (pcapgo.NgInterface, error) {
	intf, err := ngInterface(key)
	if err != nil {
		return pcapgo.NgInterface{}, err
	}
	// gopacket v1.8.1's NgReader drops the rest of the section's interfaces
	// after 16 MiB. The name is the only string we emit on an interface.
	const entryBytes, tableLimit = 256, 16 << 20
	s.interfaceBytes += entryBytes + len(intf.Name)
	if s.interfaceBytes > tableLimit {
		return pcapgo.NgInterface{}, fmt.Errorf("interface table exceeds reader limit: %w", os.ErrInvalid)
	}
	return intf, nil
}

// begin reserves interface zero for untimed frames and starts a fresh interface table.
func (s *sectionWriter) begin(first ifaceKey) error {
	opts := pcapgo.DefaultNgWriterOptions
	opts.SectionInfo.Application = "tcpview"
	s.index = map[ifaceKey]int{first: 0}
	s.interfaceBytes = 0
	intf, err := s.reserveInterface(first)
	if err != nil {
		return err
	}
	w, err := pcapgo.NewNgWriterInterface(s.output, intf, opts)
	s.writer = w
	return err
}

// write preserves selection order, flushing before direct block writes and section changes.
func (s *sectionWriter) write(p store.Packet, plan sectionPlan) error {
	if s.writer != nil && s.section != p.SectionOffset {
		if err := s.writer.Flush(); err != nil {
			return err
		}
		s.writer = nil
	}
	key := keyOf(p)
	key.epoch, p.Time = plan.clocks[key].clock(p.Time, p.HasTime())
	if s.writer == nil {
		first := key
		if plan.reserve {
			first = plan.untimed
			first.epoch, _ = plan.clocks[first].clock(time.Time{}, false)
		}
		if err := s.begin(first); err != nil {
			return err
		}
		s.section = p.SectionOffset
	}
	index, ok := s.index[key]
	if !ok {
		intf, err := s.reserveInterface(key)
		if err != nil {
			return err
		}
		added, err := s.writer.AddInterface(intf)
		if err != nil {
			return err
		}
		index = added
		s.index[key] = index
	}
	ci := gopacket.CaptureInfo{Timestamp: p.Time, CaptureLength: len(p.Raw), Length: max(p.Length, len(p.Raw)), InterfaceIndex: index}
	if p.HasTime() {
		if err := validateEnhancedLengths(int64(ci.Length), int64(ci.CaptureLength), p.SnapLength); err != nil {
			return err
		}
		return s.writer.WritePacket(ci, p.Raw)
	}
	if index != 0 {
		return errors.New("untimed packet requires interface zero")
	}
	if err := s.writer.Flush(); err != nil {
		return err
	}
	return writeSimple(s.output, ci.Length, p.SnapLength, p.Raw)
}

// validateEnhancedLengths checks packet dimensions before pcapgo narrows them to 32 bits.
func validateEnhancedLengths(wire, captured int64, snap uint32) error {
	if _, err := blockLength(wire); err != nil {
		return err
	}
	// The option-free length includes a 28-byte header and the trailing word.
	const enhancedFraming = 32
	const maxAlignedBlock = math.MaxUint32 - 3
	if captured > maxAlignedBlock-enhancedFraming {
		return fmt.Errorf("enhanced packet exceeds PCAPNG block length: %w", os.ErrInvalid)
	}
	if snap != 0 && captured > int64(snap) {
		return fmt.Errorf("captured frame exceeds declared snapshot length: %w", os.ErrInvalid)
	}
	return nil
}

// writeSimple emits an untimed little-endian block with zero padding to a 32-bit boundary.
func writeSimple(out io.Writer, length int, snap uint32, raw []byte) error {
	const (
		simplePacket = 3
		overhead     = 16
	)
	padding := (-len(raw)) & 3
	size, err := blockLength(overhead + int64(len(raw)) + int64(padding))
	if err != nil {
		return err
	}
	wire, err := blockLength(int64(length))
	if err != nil {
		return err
	}
	captured := wire
	if snap != 0 {
		captured = min(snap, wire)
	}
	if int64(captured) != int64(len(raw)) {
		return errors.New("untimed frame length disagrees with interface snap length")
	}
	block := binary.LittleEndian.AppendUint32(make([]byte, 0, size), simplePacket)
	block = binary.LittleEndian.AppendUint32(block, size)
	block = binary.LittleEndian.AppendUint32(block, wire)
	block = append(block, raw...)
	block = append(block, make([]byte, padding)...)
	block = binary.LittleEndian.AppendUint32(block, size)
	_, err = out.Write(block)
	return err
}

// blockLength rejects dimensions that would wrap in a PCAPNG length field.
func blockLength(length int64) (uint32, error) {
	if length < 0 || length > math.MaxUint32 {
		return 0, errors.New("length outside PCAPNG range")
	}
	return uint32(length), nil
}
