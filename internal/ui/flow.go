package ui

import (
	"fmt"
	"net/netip"
	"slices"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

// flowKey identifies one direction of a transport conversation on an interface.
type flowKey struct {
	interfaceOffset int64
	iface           string
	proto           store.Proto
	src, dst        netip.AddrPort
}

// direction preserves port zero, which can occur in partial UDP traces.
func direction(p store.PacketView) flowKey {
	return flowKey{interfaceOffset: p.InterfaceOffset(), iface: p.Iface(), proto: p.Proto(), src: netip.AddrPortFrom(p.SrcIP(), p.SrcPort()), dst: netip.AddrPortFrom(p.DstIP(), p.DstPort())}
}

// supported excludes records lacking decoded transport endpoints.
func (k flowKey) supported() bool {
	return (k.proto == store.ProtoTCP || k.proto == store.ProtoUDP) && k.src.IsValid() && k.dst.IsValid()
}

// flowTotals counts original wire lengths even for truncated captures.
type flowTotals struct {
	frames int
	bytes  int64
}

// offlineFlow owns the original filtered positions while a conversation is selected.
type offlineFlow struct {
	parent           []int
	matches          []int
	selectedPosition int
	position         int
	key              flowKey
	forward, reverse flowTotals
}

// summary describes both directions relative to the originally selected frame.
func (f offlineFlow) summary() string {
	return fmt.Sprintf("Flow %s %s → %s • %d frames / %d B • reverse %d frames / %d B\n", f.key.proto, f.key.src, f.key.dst, f.forward.frames, f.forward.bytes, f.reverse.frames, f.reverse.bytes)
}

// toggleFlow narrows only the current matches so a directional filter remains an export boundary.
func (m *Model) toggleFlow() {
	o := &m.offline
	if f := o.flow; f != nil {
		o.matches, o.position, o.flow = f.parent, f.position, nil
		m.loadPage()
		return
	}
	// The parent matches are immutable until indexMatches invalidates lastFlow.
	if f := o.lastFlow; f != nil && f.position == o.position {
		o.matches, o.position, o.flow = f.matches, f.selectedPosition, f
		m.SetStatus("")
		m.loadPage()
		return
	}
	selected := o.matches[o.position]
	key := direction(o.file.View(selected))
	if !key.supported() {
		m.SetStatus("Flow requires a TCP or UDP packet with IP endpoints")
		return
	}
	reverse := key
	reverse.src, reverse.dst = key.dst, key.src
	f := &offlineFlow{parent: o.matches, position: o.position, key: key}
	type counts struct{ forward, reverse flowTotals }
	var parts [maxFilterWorkers]counts
	matches := scanOffsets(len(f.parent), f.parent, func(worker, start, end int, out *offsetPart) {
		var local counts
		// Both the direction and wire length are part of a shared view.
		type contribution struct {
			totals *flowTotals
			bytes  int64
		}
		match := capture.ClassifyViews(o.file, func(p store.PacketView) contribution {
			switch direction(p) {
			case key:
				return contribution{&local.forward, int64(p.Length())}
			case reverse:
				return contribution{&local.reverse, int64(p.Length())}
			default:
				return contribution{}
			}
		})
		for _, index := range f.parent[start:end] {
			hit := match(index)
			if hit.totals != nil {
				hit.totals.frames++
				hit.totals.bytes += hit.bytes
				out.add(index)
			}
		}
		parts[worker] = local
	})
	for _, part := range parts {
		f.forward.frames += part.forward.frames
		f.forward.bytes += part.forward.bytes
		f.reverse.frames += part.reverse.frames
		f.reverse.bytes += part.reverse.bytes
	}
	// The selected packet always matches its own direction.
	o.position, _ = slices.BinarySearch(matches, selected)
	f.matches, f.selectedPosition = matches, o.position
	o.matches, o.flow, o.lastFlow = matches, f, f
	m.SetStatus("")
	m.loadPage()
}
