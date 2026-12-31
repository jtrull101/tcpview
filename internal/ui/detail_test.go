package ui

import (
	"encoding/hex"
	"fmt"
	"math"
	"net/netip"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

func detailPacket() store.Packet {
	return store.Packet{
		Time:    time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC),
		Iface:   "eth0",
		SrcIP:   netip.MustParseAddr("10.0.0.1"),
		DstIP:   netip.MustParseAddr("10.0.0.2"),
		SrcPort: 1234,
		DstPort: 443,
		Proto:   store.ProtoTCP,
		Length:  60,
		Raw:     []byte("Hello, world! This is a raw frame payload over 16 bytes."),
	}
}

// --- positive ---

func TestRenderDetail_IncludesAllFields(t *testing.T) {
	t.Parallel()
	out := renderDetail(detailPacket())
	for _, want := range []string{"eth0", "10.0.0.1", "1234", "10.0.0.2", "443", "TCP", "60 bytes"} {
		if !strings.Contains(out, want) {
			t.Fatalf("renderDetail() = %q, missing %q", out, want)
		}
	}
}

// TestHexDumpRows compares complete and partial rows with the standard library at absolute page offsets.
func TestHexDumpRows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		base int
	}{
		{"first page", 0},
		{"second page", 0x1d0},
		{"offset carry", 0xfffff0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var data [256]byte
			for i := range data {
				data[i] = byte(i)
			}
			for size := 0; size <= len(data); size++ {
				var want strings.Builder
				offset := tc.base
				for line := range strings.Lines(hex.Dump(data[:size])) {
					const prefix = len("00000000")
					fmt.Fprintf(&want, "%08x%s", offset, line[prefix:])
					offset += 16
				}
				if estimate := hexDumpSize(size); estimate != want.Len() {
					t.Fatalf("dump size %d for %d bytes, want %d", estimate, size, want.Len())
				}
				if got := hexDump(data[:size], tc.base); got != want.String() {
					t.Fatalf("dump mismatch at offset %x, size %d: got %q, want %q", tc.base, size, got, want.String())
				}
			}
		})
	}
}

// BenchmarkDetailDump measures the bytes rendered in a 40-line terminal and a full datagram.
func BenchmarkDetailDump(b *testing.B) {
	const (
		pageSize = 39 * 16
		maxFrame = 16 << 20
	)
	for _, tc := range []struct {
		name       string
		size, base int
	}{
		{"page", pageSize, 0x1d0},
		{"last", pageSize - 1, maxFrame - pageSize},
		{"datagram", 65535, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := make([]byte, tc.size)
			for i := range data {
				data[i] = byte(i & 0xff)
			}
			b.SetBytes(int64(tc.size))
			b.ReportAllocs()
			for b.Loop() {
				hexDump(data, tc.base)
			}
		})
	}
}

func TestHexDump_FullLineFormat(t *testing.T) {
	t.Parallel()
	data := []byte("0123456789abcdef") // exactly 16 bytes
	out := hexDump(data, 0)
	const expected = "00000000  30 31 32 33 34 35 36 37  38 39 61 62 63 64 65 66  |0123456789abcdef|\n"
	if out != expected {
		t.Fatalf("unexpected hex row %q", out)
	}
	if !strings.Contains(out, "00000000") {
		t.Fatalf("hexDump() = %q, missing offset", out)
	}
	if !strings.Contains(out, "|0123456789abcdef|") {
		t.Fatalf("hexDump() = %q, missing ASCII column", out)
	}
	if !strings.Contains(out, "30 31 32 33") { // hex for '0','1','2','3'
		t.Fatalf("hexDump() = %q, missing expected hex bytes", out)
	}
}

func TestHexDump_MultiLineOffsets(t *testing.T) {
	t.Parallel()
	data := make([]byte, 20) // spans two lines (16 + 4)
	out := hexDump(data, 0)
	if !strings.Contains(out, "00000000") || !strings.Contains(out, "00000010") {
		t.Fatalf("hexDump() = %q, want offsets for both lines", out)
	}
}

func TestHexDump_NonPrintableBytesBecomeDots(t *testing.T) {
	t.Parallel()
	data := []byte{0x00, 0x01, 0x1f, 0x7f, 0xff, 'A'}
	out := hexDump(data, 0)
	if !strings.Contains(out, "|.....A|") {
		t.Fatalf("hexDump() = %q, want non-printables rendered as '.'", out)
	}
}

