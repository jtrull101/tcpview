package ui

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
)

const snapshotExportCount = 20

var errExportBusy = errors.New(exportBusyNotice)

// exportBasename borrows a complete filename ending at a space, control sequence or the end of the reply.
func exportBasename(reply []byte) []byte {
	const delimiters = " \t\n\v\f\r\x1b"
	body, ok := bytes.CutPrefix(reply, []byte("tcpview-export-"))
	if !ok {
		return nil
	}
	number, tail, ok := bytes.Cut(body, []byte(".pcapng"))
	if !ok || !decimalDigits(number) || len(tail) > 0 && !strings.ContainsRune(delimiters, rune(tail[0])) {
		return nil
	}
	return reply[:len(reply)-len(tail)]
}

// snapshotConfirmation binds a timed terminal reply to one exported file.
type snapshotConfirmation struct {
	name    string
	rows    int
	latency time.Duration
}

// snapshotExports ties each archive comparison to a complete terminal response.
type snapshotExports struct {
	dir       string
	confirmed []snapshotConfirmation
}

// snapshotExportDir keeps the generated filename visible on the fixed-width terminal.
func snapshotExportDir(t *testing.T) string {
	t.Helper()
	return snapshotExportPath(t, t.TempDir())
}

// TestSnapshotExportDirectory keeps the whole confirmation and the original private destination.
func TestSnapshotExportDirectory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, child string
	}{
		{"short", "H"},
		{"longer than the terminal", strings.Repeat("H", terminalColumns)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), tc.child)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			path := snapshotExportPath(t, dir)
			original, err := os.Stat(dir)
			if err != nil {
				t.Fatal(err)
			}
			visible, err := os.Stat(path)
			if err != nil || !os.SameFile(original, visible) {
				t.Fatalf("export redirected outside its fixture: %v", err)
			}
			m := NewModelWithSource("eth0", nil)
			m.SetExportDir(path)
			packet := samplePacket(1)
			packet.Raw = []byte("original")
			m.ring.Add(packet)
			m.refreshRows()
			pending, write := update(t, m, keyMsg("e"))
			if write == nil || pending.pendingExport == nil {
				t.Fatal("export was not scheduled")
			}
			name := filepath.Base(pending.pendingExport.path)
			published, _ := update(t, pending, write())
			for _, reply := range []string{pending.statusText(), published.statusText()} {
				if len(reply) > terminalColumns || !strings.HasSuffix(reply, filepath.Join(path, name)) {
					t.Fatalf("export filename outside %d columns: %q", terminalColumns, reply)
				}
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 || files[0].Name() != name {
				t.Fatalf("original destination has %v: %v", files, err)
			}
		})
	}
}

// snapshotExportPath supplies a short terminal path to the original private directory.
func snapshotExportPath(t *testing.T, dir string) string {
	t.Helper()
	// Even a relative path can fill the PTY before the filename in a nested worker.
	// Keep the same filesystem and directory alive until shutdown and verification.
	handle, err := os.OpenInRoot(dir, ".")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := handle.Close(); err != nil {
			t.Error(err)
		}
	})
	return fmt.Sprintf("/proc/self/fd/%d", handle.Fd())
}

// exportDue spaces 20 exports across the 285 scheduled snapshot and live pairs.
func exportDue(pair int) bool {
	const first, stride = 5, 14
	return pair >= first && (pair-first)%stride == 0
}

// request times the extra export key without moving the next scheduled live key.
func (s *snapshotExports) request(input io.StringWriter, output *bufio.Reader, rows int) error {
	start := time.Now()
	if _, err := input.WriteString("e"); err != nil {
		return err
	}
	name, err := s.awaitExport(output, rows)
	if err != nil {
		return err
	}
	s.confirmed = append(s.confirmed, snapshotConfirmation{name: name, rows: rows, latency: time.Since(start)})
	return nil
}

