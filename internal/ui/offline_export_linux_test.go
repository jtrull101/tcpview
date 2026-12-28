//go:build integration && performance

package ui

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket/pcapgo"
)

const offlineExportBudget = 3 * time.Minute

// exportKeyTimer measures from key submission through the cursor command of the requested screen.
func exportKeyTimer(t *testing.T, controller *os.File, reader *bufio.Reader) func(string, string) time.Duration {
	t.Helper()
	if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
		t.Fatal(err)
	}
	return func(key, marker string) time.Duration {
		t.Helper()
		begin := time.Now()
		if _, err := controller.WriteString(key); err != nil {
			t.Fatal(err)
		}
		if err := awaitTerminalFrame(reader, marker); err != nil {
			t.Fatalf("waiting for %q: %v", marker, err)
		}
		return time.Since(begin)
	}
}

// timeTerminalExport requires immediate feedback and measures navigation through full PTY frames.
func timeTerminalExport(t *testing.T, controller *os.File, reader *bufio.Reader, dir string) {
	t.Helper()
	key := exportKeyTimer(t, controller, reader)
	feedback := key("e", fmt.Sprintf("%d packet(s) to tcpview-export-", offlineHistoryCount))
	t.Logf("export feedback %v", feedback)
	if feedback >= renderInterval {
		t.Fatalf("export key blocked for %v", feedback)
	}
	const trials = 20
	var down, up [trials]time.Duration
	for i := range trials {
		down[i] = key("j", fmt.Sprintf("• 2 of %d matches", offlineHistoryCount))
		up[i] = key("k", fmt.Sprintf("• 1 of %d matches", offlineHistoryCount))
	}
	down95, up95 := historyP95(down[:]), historyP95(up[:])
	t.Logf("during export p95 down %v up %v", down95, up95)
	if down95 >= renderInterval || up95 >= renderInterval {
		t.Fatal("offline navigation exceeded the UI budget")
	}
	// A completed export could hide a blocked renderer or a quit that abandons work.
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if filepath.Ext(file.Name()) != ".tmp" {
			t.Fatalf("unexpected file before quit: %s", file.Name())
		}
	}
	closing := key("q", exportExitMarker)
	t.Logf("quit feedback %v", closing)
	if closing >= renderInterval {
		t.Fatalf("quit key blocked for %v", closing)
	}
}

// checkTerminalExport independently verifies every published packet after the browser exits.
func checkTerminalExport(t *testing.T, dir string, base time.Time, frame []byte, count int) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || filepath.Ext(files[0].Name()) != ".pcapng" {
		t.Fatalf("unexpected export files: %v %v", files, err)
	}
	file, err := os.Open(filepath.Join(dir, files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	reader, err := pcapgo.NewNgReader(file, pcapgo.DefaultNgReaderOptions)
	if err != nil {
		t.Fatal(err)
	}
	for i := range count {
		raw, info, err := reader.ZeroCopyReadPacketData()
		want := base.Add(time.Duration(i) * (time.Second / targetRate))
		if err != nil || !info.Timestamp.Equal(want) || info.Length != len(frame) || !bytes.Equal(raw, frame) {
			t.Fatalf("exported packet %d disagrees with source: %v %v", i, info, err)
		}
	}
	if _, _, err := reader.ZeroCopyReadPacketData(); err != io.EOF {
		t.Fatalf("expected end after %d packets: %v", count, err)
	}
	t.Logf("verified all %d packets exported before exit", count)
}
