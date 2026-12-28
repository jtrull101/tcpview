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

// snapshotExports ties each archive comparison to a complete terminal response.
type snapshotExports struct {
	dir      string
	rows     []int
	feedback []time.Duration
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
	// A fast publication can replace the pending message before the next redraw.
	if err := awaitTerminalFrame(output, fmt.Sprintf(" %d packet(s) to ", rows)); err != nil {
		return err
	}
	s.feedback = append(s.feedback, time.Since(start))
	s.rows = append(s.rows, rows)
	return nil
}

// verify checks every export after the full archive digest comparison, outside the throughput timer.
func (s *snapshotExports) verify(t *testing.T, history *store.ArchiveReader) {
	t.Helper()
	files, err := os.ReadDir(s.dir)
	if err != nil || len(files) != snapshotExportCount || len(s.rows) != snapshotExportCount || len(s.feedback) != snapshotExportCount {
		t.Fatalf("expected %d exports, got %d files, %d selections and %d responses: %v", snapshotExportCount, len(files), len(s.rows), len(s.feedback), err)
	}
	var prior time.Time
	total := 0
	for i, f := range files {
		if filepath.Ext(f.Name()) != ".pcapng" {
			t.Fatalf("unexpected export entry %s", f.Name())
		}
		prior, err = checkSnapshotExport(filepath.Join(s.dir, f.Name()), history, s.rows[i], prior)
		if err != nil {
			t.Fatalf("export %d: %v", i, err)
		}
		total += s.rows[i]
	}
	p95 := historyP95(s.feedback)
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

// TestSnapshotExportTrial exercises the schedule, response markers and independent file checks together.
func TestSnapshotExportTrial(t *testing.T) {
	t.Parallel()
	m, dir := archivedModelWithFormat(t, true)
	output := snapshotExports{dir: t.TempDir()}
	var keys strings.Builder
	if err := output.request(&keys, bufio.NewReader(strings.NewReader("exported 11 packet(s) to file"+frameEnd)), 1); !errors.Is(err, io.EOF) || len(output.feedback) != 0 {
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
		if len(output.rows)%2 != 0 {
			state = "exported"
		}
		response := bufio.NewReader(strings.NewReader(state + " 1 packet(s) to file" + frameEnd))
		if err := output.request(&keys, response, 1); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(output.dir, fmt.Sprintf("%03d.pcapng", pair))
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