// --- negative ---

func TestRenderDetail_NoRawBytesSaysSo(t *testing.T) {
	t.Parallel()
	p := detailPacket()
	p.Raw = nil
	out := renderDetail(p)
	if !strings.Contains(out, "no raw frame bytes") {
		t.Fatalf("renderDetail() = %q, want a note about missing raw bytes", out)
	}
	if strings.Contains(out, "Hex dump:") {
		t.Fatalf("renderDetail() = %q, should not print a hex dump header with no data", out)
	}
}

func TestRenderDetail_NoIPsOmitsAddressLines(t *testing.T) {
	t.Parallel()
	p := store.Packet{Time: time.Now(), Proto: store.ProtoARP, Length: 28}
	out := renderDetail(p)
	if strings.Contains(out, "Source:") || strings.Contains(out, "Dest:") {
		t.Fatalf("renderDetail() = %q, should omit Source/Dest when no IPs are set", out)
	}
}

func TestHexDump_EmptyDataProducesNoLines(t *testing.T) {
	t.Parallel()
	if out := hexDump(nil, 0); out != "" {
		t.Fatalf("hexDump(nil, 0) = %q, want empty", out)
	}
}

// --- load ---

func TestHexDump_Load_LargePayloadFast(t *testing.T) {
	t.Parallel()
	data := make([]byte, 65000)
	for i := range data {
		data[i] = byte(i)
	}
	out := hexDump(data, 0)
	if len(out) == 0 {
		t.Fatal("hexDump on a large payload produced no output")
	}
}

// --- stress ---

func TestHexDump_Stress_OddLengthsNeverMisalign(t *testing.T) {
	t.Parallel()
	for n := 0; n < 40; n++ {
		data := make([]byte, n)
		out := hexDump(data, 0)
		wantLines := (n + 15) / 16
		gotLines := strings.Count(out, "\n")
		if gotLines != wantLines {
			t.Fatalf("n=%d: hexDump produced %d lines, want %d", n, gotLines, wantLines)
		}
	}
}

// --- chaos ---

func TestHexDump_Chaos_RandomSizesNeverPanic(t *testing.T) {
	t.Parallel()
	rng := testsupport.NewSamples(5)
	for i := 0; i < 200; i++ {
		data := make([]byte, rng.Index(300))
		rng.Fill(data)
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("hexDump panicked at i=%d (len=%d): %v", i, len(data), rec)
				}
			}()
			_ = hexDump(data, 0)
		}()
	}
}

func TestRenderDetail_Chaos_ExtremeValuesNeverPanic(t *testing.T) {
	t.Parallel()
	cases := []store.Packet{
		{},
		{Time: time.Now(), SrcIP: netip.MustParseAddr("::1"), DstIP: netip.MustParseAddr("::1"), SrcPort: 65535, DstPort: 65535, Length: -1},
		{Time: time.Now(), Raw: make([]byte, 100000)},
	}
	for i, p := range cases {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("renderDetail panicked on case %d: %v", i, rec)
				}
			}()
			_ = renderDetail(p)
		}()
	}
}

// TestPacketTime keeps actual midnight distinct from a missing capture timestamp.
func TestPacketTime(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		at   time.Time
		want string
	}{
		{"absent", time.Time{}, "untimed"}, {"epoch midnight", time.Unix(0, 0).UTC(), "00:00:00.000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := packetTime(store.Packet{Time: tc.at}, "15:04:05.000"); got != tc.want {
				t.Fatalf("time %q want %q", got, tc.want)
			}
		})
	}
}

// TestDetailWindow keeps the header visible on entry and reaches the last partial line on demand.
func TestDetailWindow(t *testing.T) {
	t.Parallel()
	const height = 40
	packet := detailPacket()
	packet.Raw = make([]byte, 1025)
	packet.Raw[1024] = 'Z'
	packet.Length = len(packet.Raw)
	m := NewModelWithSource("eth0", newFakeSource())
	m.height = height
	m.setRows([]store.Packet{packet})
	for _, step := range []struct{ key, visible, hidden string }{
		{"enter", "tcpview - packet detail", "00000400  "},
		{"down", "Time:", "tcpview - packet detail"},
		{"up", "tcpview - packet detail", "00000400  "},
		{"pgdown", "00000400  5a", "tcpview - packet detail"},
		{"pgup", "tcpview - packet detail", "00000400  "},
		{"end", "00000400  5a", "tcpview - packet detail"},
		{"down", "00000400  5a", "tcpview - packet detail"},
		{"home", "tcpview - packet detail", "00000400  "},
		{"up", "tcpview - packet detail", "00000400  "},
		{"end", "00000400  5a", "tcpview - packet detail"},
	} {
		flowPress(&m, step.key)
		view := m.View()
		lines := strings.Count(view, "\n") + 1
		if m.state != viewDetail || lines > height || !strings.Contains(view, step.visible) || strings.Contains(view, step.hidden) {
			t.Fatalf("key %s produced %d lines, expected %q without %q", step.key, lines, step.visible, step.hidden)
		}
	}
	flowPress(&m, "q", "enter")
	if !strings.Contains(m.View(), "tcpview - packet detail") {
		t.Fatal("previous scroll carried over")
	}
}

