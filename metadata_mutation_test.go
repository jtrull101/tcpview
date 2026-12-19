//go:build mutation

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMetadataMutations exercises privacy-sensitive assignments and rewind ordering that Gremlins does not mutate.
func TestMetadataMutations(t *testing.T) {
	t.Parallel()
	const ring = "internal/store/ring.go"
	const retained = "internal/ui/retained_test.go"
	const browser = "internal/ui/offline.go"
	const navigation = "TestOfflineUntimed"
	const offline = "internal/capture/offline.go"
	const archive = "internal/store/archive.go"
	const storageTest = "TestMetadataArchiveRotation"
	const cliTest = "TestArchiveRetentionModes"
	for _, tc := range []struct{ name, file, before, after, test, want string }{
		{"strand saturated producer", "internal/capture/live.go", "PacketsCtx(ctx)", "PacketsCtx(context.WithoutCancel(ctx))", "TestLiveSaturatedShutdown", "blocked goroutines remain"},
		{"trust replacement segment", archive, "!os.SameFile(expected, current)", "!os.SameFile(current, current)", "TestSessionSnapshotReplacement", "substituted segment"},
		{"inspect unrelated sessions", archive, "!strings.HasSuffix(segmentStem(f.name), r.session.suffix)", "false", "TestSessionRetention", "unrelated segment selected"},
		{"unmatched relative segment", archive, "filepath.Clean(f.Name())", "f.Name()", "TestRotationWorkingDirectory", "working directory segment missing"},
		{"append to prior segment", archive, "os.O_EXCL", "os.O_APPEND", "TestRotationExistingFile", "original segment changed"},
		{"forget retained ordinal", archive, "lastRotation(files)", "lastRotation(files[:0])", "TestRotationRestart", "restart reordered"},
		{"variable width rotation", archive, "%020d", "%d", "TestRotationTimestamp", "rotation "},
		{"accept altered payload", retained, "!bytes.Equal(payload, expected[:])", "!bytes.Equal(payload[1:], expected[1:])", "TestRetainedUDP", "want"},
		{"lose terminal frame", retained, "if next != total", "if next > total", "TestRetainedUDP", "want"},
		{"ignore archive corruption", retained, "return count, err", "return count, nil", "TestRetainedUDPRecovery", "expected one corrupt line"},
		{"stale encoder input", archive, "a.jsonInput = p", "", "TestArchiveEncoder", "JSONL bytes changed"},
		{"retained encoder input", archive, "a.jsonInput = Packet{}", "", "TestArchiveEncoder", "retained packet"},
		{"wrong binary destination", "internal/store/binary.go", "p.DstIP.AppendBinary", "p.SrcIP.AppendBinary", "TestArchiveEncoderAddresses", "address round trip"},
		{"wrong binary source", "internal/store/binary.go", "p.SrcIP.AppendBinary", "p.DstIP.AppendBinary", "TestArchiveEncoderAddresses", "address round trip"},
		{"phantom legacy eviction", ring, "r.AppendEvictions(p, nil)", "r.AppendEvictions(p, []Packet{{}})", "TestRing_AddAndSnapshot_Order", "unexpected eviction"},
		{"lost age eviction", ring, "\t\t\tdst = append(dst, r.evictOldestLocked())", "\t\t\tr.evictOldestLocked()", "TestRingAppendEvictions", "want"},
		{"discard eviction buffer", ring, "if r.count == r.cap {", "if r.count == r.cap { dst = dst[:len(dst):len(dst)]", "TestRingAppendEvictions", "capacity eviction allocated"},
		{"spurious eviction", "internal/capture/pipeline.go", "scratch[:0]", "scratch[:1]", "TestPendingWrap", "window"},
		{"missing time shown as midnight", "internal/ui/detail.go", "if at.IsZero()", "if !at.IsZero()", navigation, "row "},
		{"untimed table row", "internal/ui/model.go", `packetTime(p.Time, "15:04:05.000")`, `p.Time.Format("15:04:05.000")`, navigation, "row "},
		{"untimed detail", "internal/ui/detail.go", `packetTime(p.Time, "2006-01-02 15:04:05.000000")`, `p.Time.Format("2006-01-02 15:04:05.000000")`, navigation, "row "},
		{"seek through missing times", browser, "if candidate.IsZero()", "if !candidate.IsZero()", navigation, "moved to"},
		{"missing seek anchor", browser, "if at.IsZero()", "if !at.IsZero()", navigation, "moved to"},
		{"lost seek fallback", browser, "lastTimed = i", "", navigation, "moved to"},
		{"reverse seek direction", browser, "at.Sub(candidate)", "candidate.Sub(at)", navigation, "moved to"},
		{"clamped classic snapshot", offline, "SnapLength: reader.Snaplen()", "SnapLength: min(reader.Snaplen(), maxRecordSize)", "TestOfflineClassicSnapLength", "snapshot length"},
		{"lost file interface", offline, "packet.InterfaceOffset = interfaceOffset", "", "TestOfflineSections", "interface offset"},
		{"stale section interfaces", offline, "b.interfaces = b.interfaces[:0]", "", "TestOfflineSections", "interface offset"},
		{"wrong interface description", offline, "blocks.interfaces[ci.InterfaceIndex]", "blocks.interfaces[0]", "TestOfflineSections", "interface offset"},
		{"publish unflushed capture", "internal/export/pcapng.go", "flushed := false", "flushed := true", "TestExportPanic", "panic left output"},
		{"remove competing capture", "internal/export/pcapng.go", "errors.Join(err, dir.Remove(stage))\n}", "errors.Join(err, dir.Remove(target))\n}", "TestExportPublication", "competing capture changed"},
		{"merged export interfaces", "internal/export/pcapng.go", "interfaceOffset: p.InterfaceOffset,", "", "TestExportInterfaceIdentity", "merged distinct interface descriptions"},
		{"merged flow interfaces", "internal/ui/flow.go", "interfaceOffset: p.InterfaceOffset,", "", "TestFlowInterfaceIdentity", "reopened=false selected"},
		{"partial terminal output", "internal/ui/terminal_test.go", "terminalFrameEnd.Match(span) && matched", "matched", "TestTerminalMarker", "want EOF"},
		{"unrelated terminal output", "internal/ui/terminal_test.go", "terminalFrameEnd.Match(span) && matched", "terminalFrameEnd.Match(span)", "TestTerminalMarker", "want EOF"},
		{"binary precedence", "config.go", `!explicitFlags["archive-binary"]`, `explicitFlags["archive-binary"]`, cliTest, "unexpected binary archive"},
		{"lost binary option", "main.go", "ac.binary,", "false,", cliTest, "unexpected binary archive"},
		{"missing binary payload", "internal/store/binary.go", "out = append(out, p.Raw...)", "", "TestBinaryArchive", "round trip failed"},
		{"unstable archive sort", archive, "sort.SliceStable(out,", "sort.Slice(out,", "TestArchivedTimestampTies", "got frame"},
		{"reversed archive and ring", "internal/ui/model.go", "slices.Concat(m.rewindArchive, pkts)", "slices.Concat(pkts, m.rewindArchive)", "TestRewindTimestampTies", "got frame"},
		{"reversed pending and live frames", "internal/capture/pipeline.go", "append(append(archived, queued...), live...)", "append(append(archived, live...), queued...)", "TestPipelineWindowTies", "got frame"},
		{"raw bytes", archive, "p.Raw = nil", "", storageTest, "archive contains sensitive data"},
		{"free text", archive, `p.Summary = ""`, "", storageTest, "archive contains sensitive data"},
		{"missing marker", archive, "p.MetadataOnly = true", "", storageTest, "redaction or ownership failed"},
		{"reversed precedence", "config.go", `!explicitFlags["archive-metadata-only"]`, `explicitFlags["archive-metadata-only"]`, cliTest, "unexpected retention"},
		{"lost option", "main.go", "ac.metadataOnly,", "false,", cliTest, "unexpected retention"},
		{"partial export", "internal/ui/model.go", "if packet.MetadataOnly", "if packet.MetadataOnly && packet.Raw != nil", "TestMetadataOnlyExport", "mixed history export"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(data), tc.before) != 1 {
				t.Fatalf("expected one mutation site in %s", tc.file)
			}
			dir := t.TempDir()
			replacement := filepath.Join(dir, "mutant.go")
			if err := os.WriteFile(replacement, []byte(strings.Replace(string(data), tc.before, tc.after, 1)), 0600); err != nil {
				t.Fatal(err)
			}
			// Go overlays require the absolute source path as a dynamic JSON key.
			overlay, err := json.Marshal(struct{ Replace map[string]string }{map[string]string{path: replacement}})
			if err != nil {
				t.Fatal(err)
			}
			config := filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(config, overlay, 0600); err != nil {
				t.Fatal(err)
			}
			pkg := "./" + filepath.ToSlash(filepath.Dir(tc.file))
			cmd := exec.Command("go", "test", "-overlay", config, "-run", "^"+tc.test+"$", pkg)
			output, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(output), "--- FAIL: "+tc.test) || !strings.Contains(string(output), tc.want) {
				t.Fatalf("mutation did not trigger expected assertion: %v %s", err, output)
			}
		})
	}
}
