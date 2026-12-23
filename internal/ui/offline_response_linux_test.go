//go:build integration && performance

package ui

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
)

// TestOfflineTerminalResponse measures complete frames on a private read-only mount.
func TestOfflineTerminalResponse(t *testing.T) {
	t.Parallel()
	binary := offlineBinary(t)
	for _, tc := range []struct {
		name  string
		write func(*testing.T, string, []store.Packet)
	}{{"pcapng", writeNGHistory}, {"pcap", writeClassicHistory}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := tcpFrames(t, false)(0)
			if err != nil {
				t.Fatal(err)
			}
			packets := make([]store.Packet, offlineHistoryCount)
			base := time.Unix(1700000000, 0)
			for i := range packets {
				packets[i] = store.Packet{Time: base.Add(time.Duration(i) * (time.Second / targetRate)), Raw: raw, Length: len(raw), Iface: "eth0"}
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "history."+tc.name)
			tc.write(t, path, packets)
			before := historyDigest(t, path)
			watchReadOnlyDirectory(t, dir)
			timeOfflineTerminal(t, binary, path)
			if historyDigest(t, path) != before {
				t.Error("input changed during browsing")
			}
		})
	}
}

// timeOfflineTerminal measures post-index actions through the final cursor command of each view.
func timeOfflineTerminal(t *testing.T, binary, path string) {
	t.Helper()
	const indexTimeout = 3 * time.Minute
	ctx, cancel := context.WithTimeout(t.Context(), indexTimeout+terminalTimeout)
	defer cancel()
	controller, terminal := terminalPair(t)
	cmd := offlineCommand(ctx, binary, path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal, terminal, terminal
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "HOME="+filepath.Dir(path))
	r := bufio.NewReaderSize(controller, bufio.MaxScanTokenSize)
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if t.Failed() {
			cancel()
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("browser exit: %v", err)
		}
	}()
	if err := controller.SetReadDeadline(start.Add(indexTimeout)); err != nil {
		t.Fatal(err)
	}
	first := fmt.Sprintf("• 1 of %d matches", offlineHistoryCount)
	if err := awaitTerminalFrame(r, first); err != nil {
		t.Fatal(err)
	}
	t.Log("startup", time.Since(start))
	const trials = 20
	steps := []struct {
		label, key, want string
		times            [trials]time.Duration
	}{
		{label: "right", key: "\x1b[C", want: fmt.Sprintf("• %d of %d matches", 1+targetRate*10, offlineHistoryCount)},
		{label: "left", key: "\x1b[D", want: first},
		{label: "detail", key: "\r", want: "tcpview - packet detail"},
		{label: "back", key: "q", want: first},
		{label: "dashboard", key: "d", want: fmt.Sprintf("Selection dashboard • %d frames", offlineHistoryCount)},
		{label: "close", key: "q", want: first},
		{label: "query", key: "/", want: "enter apply"},
		{label: "empty", key: "\x15dport=80\r", want: "0 of 0 matches"},
		{label: "query2", key: "/", want: "enter apply"},
		{label: "filter", key: "\x15src=10.0.0.0/24 dst=10.0.0.2 sport=1234 dport=443 proto=tcp\r", want: first},
	}
	for i := range trials {
		for j := range steps {
			step := &steps[j]
			if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
				t.Fatal(err)
			}
			begin := time.Now()
			if _, err := controller.WriteString(step.key); err != nil {
				t.Fatal(err)
			}
			if err := awaitTerminalFrame(r, step.want); err != nil {
				t.Fatalf("%s %d: %v", step.label, i, err)
			}
			step.times[i] = time.Since(begin)
		}
	}
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(err)
	}

	for _, step := range steps {
		p95 := historyP95(step.times[:])
		t.Logf("%s p95 %v", step.label, p95)
		if p95 >= renderInterval {
			t.Errorf("%s p95 %v exceeds budget %v", step.label, p95, renderInterval)
		}
	}
}
