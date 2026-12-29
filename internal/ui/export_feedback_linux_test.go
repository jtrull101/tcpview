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

// TestExportReplyBoundaries keeps the next command's bytes intact across reader and screen boundaries.
func TestExportReplyBoundaries(t *testing.T) {
	t.Parallel()
	const (
		freshName = "tcpview-export-1.pcapng"
		fresh     = "exported 1 packet(s) to " + replyDir + "/" + freshName + frameEnd
		refused   = exportBusyNotice + fresh
		next      = "next view" + frameEnd
		repeats   = 2048
	)
	queued := strings.Repeat(oldReply, repeats)
	// End a reader buffer one byte before the cursor terminator after the H in HDD.
	_, suffix, _ := strings.Cut(fresh, "H")
	exact := strings.Repeat("x", bufio.MaxScanTokenSize-len(fresh)) + fresh
	for _, tc := range []struct {
		name   string
		reply  string
		buffer int
		want   error
	}{
		{"one byte changed", queued + fresh, len(queued) + len(fresh) + len(next), nil},
		{"only one prior", oldReply + fresh, len(oldReply), nil},
		{"split repeated screen", queued + fresh, len(oldReply)*3 - 1, nil},
		{"cursor crosses buffer", oldReply + fresh, len(suffix) - 1, nil},
		{"small buffer", oldReply + fresh, 16, nil},
		{"limit", exact, 128, nil},
		{"over limit", "x" + exact, 128, bufio.ErrBufferFull},
		{"refusal after redraws", queued + refused, len(queued) + len(refused) + len(next), errExportBusy},
		{"invalid digit", queued + strings.Replace(fresh, "1.pcapng", "a.pcapng", 1) + fresh, len(fresh) * 6, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			trial := snapshotExports{dir: replyDir, confirmed: []snapshotConfirmation{{name: oldName, rows: 1}}}
			reader := bufio.NewReaderSize(strings.NewReader(tc.reply+next), tc.buffer)
			var keys strings.Builder
			err := trial.request(&keys, reader, 1)
			if !errors.Is(err, tc.want) || keys.String() != "e" {
				t.Fatalf("terminal response error %v, want %v after one key", err, tc.want)
			}
			if tc.want == nil {
				if len(trial.confirmed) != 2 || trial.confirmed[1].name != freshName {
					t.Fatalf("wrong confirmation after redraws: %+v", trial.confirmed)
				}
			} else if len(trial.confirmed) != 1 {
				t.Fatal("failure credited a confirmation")
			}
			if tc.want != bufio.ErrBufferFull {
				remaining, err := io.ReadAll(reader)
				if err != nil || string(remaining) != next {
					t.Fatalf("lost terminal boundary, %d bytes left: %v", len(remaining), err)
				}
			}
		})
	}
}

// TestDiscardRedraws consumes complete equal screens without touching unbuffered input.
func TestDiscardRedraws(t *testing.T) {
	t.Parallel()
	const fresh = "exported 1 packet(s) to " + replyDir + "/tcpview-export-1.pcapng" + frameEnd
	const next = "future command"
	for _, tc := range []struct {
		name, frame, pending, want string
	}{
		{"empty", "", fresh, fresh},
		{"empty buffer", oldReply, "", ""},
		{"one redraw", oldReply, oldReply, ""},
		{"changed file", oldReply, oldReply + oldReply + fresh + oldReply, fresh + oldReply},
		{"cursor differs", oldReply, oldReply + strings.TrimSuffix(oldReply, "H") + "x", strings.TrimSuffix(oldReply, "H") + "x"},
		{"short buffer", oldReply, oldReply[:len(oldReply)-1], oldReply[:len(oldReply)-1]},
		{"partial redraw", oldReply, oldReply + oldReply[:len(oldReply)-1], oldReply[:len(oldReply)-1]},
		{"refusal", oldReply, oldReply + exportBusyNotice, exportBusyNotice},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			later := strings.NewReader(next)
			reader := bufio.NewReader(io.MultiReader(strings.NewReader(tc.pending), later))
			if _, err := reader.Peek(len(tc.pending)); err != nil {
				t.Fatal(err)
			}
			if err := discardRedraws(reader, []byte(tc.frame)); err != nil {
				t.Fatal(err)
			}
			got, err := reader.Peek(reader.Buffered())
			if err != nil || string(got) != tc.want || later.Len() != len(next) {
				t.Fatalf("wrong buffered redraws %q, want %q, %d unbuffered bytes left: %v", got, tc.want, later.Len(), err)
			}
		})
	}
}

// BenchmarkExportBacklog measures one key through the first fresh response after a dense terminal backlog.
func BenchmarkExportBacklog(b *testing.B) {
	const redraws = 2048
	const latest = "tcpview-export-2.pcapng"
	const second = "tcpview-export-1.pcapng"
	const next = "exporting 1 packet(s) to " + replyDir + "/" + latest + frameEnd
	const other = "exporting 1 packet(s) to " + replyDir + "/" + second + frameEnd
	for _, tc := range []struct{ name, pair string }{
		{"one", oldReply + oldReply},
		{"alternating", oldReply + other},
	} {
		b.Run(tc.name, func(b *testing.B) {
			queue := strings.Repeat(tc.pair, redraws/2) + next
			var stream strings.Reader
			reader := bufio.NewReader(&stream)
			prior := []snapshotConfirmation{{name: oldName, rows: 1}, {name: second, rows: 1}}
			trial := snapshotExports{dir: replyDir, confirmed: prior}
			b.ReportAllocs()
			b.SetBytes(int64(len(queue)))
			for b.Loop() {
				stream.Reset(queue)
				reader.Reset(&stream)
				if name, err := trial.awaitExport(reader, 1); err != nil || name != latest || reader.Buffered() != 0 || stream.Len() != 0 {
					b.Fatalf("wrong confirmation %q after backlog: %v", name, err)
				}
			}
		})
	}
}
