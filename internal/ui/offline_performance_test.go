//go:build performance

package ui

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestOfflineResponse times a key through View after the file has been indexed.
func TestOfflineResponse(t *testing.T) {
	t.Parallel()
	measureOfflineResponse(t, "history.pcapng", writeNGHistory, time.Second/targetRate, targetRate*10)
}

// TestDenseOfflineResponse seeks beyond both ends of a three-second PCAPNG capture.
func TestDenseOfflineResponse(t *testing.T) {
	t.Parallel()
	measureOfflineResponse(t, "history.pcapng", writeNGHistory, time.Microsecond, offlineHistoryCount-1)
}

// TestDenseClassicOfflineResponse checks identical full-range seeks in classic PCAP.
func TestDenseClassicOfflineResponse(t *testing.T) {
	t.Parallel()
	measureOfflineResponse(t, "history.pcap", writeClassicHistory, time.Microsecond, offlineHistoryCount-1)
}

// TestOfflineClockJumpResponse forces full-range seeks after a timestamp regression.
func TestOfflineClockJumpResponse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		format string
		write  func(*testing.T, string, []store.Packet)
	}{
		{"pcap", writeClassicHistory},
		{"pcapng", writeNGHistory},
		{"gap", writeUntimedHistory},
		{"partial", func(t *testing.T, path string, frames []store.Packet) {
			// Keep both endpoints timed and remove every other interior timestamp.
			for i := 1; i < len(frames)-1; i += 2 {
				frames[i].Time = time.Time{}
			}
			writeNGHistory(t, path, frames)
		}},
	} {
		t.Run(tc.format, func(t *testing.T) {
			t.Parallel()
			file, _ := openOfflineHistory(t, "jump."+tc.format, time.Microsecond, func(t *testing.T, path string, frames []store.Packet) {
				frames[len(frames)/2].Time = frames[0].Time
				tc.write(t, path, frames)
			})
			if file.Chronological() {
				t.Fatal("clock regression did not disable chronological seeking")
			}
			if tc.format == "partial" {
				if _, timed := file.Timestamp(1); timed {
					t.Fatal("fixture lost untimed frames")
				}
			}
			if tc.format == "gap" {
				for i := 1; i < file.Len()-1; i++ {
					if _, timed := file.Timestamp(i); timed {
						t.Fatalf("unexpected timestamp in gap at %d", i)
					}
				}
			}
			measureIndexedResponse(t, file, offlineHistoryCount-1)
		})
	}
}

// writeUntimedHistory leaves only the first and last frame timed.
func writeUntimedHistory(t *testing.T, path string, packets []store.Packet) {
	t.Helper()
	for i := 1; i < len(packets)-1; i++ {
		packets[i].Time = time.Time{}
	}
	writeNGHistory(t, path, packets)
}

// writeNGHistory uses the regular export path to build the offline fixture.
func writeNGHistory(t *testing.T, path string, frames []store.Packet) {
	t.Helper()
	if _, err := export.WritePcapNG(path, frames); err != nil {
		t.Fatal(err)
	}
}

// TestClassicOfflineResponse applies the same browsing budgets to classic PCAP.
func TestClassicOfflineResponse(t *testing.T) {
	t.Parallel()
	measureOfflineResponse(t, "history.pcap", writeClassicHistory, time.Second/targetRate, targetRate*10)
}

// writeClassicHistory streams a nanosecond-resolution Ethernet capture to a private file.
func writeClassicHistory(t *testing.T, path string, frames []store.Packet) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	const bufferSize = 256 << 10
	out := bufio.NewWriterSize(file, bufferSize)
	writer := pcapgo.NewWriterNanos(out)
	if err := writer.WriteFileHeader(testsupport.Uint32(len(frames[0].Raw)), layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	for _, frame := range frames {
		info := gopacket.CaptureInfo{Timestamp: frame.Time, Length: frame.Length, CaptureLength: len(frame.Raw)}
		if err := writer.WritePacket(info, frame.Raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
}

// historyDigest checks the complete input with bounded memory outside the latency measurements.
func historyDigest(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	_, readErr := io.Copy(hash, file)
	if err := file.Close(); err != nil {
		t.Error(err)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(hash.Sum(nil))
}

const offlineHistoryCount = targetRate * 30

// protectOfflineFixture checks metadata after the browser closes and restores write access for Windows cleanup.
func protectOfflineFixture(t *testing.T, path string) {
	t.Helper()
	const ownerWrite = 0200
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0600); err != nil {
			t.Error(err)
		}
	})
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if original.Mode().Perm()&ownerWrite != 0 {
		t.Fatalf("offline fixture is writable: %v", original.Mode())
	}
	t.Cleanup(func() {
		current, err := os.Lstat(path)
		if err != nil {
			t.Error(err)
			return
		}
		if !os.SameFile(original, current) || original.Mode() != current.Mode() || !original.ModTime().Equal(current.ModTime()) {
			t.Error("browsing changed the capture identity, permissions or modification time")
		}
	})
}

