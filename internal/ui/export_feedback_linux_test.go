package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const (
	replyDir = "HDD"
	oldName  = "tcpview-export-0.pcapng"
	oldReply = "exported 1 packet(s) to " + replyDir + "/" + oldName + frameEnd
)

// TestExportBasename checks the name, numeric stamp and delimiter against the original expression.
func TestExportBasename(t *testing.T) {
	t.Parallel()
	pattern := regexp.MustCompile(`^(tcpview-export-[0-9]+[.]pcapng)([[:space:]\x1b]|$)`)
	for _, tc := range []struct{ name, before, after string }{
		{"prefix", "", oldName},
		{"stamp", "tcpview-export-", ".pcapng"},
		{"inside stamp", "tcpview-export-1", "9.pcapng"},
		{"extension", "tcpview-export-12", "pcapng"},
		{"missing extension", "tcpview-export-12", ""},
		{"delimiter", oldName, "next"},
		{"end", oldName, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkByteInsertions(tc.before, tc.after, func(in string) {
				t.Helper()
				var want string
				if match := pattern.FindStringSubmatch(in); match != nil {
					want = match[1]
				}
				if got := string(exportBasename([]byte(in))); got != want {
					t.Fatalf("filename recognition differs for %q: %q, want %q", in, got, want)
				}
			})
		})
	}
}

// TestSnapshotExportBacklog keeps stale redraws inside the measured key-to-confirmation interval.
func TestSnapshotExportBacklog(t *testing.T) {
	t.Parallel()
	const redraws = 2048
	queue := strings.Repeat(oldReply, redraws)
	trial := snapshotExports{dir: replyDir, confirmed: []snapshotConfirmation{{name: oldName, rows: 1}}}
	var keys strings.Builder
	var elapsed [snapshotExportCount]time.Duration
	for i := range elapsed {
		name := fmt.Sprintf("tcpview-export-%d.pcapng", i+1)
		reply := "exporting 1 packet(s) to " + replyDir + "/" + name + frameEnd
		reader := bufio.NewReader(io.MultiReader(strings.NewReader(queue), strings.NewReader(reply)))
		if err := trial.request(&keys, reader, 1); err != nil {
			t.Fatal(err)
		}
		got := trial.confirmed[i+1]
		if got.name != name || got.rows != 1 || keys.Len() != i+1 {
			t.Fatalf("incorrect export confirmation after backlog: %+v", got)
		}
		elapsed[i] = got.latency
	}
	p95 := historyP95(elapsed[:])
	t.Logf("%d stale replies per export, p95 feedback %s", redraws, p95)
	if p95 >= renderInterval {
		t.Fatal("export backlog exceeded the terminal latency target")
	}
}

// TestExportReplyRecovery preserves earlier confirmations across a truncated cursor and a fresh redraw.
func TestExportReplyRecovery(t *testing.T) {
	t.Parallel()
	const name = "tcpview-export-1.pcapng"
	const reply = "exported 1 packet(s) to " + replyDir + "/" + name + frameEnd
	trial := snapshotExports{dir: replyDir, confirmed: []snapshotConfirmation{{name: oldName, rows: 1}}}
	var keys strings.Builder
	var input io.Reader
	scenario := chaos.Builder{
		Name: "interrupt cursor after a previous export",
		Faults: []chaos.Fault{{
			Inject: func() {
				input = io.MultiReader(strings.NewReader(reply[:len(reply)-1]), iotest.ErrReader(io.ErrClosedPipe))
			},
			Remediate: func() { input = strings.NewReader(oldReply + reply) },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			err := trial.request(&keys, bufio.NewReader(input), 1)
			if !errors.Is(err, io.ErrClosedPipe) || len(trial.confirmed) != 1 || trial.confirmed[0].name != oldName {
				t.Fatalf("partial reply changed confirmations: %v %v", trial.confirmed, err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			err := trial.request(&keys, bufio.NewReader(input), 1)
			if err != nil || len(trial.confirmed) != 2 || trial.confirmed[1].name != name || keys.String() != "ee" {
				t.Fatalf("recovery missed a fresh reply: %v %v", trial.confirmed, err)
			}
		}},
	}
	scenario.Build()(t)
}

// BenchmarkExportFeedback isolates the two recognizers from file sync and terminal redraw scheduling.
func BenchmarkExportFeedback(b *testing.B) {
	trial := snapshotExports{dir: replyDir}
	var text strings.Reader
	reader := bufio.NewReader(&text)
	b.ReportAllocs()
	for b.Loop() {
		text.Reset(oldReply)
		reader.Reset(&text)
		if name, err := trial.awaitExport(reader, 1); err != nil || name != oldName {
			b.Fatalf("export confirmation %q: %v", name, err)
		}
	}
}
