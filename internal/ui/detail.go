package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jtrull101/tcpview/internal/store"
)

// packetTime distinguishes absent capture times from genuine midnight timestamps.
func packetTime(p store.Packet, layout string) string {
	if !p.HasTime() {
		return "untimed"
	}
	return p.Time.Format(layout)
}

// renderDetail formats the packet metadata without expanding its payload.
func renderDetail(p store.Packet) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Time:     %s\n", packetTime(p, "2006-01-02 15:04:05.000000"))
	fmt.Fprintf(&b, "Iface:    %s\n", p.Iface)
	fmt.Fprintf(&b, "Protocol: %s\n", p.Proto)
	if p.SrcIP.IsValid() {
		b.WriteString("Source:   ")
		b.WriteString(p.SrcIP.String())
		if p.SrcPort != 0 {
			fmt.Fprintf(&b, ":%d", p.SrcPort)
		}
		b.WriteString("\n")
	}
	if p.DstIP.IsValid() {
		b.WriteString("Dest:     ")
		b.WriteString(p.DstIP.String())
		if p.DstPort != 0 {
			fmt.Fprintf(&b, ":%d", p.DstPort)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Length:   %d bytes\n\n", p.Length)

	if len(p.Raw) == 0 {
		b.WriteString("(no raw frame bytes available for this packet)\n")
		return b.String()
	}
	b.WriteString("Hex dump:\n")

	return b.String()
}

const (
	dumpWidth           = 16
	initialDetailHeight = 24
	detailFooter        = "↑/↓ scroll • pgup/pgdown page • home/end first/last • esc/enter/q back"
)

// detailWindow describes the visible range of metadata and hex rows.
type detailWindow struct {
	header          []string
	top, rows, last int
}

// detailWindow clamps the scroll position after resizing and reserves one line for controls.
func (m Model) detailWindow() detailWindow {
	header := strings.Split(strings.TrimSuffix("tcpview - packet detail\n\n"+renderDetail(m.selected), "\n"), "\n")
	height := m.height
	if height <= 0 {
		height = initialDetailHeight
	}
	lines := len(header) + (len(m.selected.Raw)+dumpWidth-1)/dumpWidth
	// Bound the page before converting its rows to byte offsets.
	rows := min(lines, max(1, height-1))
	last := lines - rows
	return detailWindow{header: header, top: min(last, m.detailTop), rows: rows, last: last}
}

// navigateDetail scrolls within a frozen packet or returns to its original table.
func (m *Model) navigateDetail(key string) {
	page := m.detailWindow()
	next := page.top
	switch key {
	case "up":
		next--
	case "down":
		next++
	case "pgup":
		next -= page.rows
	case "pgdown":
		next += page.rows
	case "home":
		next = 0
	case "end":
		next = page.last
	default:
		m.detailTop = 0
		m.state = viewLiveTail
		return
	}
	m.detailTop = max(0, min(next, page.last))
}

// viewDetail formats only the visible bytes, retaining absolute offsets for every page.
func (m Model) viewDetail() string {
	page := m.detailWindow()
	var b strings.Builder
	end := page.top + page.rows
	for _, line := range page.header[min(page.top, len(page.header)):min(end, len(page.header))] {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	raw := m.selected.Raw
	startByte := max(0, page.top-len(page.header)) * dumpWidth
	endByte := min(len(raw), max(0, end-len(page.header))*dumpWidth)
	b.WriteString(hexDump(raw[startByte:endByte], startByte))
	if m.height == 1 {
		return strings.TrimSuffix(b.String(), "\n")
	}
	b.WriteString(detailFooter)
	return b.String()
}

// hexDumpSize counts fixed columns, padding, a newline and one ASCII byte per input byte.
func hexDumpSize(n int) int {
	const columns = len("00000000  ") + dumpWidth*len("00 ") + len("  ||\n")
	rows := (n + dumpWidth - 1) / dumpWidth
	return rows*columns + n
}

// hexDump renders visible packet bytes with absolute offsets and an ASCII column.
//
//	00000000  45 00 00 3c 1c 46 40 00  40 06 b1 e6 c0 a8 00 01  |E..<.F@.@.......|
func hexDump(data []byte, base int) string {
	const (
		digits     = "0123456789abcdef"
		padding    = "00000000"
		nibbleBits = 4
		lowNibble  = 0xf
	)
	var b strings.Builder
	b.Grow(hexDumpSize(len(data)))
	var addr [len(padding)]byte
	for chunk := range slices.Chunk(data, dumpWidth) {
		offset := strconv.AppendInt(addr[:0], int64(base), len(digits))
		b.WriteString(padding[min(len(offset), len(padding)):])
		b.Write(offset)
		b.WriteString("  ")
		base += dumpWidth
		for i := range dumpWidth {
			if i < len(chunk) {
				c := chunk[i]
				b.WriteByte(digits[c>>nibbleBits])
				b.WriteByte(digits[c&lowNibble])
				b.WriteByte(' ')
			} else {
				b.WriteString("   ")
			}
			if i == dumpWidth/2-1 {
				b.WriteString(" ")
			}
		}
		b.WriteString(" |")
		for _, c := range chunk {
			if c >= ' ' && c <= '~' {
				b.WriteByte(c)
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteString("|\n")
	}
	return b.String()
}