// openOfflineHistory checks the original bytes and directory after closing the indexed capture.
func openOfflineHistory(t *testing.T, name string, spacing time.Duration, write func(*testing.T, string, []store.Packet)) (*capture.Offline, string) {
	t.Helper()
	const count = offlineHistoryCount
	raw, err := tcpFrames(t, false)(0)
	if err != nil {
		t.Fatal(err)
	}
	frames := make([]store.Packet, count)
	start := time.Unix(1700000000, 0)
	for i := range frames {
		frames[i] = store.Packet{Time: start.Add(time.Duration(i) * spacing), Raw: raw, Length: len(raw), Iface: "eth0"}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	write(t, path, frames)
	protectOfflineFixture(t, path)
	before := historyDigest(t, path)
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
		if historyDigest(t, path) != before {
			t.Error("browsing changed the input capture")
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != name {
			t.Errorf("unexpected directory contents %v: %v", files, err)
		}
	})
	return file, path
}

// measureOfflineResponse verifies rendering and read-only access for either file format.
func measureOfflineResponse(t *testing.T, name string, write func(*testing.T, string, []store.Packet), spacing time.Duration, distance int) {
	t.Helper()
	file, _ := openOfflineHistory(t, name, spacing, write)
	measureIndexedResponse(t, file, distance)
}

// measureIndexedResponse checks navigation and rendering against the expected seek distance.
func measureIndexedResponse(t *testing.T, file *capture.Offline, distance int) {
	t.Helper()
	const count = offlineHistoryCount
	const trials = 20
	const rank = (trials*95 - 1) / 100
	m := NewOfflineModel("history", file)
	for _, tc := range []struct {
		key, query        string
		matches, position int
	}{
		{"enter", "dport=443", count, 1},
		{"enter", "src=10.0.0.0/24 dst=10.0.0.2 sport=1234 dport=443 proto=tcp", count, 1},
		{"enter", "dport=80", 0, 0},
		{"enter", "", count, 1},
		{"right", "", count, distance + 1},
		{"left", "", count, count - distance},
	} {
		var samples [trials]time.Duration
		want := fmt.Sprintf("tcpview offline history • %d of %d matches • %d total\n", tc.position, tc.matches, count)
		for i := range samples {
			switch tc.key {
			case "enter":
				m, _ = update(t, m, keyMsg("/"))
				m.filterBar.input.SetValue(tc.query)
			case "left":
				m, _ = update(t, m, keyMsg("end"))
			default:
				m, _ = update(t, m, keyMsg("home"))
			}
			begin := time.Now()
			m, _ = update(t, m, keyMsg(tc.key))
			view := m.View()
			samples[i] = time.Since(begin)
			if !strings.HasPrefix(view, want) || file.Len() != count {
				t.Fatalf("%s %q: expected %s, got %s", tc.key, tc.query, want, view)
			}
		}
		slices.Sort(samples[:])
		t.Logf("%s %q p95 %v", tc.key, tc.query, samples[rank])
		if samples[rank] >= renderInterval {
			t.Errorf("%s %q exceeded %v", tc.key, tc.query, renderInterval)
		}
	}

	// Move to a distinct parent position each time so a repeat-selection cache cannot mask scan cost.
	var selections, dashboards [trials]time.Duration
	for i := range selections {
		position := i * (count / trials)
		m.offline.position = position
		m.loadPage()
		begin := time.Now()
		m, _ = update(t, m, keyMsg("f"))
		view := m.View()
		selections[i] = time.Since(begin)
		f := m.offline.flow
		if f == nil || f.forward.frames != count || f.reverse.frames != 0 || m.offline.position != position || !strings.Contains(view, "Flow TCP") {
			t.Fatalf("incorrect flow at %d", position)
		}
		begin = time.Now()
		m, _ = update(t, m, keyMsg("d"))
		view = m.View()
		dashboards[i] = time.Since(begin)
		if !strings.Contains(view, fmt.Sprintf("Selection dashboard • %d frames", count)) {
			t.Fatalf("incorrect dashboard at %d", position)
		}
		m, _ = update(t, m, keyMsg("esc"))
		m, _ = update(t, m, keyMsg("f"))
		if m.offline.position != position || m.offline.flow != nil {
			t.Fatalf("incorrect parent at %d", position)
		}
	}
	slices.Sort(dashboards[:])
	t.Logf("dashboard p95 %v", dashboards[rank])
	if dashboards[rank] >= renderInterval {
		t.Errorf("dashboard exceeded %v", renderInterval)
	}
	slices.Sort(selections[:])
	t.Logf("flow selection p95 %v", selections[rank])
	if selections[rank] >= renderInterval {
		t.Errorf("flow selection exceeded %v", renderInterval)
	}
}
