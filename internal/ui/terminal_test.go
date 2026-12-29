package ui

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

const (
	recentSnapshotMarker = "tcpview - recent snapshot: eth0"
	liveMarker           = "tcpview - live: eth0"
	helpMarker           = "tcpview - keybindings"
	exportExitMarker     = "Finishing export before exit…"
	frameEnd             = "\x1b[40;H"
)

// terminalFrameEnd recognizes Bubble Tea's final numbered cursor command, excluding cursor home.
func terminalFrameEnd(span []byte) bool {
	const prefix = "\x1b["
	command, ok := bytes.CutSuffix(span, []byte(";H"))
	if !ok {
		return false
	}
	start := bytes.LastIndexByte(command, prefix[0])
	return start >= 0 && start+len(prefix) <= len(command) && command[start+1] == prefix[1] && decimalDigits(command[start+len(prefix):])
}

// decimalDigits accepts a nonempty ASCII numeral without converting it to a machine integer.
func decimalDigits(text []byte) bool {
	for _, c := range text {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(text) > 0
}

// awaitTerminalFrame requires the requested view and the final cursor command in the same frame.
func awaitTerminalFrame(r *bufio.Reader, marker string) error {
	if marker == exportExitMarker {
		// A one-line replacement returns home instead of moving to a numbered row.
		// Check both home commands and the erasure of the previous table.
		const screen = "\x1b[H" + exportExitMarker + "\x1b[K\x1b[J\x1b[H"
		var got [len(screen)]byte
		if _, err := io.ReadFull(r, got[:]); err != nil {
			return err
		}
		if string(got[:]) != screen {
			return fmt.Errorf("unexpected export exit screen %q", got)
		}
		return nil
	}
	_, err := awaitTableFrame(r, marker)
	return err
}

// awaitTableFrame also reports the displayed row count for a complete recent snapshot.
func awaitTableFrame(r *bufio.Reader, marker string) (int, error) {
	matched, incomplete := false, false
	var rows int
	for {
		span, err := r.ReadSlice('H')
		if err != nil {
			return 0, err
		}
		if !matched {
			rows, matched = matchesTerminalView(span, marker)
		}
		if marker == recentSnapshotMarker && bytes.Contains(span, []byte("incomplete history, export unavailable")) {
			incomplete = true
		}
		if terminalFrameEnd(span) {
			if incomplete {
				return 0, errIncompleteSnapshot
			}
			if matched {
				return rows, nil
			}
		}
	}
}

// checkByteInsertions exercises empty input at the boundary, then every byte including invalid UTF-8.
func checkByteInsertions(before, after string, check func(string)) {
	check(before + after)
	for value := range 256 {
		check(before + string([]byte{byte(value)}) + after)
	}
}

// TestTerminalFrameEnd checks the byte parser against the original expression at every byte value.
func TestTerminalFrameEnd(t *testing.T) {
	t.Parallel()
	pattern := regexp.MustCompile(`\x1b\[[0-9]+;H$`)
	for _, tc := range []struct{ name, before, after string }{
		{"row", "\x1b[Htext\x1b[", ";H"},
		{"inside row", "\x1b[9", "0;H"},
		{"trailing byte", frameEnd, ""},
		{"escape", "text", "[40;H"},
		{"bracket", "\x1b", "40;H"},
		{"separator", "\x1b[40", "H"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkByteInsertions(tc.before, tc.after, func(in string) {
				t.Helper()
				if got := terminalFrameEnd([]byte(in)); got != pattern.MatchString(in) {
					t.Fatalf("cursor recognition differs for %q: %t", in, got)
				}
			})
		})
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

// TestTerminalExportExitFrame checks the complete one-line screen emitted after the table.
func TestTerminalExportExitFrame(t *testing.T) {
	t.Parallel()
	const home = "\x1b[H"
	const clear = "\x1b[K\x1b[J"
	for _, tc := range []struct {
		name, stream string
		complete     bool
	}{
		{"whole", home + exportExitMarker + clear + home, true},
		{"no opening command", exportExitMarker + clear + home, false},
		{"no content", home + clear + home, false},
		{"no clearing", home + exportExitMarker + home, false},
		{"no return home", home + exportExitMarker + clear, false},
		{"different screen", home + exportExitMarker + clear + frameEnd, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input := io.MultiReader(strings.NewReader(tc.stream[:1]), strings.NewReader(tc.stream[1:]))
			if err := awaitTerminalFrame(bufio.NewReader(input), exportExitMarker); (err == nil) != tc.complete {
				t.Fatalf("expected complete %t: %v", tc.complete, err)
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

// matchesTerminalView requires archived rows beyond the live ring in snapshot trials.
func matchesTerminalView(span []byte, marker string) (int, bool) {
	if marker != recentSnapshotMarker {
		return 0, bytes.Contains(span, []byte(marker))
	}
	_, rest, found := bytes.Cut(span, []byte(recentSnapshotMarker+"  ("))
	if !found {
		return 0, false
	}
	count, _, complete := bytes.Cut(rest, []byte(" packets shown)"))
	rows, err := strconv.Atoi(string(count))
	return rows, complete && err == nil && rows > ringCapacity
}

// TestSnapshotMarker rejects partial frames and windows satisfied by the live ring.
func TestSnapshotMarker(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		label string
		want  error
	}{
		{"0 packets shown)", io.EOF},
		{"1000 packets shown)", io.EOF},
		{"1001 packets", io.EOF},
		{"1001 packets shown)", nil},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			stream := strings.NewReader(recentSnapshotMarker + "  (" + tc.label + frameEnd)
			rows, err := awaitTableFrame(bufio.NewReader(stream), recentSnapshotMarker)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err == nil && rows != ringCapacity+1 || err != nil && rows != 0 {
				t.Fatalf("incorrect snapshot count %d", rows)
			}
		})
	}
}

// terminalFailure retains the transport error when a trial cannot finish.
func terminalFailure(err error, pipeline *capture.Pipeline) error {
	if pipeline == nil {
		return err
	}
	stats := pipeline.Progress()
	return fmt.Errorf("%w (pipeline received %d, pending %d, peak pending %d, peak payload bytes %d, %s)", err, stats.Received, stats.Pending, stats.PeakPending, stats.PeakPayloadBytes, stats.LossCounts())
}

// TestTerminalFailure checks counters during a stalled write and after its failure.
func TestTerminalFailure(t *testing.T) {
	t.Parallel()
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	p := capture.NewPipeline(store.NewRing(1, 0), func(batch []store.Packet) (uint64, error) {
		close(entered)
		<-release
		return uint64(len(batch)), errors.New("private path")
	})
	input := make(chan store.Packet, 2)
	input <- store.Packet{Raw: []byte{1}}
	input <- store.Packet{}
	close(input)
	go func() { defer close(done); p.Run(input) }()
	<-entered
	stalled := terminalFailure(io.ErrClosedPipe, p)
	close(release)
	<-done
	for _, tc := range []struct {
		name string
		got  error
		want string
	}{
		{"no pipeline", terminalFailure(io.ErrClosedPipe, nil), io.ErrClosedPipe.Error()},
		{"blocked", stalled, "received 2, pending 1, peak pending 1, peak payload bytes 1, archive queue dropped 0 (queue full 0, payload limit 0), writes failed 0"},
		{"failed", terminalFailure(io.ErrClosedPipe, p), "received 2, pending 0, peak pending 1, peak payload bytes 1, archive queue dropped 0 (queue full 0, payload limit 0), writes failed 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if !errors.Is(tc.got, io.ErrClosedPipe) || !strings.Contains(tc.got.Error(), tc.want) || strings.Contains(tc.got.Error(), "private path") {
				t.Fatal(tc.got)
			}
		})
	}
}

// errIncompleteSnapshot marks a terminal response that cannot satisfy the snapshot gate.
var errIncompleteSnapshot = errors.New("recent history incomplete")

// TestIncompleteSnapshotFrame distinguishes a final gap banner from loading or a partial render.
func TestIncompleteSnapshotFrame(t *testing.T) {
	t.Parallel()
	const preview = "tcpview - recent preview: eth0"
	const gap = "incomplete history, export unavailable"
	const loading = preview + " loading history, export unavailable" + frameEnd
	const ready = recentSnapshotMarker + "  (1001 packets shown)" + frameEnd
	for _, tc := range []struct {
		name, stream, marker string
		want                 error
	}{
		{"gap", preview + gap + frameEnd, recentSnapshotMarker, errIncompleteSnapshot},
		{"partial gap", preview + gap, recentSnapshotMarker, io.EOF},
		{"literal H before cursor", preview + gap + " Help", recentSnapshotMarker, io.EOF},
		{"loading then gap", loading + gap + frameEnd, recentSnapshotMarker, errIncompleteSnapshot},
		{"loading then ready", loading + ready, recentSnapshotMarker, nil},
		{"gap then live", gap + frameEnd + liveMarker + frameEnd, liveMarker, nil},
		{"gap before later snapshot", gap + frameEnd + ready, recentSnapshotMarker, errIncompleteSnapshot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reader := bufio.NewReader(strings.NewReader(tc.stream))
			if err := awaitTerminalFrame(reader, tc.marker); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