// awaitExport ignores queued redraws and accepts either the pending or published name.
func (s *snapshotExports) awaitExport(output *bufio.Reader, rows int) (string, error) {
	marker := []byte(fmt.Sprintf(" %d packet(s) to ", rows) + s.dir + string(os.PathSeparator))
	var frame []byte
	for {
		// A directory name may contain H, the final byte of a cursor command.
		span, err := output.ReadSlice('H')
		// A screen, including the closing command, can cross a reader buffer boundary.
		if err != nil && (err != bufio.ErrBufferFull || len(span) != output.Size()) {
			return "", err
		}
		if len(frame)+len(span) > bufio.MaxScanTokenSize {
			return "", bufio.ErrBufferFull
		}
		frame = append(frame, span...)
		if !terminalFrameEnd(frame) {
			continue
		}
		if bytes.Contains(frame, []byte(exportBusyNotice)) {
			return "", errExportBusy
		}
		if _, tail, ok := bytes.Cut(frame, marker); ok {
			if name := exportBasename(tail); len(name) != 0 && !s.seen(name) {
				return string(name), nil
			}
		}
		if err := discardRedraws(output, frame); err != nil {
			return "", err
		}
		frame = frame[:0]
	}
}

// discardRedraws consumes only byte-identical copies of an already rejected complete screen.
// Restrict comparison to bytes already buffered so a partial redraw never blocks a fresh reply.
func discardRedraws(output *bufio.Reader, frame []byte) error {
	n := output.Buffered()
	if len(frame) == 0 || n < len(frame) {
		return nil
	}
	pending, err := output.Peek(n)
	if err != nil {
		return err
	}
	for bytes.HasPrefix(pending, frame) {
		pending = pending[len(frame):]
	}
	_, err = output.Discard(n - len(pending))
	return err
}

// seen rejects a previous command's completion even if the new snapshot has the same count.
func (s *snapshotExports) seen(name []byte) bool {
	for _, prior := range s.confirmed {
		if prior.name == string(name) {
			return true
		}
	}
	return false
}

// verify checks every export after the full archive digest comparison, outside the throughput timer.
func (s *snapshotExports) verify(t *testing.T, history *store.ArchiveReader) {
	t.Helper()
	files, err := os.ReadDir(s.dir)
	if err != nil || len(files) != snapshotExportCount || len(s.confirmed) != snapshotExportCount {
		t.Fatalf("expected %d exports, got %d files and %d confirmations: %v", snapshotExportCount, len(files), len(s.confirmed), err)
	}
	var prior time.Time
	feedback := make([]time.Duration, len(s.confirmed))
	total := 0
	for i, f := range files {
		selection := s.confirmed[i]
		if filepath.Ext(f.Name()) != ".pcapng" || f.Name() != selection.name {
			t.Fatalf("unexpected export entry %s, terminal reported %s", f.Name(), selection.name)
		}
		prior, err = checkSnapshotExport(filepath.Join(s.dir, f.Name()), history, selection.rows, prior)
		if err != nil {
			t.Fatalf("export %d: %v", i, err)
		}
		total += selection.rows
		feedback[i] = selection.latency
	}
	p95 := historyP95(feedback)
	t.Logf("verified %d complete exports, %d frames, p95 export feedback %s", len(files), total, p95)
	if p95 >= renderInterval {
		t.Error("export terminal latency target missed")
	}
}

