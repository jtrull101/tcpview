// Package export writes tcpview's own Packet values out to a standard
// pcapng file that other tools (tcpdump, Wireshark, etc) can open. Kept
// separate from internal/store, which deliberately stays free of any
// gopacket dependency (see store/archive.go's doc comment) - export's
// whole purpose is producing pcapng output, so that dependency belongs
// here instead.
package export

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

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
// one, so packets get an IDB per distinct (interface, link type) pair.
type ifaceKey struct {
	interfaceOffset int64
	name            string
	linkType        layers.LinkType
}

func keyOf(p store.Packet) ifaceKey {
	lt := fallbackLinkType
	if p.HasLinkType {
		lt = layers.LinkType(p.LinkType)
	}
	return ifaceKey{interfaceOffset: p.InterfaceOffset, name: p.Iface, linkType: lt}
}

// Result describes what WritePcapNG wrote.
type Result struct {
	Packets   int // packets written (those with raw frame bytes)
	LinkTypes int // distinct link types among them
}

// WritePcapNG refuses to overwrite existing captures and requests owner-only access.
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
	return writeFrames(path, len(pkts), func(i int) (store.Packet, bool) { return pkts[i], len(pkts[i].Raw) != 0 }, func(i int) (store.Packet, error) { return pkts[i], nil })
}

// IndexedFrames provides cheap metadata and lazy reads for complete capture files.
type IndexedFrames interface {
	Metadata(int) store.Packet
	Packet(int) (store.Packet, error)
}

// WriteSelection streams matched frames in file order without holding the payloads in memory.
func WriteSelection(path string, file IndexedFrames, matches []int) (Result, error) {
	return writeFrames(path, len(matches), func(i int) (store.Packet, bool) { return file.Metadata(matches[i]), true }, func(i int) (store.Packet, error) { return file.Packet(matches[i]) })
}

// writeFrames collects interface descriptions before streaming one packet at a time.
func writeFrames(path string, count int, metadata func(int) (store.Packet, bool), load func(int) (store.Packet, error)) (res Result, err error) {
	var keys []ifaceKey
	index := map[ifaceKey]int{}
	linkTypes := map[layers.LinkType]bool{}
	for i := range count {
		p, ok := metadata(i)
		if !ok {
			continue
		}
		k := keyOf(p)
		linkTypes[k.linkType] = true
		if _, seen := index[k]; !seen {
			index[k] = len(keys)
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		// A file needs at least one interface block to be valid.
		keys = []ifaceKey{{name: "tcpview", linkType: fallbackLinkType}}
	}

	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return Result{}, fmt.Errorf("export: open destination: %w", err)
	}
	defer func() {
		err = errors.Join(err, dir.Close())
	}()
	const privateCapture = 0o600
	f, err := dir.OpenFile(filepath.Base(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, privateCapture)
	if err != nil {
		return Result{}, fmt.Errorf("export: create %s: %w", path, err)
	}
	defer func() {
		if err != nil {
			// Never remove a replacement if the destination changed during export.
			original, statErr := f.Stat()
			current, pathErr := dir.Lstat(filepath.Base(path))
			err = errors.Join(err, statErr, pathErr, f.Close())
			if os.SameFile(original, current) {
				err = errors.Join(err, dir.Remove(filepath.Base(path)))
			}
			return
		}
		// A Close failure can mean buffered data never actually made it to
		// disk - surface that as the function's error if nothing else
		// already failed, rather than silently reporting success.
		if closeErr := f.Close(); closeErr != nil {
			err = fmt.Errorf("export: close %s: %w", path, closeErr)
		}
	}()

	opts := pcapgo.DefaultNgWriterOptions
	opts.SectionInfo.Application = "tcpview"
	w, err := pcapgo.NewNgWriterInterface(f, ngInterface(keys[0]), opts)
	if err != nil {
		return Result{}, fmt.Errorf("export: write header: %w", err)
	}
	for _, k := range keys[1:] {
		if _, err := w.AddInterface(ngInterface(k)); err != nil {
			return Result{}, fmt.Errorf("export: write interface %s: %w", k.name, err)
		}
	}

	for i := range count {
		p, err := load(i)
		if err != nil {
			return res, fmt.Errorf("export: read frame %d: %w", i, err)
		}
		if len(p.Raw) == 0 {
			continue
		}
		length := p.Length
		if length < len(p.Raw) {
			length = len(p.Raw)
		}
		ci := gopacket.CaptureInfo{
			Timestamp:      p.Time,
			CaptureLength:  len(p.Raw),
			Length:         length,
			InterfaceIndex: index[keyOf(p)],
		}
		if err := w.WritePacket(ci, p.Raw); err != nil {
			return res, fmt.Errorf("export: write packet %d: %w", res.Packets, err)
		}
		res.Packets++
	}
	res.LinkTypes = len(linkTypes)
	if err := w.Flush(); err != nil {
		return res, fmt.Errorf("export: flush %s: %w", path, err)
	}
	return res, nil
}

func ngInterface(k ifaceKey) pcapgo.NgInterface {
	intf := pcapgo.DefaultNgInterface
	intf.Name = k.name
	intf.LinkType = k.linkType
	return intf
}
