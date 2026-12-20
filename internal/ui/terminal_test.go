package ui

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
)

const (
	liveMarker = "tcpview - live: eth0"
	helpMarker = "tcpview - keybindings"
	frameEnd   = "\x1b[40;H"
)

// Bubble Tea's alternate-screen renderer ends a frame by positioning the cursor on its last line.
var terminalFrameEnd = regexp.MustCompile(`\x1b\[[0-9]+;H$`)

// awaitTerminalFrame requires the requested view and the final cursor command in the same frame.
func awaitTerminalFrame(r *bufio.Reader, marker string) error {
	matched := false
	for {
		span, err := r.ReadSlice('H')
		if err != nil {
			return err
		}
		matched = matched || bytes.Contains(span, []byte(marker))
		if terminalFrameEnd.Match(span) && matched {
			return nil
		}
	}
}

// TestTerminalMarker requires a complete view transition despite fragmented writes or repeated live redraws.
func TestTerminalMarker(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, stream string
		want         error
	}{
		{"fragmented", liveMarker + frameEnd + helpMarker + "Help" + frameEnd, nil},
		{"no help", strings.Repeat(liveMarker+frameEnd, 1000), io.EOF},
		{"partial", helpMarker, io.EOF},
		{"incomplete screen", helpMarker + "\x1b[K", io.EOF},
		{"literal H before cursor", helpMarker + " Help", io.EOF},
		{"oversize", strings.Repeat("x", bufio.MaxScanTokenSize), bufio.ErrBufferFull},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input := io.MultiReader(strings.NewReader(tc.stream[:1]), strings.NewReader(tc.stream[1:]))
			if err := awaitTerminalFrame(bufio.NewReader(input), helpMarker); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

// TestRewindMarker rejects a completed loading screen and a partial final screen.
func TestRewindMarker(t *testing.T) {
	t.Parallel()
	const loading = "tcpview - rewound: eth0  (0 packets shown)"
	const loaded = "tcpview - rewound: eth0  (50000 packets shown)"
	for _, tc := range []struct {
		name, suffix string
		want         error
	}{
		{"loading only", "", io.EOF},
		{"partial rows", loaded, io.EOF},
		{"complete rows", loaded + frameEnd, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input := strings.NewReader(loading + frameEnd + tc.suffix)
			if err := awaitTerminalFrame(bufio.NewReader(input), loaded); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