// checkSnapshotExport compares the displayed count and every output packet to the reopened archive.
func checkSnapshotExport(path string, history *store.ArchiveReader, count int, prior time.Time) (last time.Time, err error) {
	file, err := os.Open(path)
	if err != nil {
		return last, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	reader, err := pcapgo.NewNgReader(file, pcapgo.DefaultNgReaderOptions)
	if err != nil {
		return last, err
	}
	var want []store.Packet
	for i := range count {
		data, header, err := reader.ZeroCopyReadPacketData()
		if err != nil {
			return last, fmt.Errorf("reading frame %d of %d: %w", i, count, err)
		}
		if i == 0 {
			if !header.Timestamp.After(prior) {
				return last, errors.New("repeated or overlapping snapshot")
			}
			// This workload has increasing sequence numbers and monotone timestamps.
			want, err = history.Range(header.Timestamp, header.Timestamp.Add(recentStep))
			if err != nil {
				return last, err
			}
			if len(want) < count {
				return last, fmt.Errorf("archive has %d frames, expected at least %d", len(want), count)
			}
		}
		if header.Length != want[i].Length || !want[i].Time.Equal(header.Timestamp) || !bytes.Equal(data, want[i].Raw) {
			return last, fmt.Errorf("frame %d differs from archive", i)
		}
		last = header.Timestamp
	}
	if _, _, err := reader.ZeroCopyReadPacketData(); err != io.EOF {
		return last, fmt.Errorf("expected end after %d frames, got %v", count, err)
	}
	return last, nil
}

// TestSnapshotExportBusy rejects an older job's count even when it matches the new snapshot.
func TestSnapshotExportBusy(t *testing.T) {
	t.Parallel()
	const notice = exportBusyNotice
	const active = "\nexporting 1 packet(s) to dir/tcpview-export-123.pcapng"
	const published = "\nexported 1 packet(s) to dir/tcpview-export-123.pcapng"
	for _, tc := range []struct {
		name, output, want string
	}{
		{"same row count", notice + active + frameEnd, notice},
		{"different row count", notice + " exporting 2 packet(s) to previous.pcapng" + frameEnd, notice},
		{"finished before redraw", notice + published + frameEnd, notice},
		{"refusal after matching count", active + "\x1b[H" + notice + frameEnd, notice},
		{"partial redraw", notice + active, io.EOF.Error()},
		{"cursor home without completed frame", notice + active + "\x1b[H", io.EOF.Error()},
		{"oversize fragmented reply", strings.Repeat("H", bufio.MaxScanTokenSize) + frameEnd, bufio.ErrBufferFull.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			trial := snapshotExports{dir: "dir"}
			var keys strings.Builder
			err := trial.request(&keys, bufio.NewReader(strings.NewReader(tc.output)), 1)
			if err == nil || err.Error() != tc.want || keys.String() != "e" || len(trial.confirmed) != 0 {
				t.Fatalf("invalid feedback accepted or lost: %v, keys %q, confirmations %v", err, keys.String(), trial.confirmed)
			}
		})
	}
}

// TestSnapshotExportRedraw prevents stale confirmations from satisfying a later key.
func TestSnapshotExportRedraw(t *testing.T) {
	t.Parallel()
	const previous = "exporting 1 packet(s) to HDD/tcpview-export-123.pcapng" + frameEnd
	const completed = "exported 1 packet(s) to HDD/tcpview-export-123.pcapng" + frameEnd
	const fresh = "exporting 1 packet(s) to HDD/tcpview-export-124.pcapng" + frameEnd
	for _, tc := range []struct {
		name, response string
		want           error
	}{
		{"old count before refusal", previous + exportBusyNotice + frameEnd, errExportBusy},
		{"original job completed", completed, io.EOF},
		{"unfinished path", "exporting 1 packet(s) to HDD/tcpview-export-124" + frameEnd, io.EOF},
		{"backup file", "exported 1 packet(s) to HDD/tcpview-export-124.pcapng.bak" + frameEnd, io.EOF},
		{"old count before new path", completed + fresh, nil},
		{"different directory", "exported 1 packet(s) to elsewhere/tcpview-export-124.pcapng" + frameEnd, io.EOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			trial := snapshotExports{dir: "HDD"}
			var keys strings.Builder
			if err := trial.request(&keys, bufio.NewReader(strings.NewReader(previous)), 1); err != nil {
				t.Fatal(err)
			}
			stream := strings.NewReader(tc.response)
			output := bufio.NewReader(stream)
			err := trial.request(&keys, output, 1)
			if !errors.Is(err, tc.want) || stream.Len()+output.Buffered() != 0 || keys.String() != "ee" {
				t.Fatalf("stale export reply, got %v with %d bytes left, want %v", err, stream.Len()+output.Buffered(), tc.want)
			}
		})
	}
}