// TestDetailHeight bounds the last byte on screens taller than the entire packet.
func TestDetailHeight(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		height int
	}{
		{"largest terminal", math.MaxUint16},
		{"largest integer", math.MaxInt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewModelWithSource("eth0", newFakeSource())
			m.state = viewDetail
			m.selected = detailPacket()
			m.height = initialDetailHeight
			want := m.View()
			resized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: tc.height})
			if got := resized.View(); got != want {
				t.Fatalf("tall terminal changed detail: got %q, want %q", got, want)
			}
		})
	}
}

// TestDetailResize checks a one-line terminal and recovery without losing the selected packet.
func TestDetailResize(t *testing.T) {
	t.Parallel()
	m := NewModelWithSource("eth0", newFakeSource())
	m.selected = detailPacket()
	m.state = viewDetail
	resize := func(height int) {
		next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: height})
		m = next.(Model)
	}
	scenario := chaos.Builder{Name: "terminal shrinks to a single line", Faults: []chaos.Fault{{
		Inject: func() { resize(1) }, Remediate: func() { resize(40) },
	}}, During: []func(*testing.T){func(t *testing.T) {
		if m.View() != "tcpview - packet detail" {
			t.Fatal(m.View())
		}
		flowPress(&m, "end")
		if !strings.HasPrefix(m.View(), "00000030  ") || strings.Contains(m.View(), "\n") {
			t.Fatal(m.View())
		}
	}}, After: []func(*testing.T){func(t *testing.T) {
		if !strings.Contains(m.View(), "tcpview - packet detail") || !strings.Contains(m.View(), "00000030  ") {
			t.Fatal(m.View())
		}
	}}}.Build()
	scenario(t)
}

// TestDetailLargeFrame checks exact page boundaries and sustained navigation at the offline size limit.
func TestDetailLargeFrame(t *testing.T) {
	t.Parallel()
	const (
		size   = 16 << 20
		cycles = 100
		budget = 10 * time.Second
	)
	m := NewModelWithSource("eth0", newFakeSource())
	m.state = viewDetail
	m.selected = detailPacket()
	m.selected.Raw = make([]byte, size)
	m.selected.Length = size
	if rows := strings.Count(m.View(), "\n") + 1; rows != initialDetailHeight {
		t.Fatalf("initial rows %d", rows)
	}
	m.height = 40
	if !strings.Contains(m.View(), "000001c0  ") || strings.Contains(m.View(), "000001d0  ") {
		t.Fatal("first page ended at wrong offset")
	}
	start := time.Now()
	for range cycles {
		flowPress(&m, "pgdown")
		if !strings.HasPrefix(m.View(), "000001d0  ") {
			t.Fatalf("next page %.40q", m.View())
		}
		flowPress(&m, "pgdown")
		if !strings.HasPrefix(m.View(), "00000440  ") {
			t.Fatalf("second page down %.40q", m.View())
		}
		flowPress(&m, "pgup")
		if !strings.HasPrefix(m.View(), "000001d0  ") {
			t.Fatal("page up skipped middle page")
		}
		flowPress(&m, "pgup")
		if !strings.HasPrefix(m.View(), "tcpview - packet detail") {
			t.Fatal("page up missed start")
		}
		flowPress(&m, "end")
		if !strings.Contains(m.View(), "00fffff0  ") || strings.Count(m.View(), "\n") != m.height-1 {
			t.Fatalf("last page %.40q", m.View())
		}
		flowPress(&m, "home")
	}
	if time.Since(start) > budget {
		t.Fatal("packet navigation exceeded load budget")
	}
}
