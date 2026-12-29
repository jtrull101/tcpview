package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/remote"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
	"github.com/jtrull101/tcpview/internal/ui"
)

const startupBuffer = 1024 // Match the SSH source's pending packet capacity.

// startupSource buffers numbered frames before the terminal can start.
func startupSource(start time.Time, count int, closeErr error) *shutdownSource {
	s := &shutdownSource{noopSource: newNoopSource(), failure: closeErr}
	s.packets = make(chan store.Packet, startupBuffer)
	for i := range count {
		s.packets <- store.Packet{Time: start.Add(time.Duration(i)), Length: i + 1}
	}
	return s
}

// TestArchiveStartupCleanup checks the source already owned by an explicit remote selection.
func TestArchiveStartupCleanup(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		count    int
		closeErr error
	}{
		{"empty source", 0, nil},
		{"full source", startupBuffer, nil},
		{"simultaneous close failure", startupBuffer, errors.New("remote close failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			withStubs(t, nil, nil, func(cli command, _ *tea.Model) {
				checkArchiveStartup(t, cli, tc.count, tc.closeErr)
			})
		})
	}
}

// checkArchiveStartup fails archive setup then reopens a fresh, fully drained session.
func checkArchiveStartup(t *testing.T, cli command, count int, closeErr error) {
	t.Helper()
	dir := t.TempDir()
	blocked := filepath.Join(dir, "regular-file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "history")
	start := time.Unix(1700000000, 0)
	active := startupSource(start, count, closeErr)
	var opens, starts int
	cli.newArchive = store.NewArchive
	cli.newRemoteSource = func(remote.Options) (capture.Source, error) {
		opens++
		return active, nil
	}
	cli.runTerminal = func(m tea.Model) error {
		starts++
		model := m.(ui.Model)
		model.Shutdown()
		return model.ShutdownError()
	}
	var target string
	checkClosed := func(t *testing.T, wantCode, wantOpens, wantStarts int) string {
		t.Helper()
		var stderr strings.Builder
		code := cli.run([]string{"-remote", "fixture", "-remote-iface", "eth0",
			"-config", filepath.Join(dir, "missing"), "-archive-dir", target}, &stderr)
		if code != wantCode || opens != wantOpens || starts != wantStarts {
			t.Fatalf("exit %d, opens %d, terminal starts %d: %s", code, opens, starts, stderr.String())
		}
		if active.calls != 1 || len(active.packets) != 0 {
			t.Fatalf("source closed %d times, %d packets left", active.calls, len(active.packets))
		}
		return stderr.String()
	}
	scenario := chaos.Builder{
		Name: "archive path is a regular file after SSH opens",
		Faults: []chaos.Fault{{
			Inject:    func() { target = blocked },
			Remediate: func() { target, active = archive, startupSource(start, count, nil) },
		}},
		During: []func(*testing.T){func(t *testing.T) {
			message := checkClosed(t, 1, 1, 0)
			if !strings.Contains(message, "tcpview: archive:") || !strings.Contains(message, blocked) ||
				closeErr != nil && !strings.Contains(message, closeErr.Error()) {
				t.Fatalf("lost startup failure %q", message)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if message := checkClosed(t, 0, 2, 1); message != "" {
				t.Fatalf("fresh startup diagnostic %q", message)
			}
			rows, err := store.NewArchiveReader(archive).Range(start, start.Add(time.Second))
			if err != nil || len(rows) != count {
				t.Fatalf("reopened %d/%d packets: %v", len(rows), count, err)
			}
			for i, row := range rows {
				if row.Length != i+1 {
					t.Fatalf("packet %d has length %d", i, row.Length)
				}
			}
		}},
	}
	scenario.Build()(t)
}

// TestIdleSourceShutdown requires even a never-started terminal's source to finish its streams.
func TestIdleSourceShutdown(t *testing.T) {
	t.Parallel()
	source := newNoopSource()
	for range 2 {
		if err := source.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case _, ok := <-source.Packets():
			if ok {
				t.Error("unexpected packet from idle source")
			}
		default:
			t.Error("packet stream left open after close")
		}
		select {
		case _, ok := <-source.Errors():
			if ok {
				t.Error("unexpected error from idle source")
			}
		default:
			t.Error("error stream left open after close")
		}
	}
}