// TestSnapshotExportTrial exercises the schedule, response markers and independent file checks together.
func TestSnapshotExportTrial(t *testing.T) {
	t.Parallel()
	m, dir := archivedModelWithFormat(t, true)
	output := snapshotExports{dir: t.TempDir()}
	var keys strings.Builder
	wrongCount := "exported 11 packet(s) to " + filepath.Join(output.dir, "tcpview-export-001.pcapng")
	if err := output.request(&keys, bufio.NewReader(strings.NewReader(wrongCount+frameEnd)), 1); !errors.Is(err, io.EOF) || len(output.confirmed) != 0 {
		t.Fatalf("accepted incorrect export count: %v", err)
	}
	keys.Reset()
	const pairs = 285
	for pair := range pairs {
		if !exportDue(pair) {
			continue
		}
		packet := samplePacket(pair)
		packet.Time = time.Unix(int64(pair), 0)
		packet.Raw = []byte("frame")
		packet.Length = len(packet.Raw)
		if err := m.archive.Write(packet); err != nil {
			t.Fatal(err)
		}
		state := "exporting"
		if len(output.confirmed)%2 != 0 {
			state = "exported"
		}
		path := filepath.Join(output.dir, fmt.Sprintf("tcpview-export-%03d.pcapng", pair))
		response := bufio.NewReader(strings.NewReader(state + " 1 packet(s) to " + path + frameEnd))
		if err := output.request(&keys, response, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := export.WritePcapNG(path, []store.Packet{packet}); err != nil {
			t.Fatal(err)
		}
	}
	if keys.String() != strings.Repeat("e", snapshotExportCount) {
		t.Fatalf("wrong scheduled exports: %q", keys.String())
	}
	m.Shutdown()
	if err := m.ShutdownError(); err != nil {
		t.Fatal(err)
	}
	output.verify(t, store.NewArchiveReader(dir))
}

// TestSnapshotExportControl checks the independent reader against altered and incomplete outputs.
func TestSnapshotExportControl(t *testing.T) {
	t.Parallel()
	base := time.Unix(1700000000, 0)
	first, second := samplePacket(1), samplePacket(2)
	first.Time, second.Time = base, base.Add(time.Millisecond)
	first.Raw, second.Raw = []byte("start"), []byte("after")
	first.Length, second.Length = len(first.Raw), len(second.Raw)
	payload, wire, stamp := second, second, second
	payload.Raw = []byte("later")
	wire.Length++
	stamp.Time = stamp.Time.Add(time.Nanosecond)
	for _, tc := range []struct {
		name  string
		next  store.Packet
		count int
		prior time.Time
		want  string
	}{
		{"complete", second, 2, time.Time{}, ""},
		{"wrong bytes", payload, 2, time.Time{}, "frame 1 differs"},
		{"wrong length", wire, 2, time.Time{}, "frame 1 differs"},
		{"wrong timestamp", stamp, 2, time.Time{}, "frame 1 differs"},
		{"duplicate", first, 2, time.Time{}, "frame 1 differs"},
		{"trailing frame", second, 1, time.Time{}, "expected end"},
		{"missing archive data", second, 3, time.Time{}, "archive has 2"},
		{"reused window", second, 2, base, "repeated or overlapping"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, dir := archivedModelWithFormat(t, true)
			if n, err := m.archive.WriteBatch([]store.Packet{first, second}); n != 0 || err != nil {
				t.Fatalf("archive fixture: %d failed: %v", n, err)
			}
			m.Shutdown()
			if err := m.ShutdownError(); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "snapshot.pcapng")
			if _, err := export.WritePcapNG(path, []store.Packet{first, tc.next}); err != nil {
				t.Fatal(err)
			}
			last, err := checkSnapshotExport(path, store.NewArchiveReader(dir), tc.count, tc.prior)
			if tc.want == "" {
				if err != nil || !last.Equal(second.Time) {
					t.Fatalf("result %v %v", last, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}
