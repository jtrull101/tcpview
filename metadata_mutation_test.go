//go:build mutation

package main

import "testing"

// TestMetadataMutations exercises privacy-sensitive assignments and rewind ordering that Gremlins does not mutate.
func TestMetadataMutations(t *testing.T) {
	t.Parallel()
	const ring = "internal/store/ring.go"
	const jsonLine = "internal/store/json_line.go"
	const retained = "internal/ui/retained_test.go"
	const browser = "internal/ui/offline.go"
	const navigation = "TestOfflineUntimed"
	const offline = "internal/capture/offline.go"
	const archive = "internal/store/archive.go"
	const storageTest = "TestMetadataArchiveRotation"
	const cliTest = "TestArchiveRetentionModes"
	const remote = "internal/remote/ssh.go"
	const model = "internal/ui/model.go"
	const exportUI = "internal/ui/export.go"
	const feedback = "TestRejectedExportFeedback"
	const switching = "TestExportWhileSwitching"
	const packetTable = "internal/ui/packet_table.go"
	const filterBar = "internal/ui/filterbar.go"
	const copies = "TestModelTableCopies"
	const editor = "TestModelEditorRecovery"
	const rewind = "internal/ui/rewind.go"
	const selection = "internal/ui/selection.go"
	for _, tc := range []sourceMutation{
		{"lost switch confirmation", model, "if !m.statusIsExport {", "if m.statusIsExport {", switching, "missing or repeated export result at while opening"},
		{"lost switch export error", model, "m.exportFailure = err", "m.exportFailure = nil", switching, "missing or repeated export result at in picker"},
		{"lost switch open error", model, "m.err = errors.Join(m.err, err)", "m.err = err", switching, "wrong interface outcome"},
		{"lost switch progress", model, "if m.finishSwitch != nil {\n\t\tfmt.Fprintf(b,", "if m.finishSwitch == nil {\n\t\tfmt.Fprintf(b,", switching, "wrong opening status"},
		{"silent duplicate key", model, "m.exportDeclined = true", "m.exportDeclined = false", feedback, "no refusal alongside the active file"},
		{"sticky export refusal", model, "m.exportDeclined = false", "", feedback, "next key must clear only the refusal"},
		{"lost refusal on completion", exportUI, "m.pendingExport = nil", "m.pendingExport = nil; m.exportDeclined = false", feedback, "completion lost the refusal"},
		{"hidden active file", exportUI, "exportBusyNotice + \"\\n\" + status", "exportBusyNotice", feedback, "no refusal alongside the active file"},
		{"restore full table copy", model, "type Model struct {", "type Model struct { unused table.Model", "TestModelEventSize", "each UI event copies"},
		{"shared table cursor", packetTable, "t.Model = &next", "*t.Model = next", copies, "navigation moved both cursors"},
		{"shared captured rows", model, "m.table.edit()\n\tif len(m.table.Columns())", "if len(m.table.Columns())", copies, "empty replacement changed"},
		{"shared historical table", packetTable, "t.edit()\n\tt.fixed", "t.fixed", copies, "empty replacement changed"},
		{"shared historical cells", model, "m.table.fixed = slices.Clone(m.table.fixed)", "", copies, "resize changed the previous page"},
		{"shared offline cursor", browser, "m.table.edit()", "", "TestOfflineNavigation", "offline navigation moved both cursors"},
		{"shared opening focus", filterBar, "input.CursorEnd()\n\tf.input = &input", "input.CursorEnd()\n\t*f.input = input", editor, "invalid input lost focus"},
		{"shared closing focus", filterBar, "input.Blur()\n\tf.input = &input", "input.Blur()\n\t*f.input = input", editor, "closing the editor changed"},
		{"reuse exported live rows", model, "m.displayed.reusable = false", "m.displayed.reusable = true", "TestLivePageOwnership", "reused an exported page"},
		{"lose live storage ownership", model, "m.displayed.reusable = true", "m.displayed.reusable = false", "TestLivePageOwnership", "allocated another full live page"},
		{"retain broken payload", jsonLine, "return err == nil", "return err == nil || raw != nil", "TestJSONLinePayload", "direct payload decoding"},
		{"detach wrong raw field", jsonLine, "!bytes.Equal(tail, appendLiveTail(b[:0], p))", "len(tail) == 0", "TestJSONLinePayload", "direct payload decoding"},
		{"allocate idle ring", ring, "cap:    maxLen,", "buf: make([]Packet, maxLen), cap: maxLen,", "TestRingFirstWrite", "idle ring reserved"},
		{"copy ring from zero", ring, "copy(out, r.buf[r.start:])", "copy(out, r.buf)", "TestRingSnapshotStorage", "position 0 was"},
		{"lose wrapped ring tail", ring, "copy(out[n:], r.buf)", "copy(out[n:], r.buf[:0])", "TestRingSnapshotStorage", "position"},
		{"lose final viewport padding", packetTable, `strings.Join(lines, pad+"\n") + pad`, `strings.Join(lines, pad+"\n")`, "TestFullSnapshotPage", "cursor 0:"},
		{"retain previous archive", rewind, "!m.timeline.active || !m.rewindArchiveAt.Equal(m.timeline.at)", "!m.timeline.active", "TestRewindRetire", "retained obsolete window"},
		{"erase pending export packet", rewind, "m.rewindArchive, m.rewindArchiveAt = nil, time.Time{}", "if len(m.rewindArchive)>1 { m.rewindArchive[1].Raw=nil }; m.rewindArchive, m.rewindArchiveAt = nil, time.Time{}", "TestRewindFilterExport", "exported 256 frames"},
		{"miss deferred cleanup", rewind, "reclaim()", "_ = reclaim", "TestRewindReclamationDispatch", "active read missed cleanup"},
		{"repeat deferred cleanup", model, "m.beforeRewind = nil", "", "TestRewindReclamationDispatch", "completed read left cleanup armed"},
		{"grow every segment", archive, "out = slices.Concat(parts...)", "for _, part := range parts {out=append(out,part...)}", "TestJoinedWindow", "window retained"},
		{"reuse first match", selection, "i = s.offsets[i]", "i = s.offsets[0]", "TestRewindFilterOrder", "match 1 reordered"},
		{"include unselected capacity", selection, "pkts[first:end:end]", "pkts[first:end]", "TestRewindFilterStorage", "selection size"},
		{"filter only first packet", selection, "pkts[i].View()", "pkts[start].View()", "TestRewindFilterStorage", "selection size"},
		{"write unfiltered prefix", exportUI, "export.WriteSnapshot(path, count, packets.at)", "export.WritePcapNG(path, packets.packets[:count])", "TestRewindFilterExport", "exported match 0"},
		{"repeat first exported packet", "internal/export/pcapng.go", "return *at(i), nil", "return *at(0), nil", "TestWritePcapNG_RoundTrip", "packet 1 ="},
		{"overlap archive windows", model, "m.rewindSlot = make(chan struct{}, 1)", "m.rewindSlot = make(chan struct{}, 2)", "TestRewindReadStall", "overlapping archive decodes"},
		{"orphan archive read", rewind, "m.cancelRewind()", "", "TestRewindReadStall", "in-flight read not canceled"},
		{"deliver stale result", rewind, "result := read(ctx)", "result := read(ctx)\n\t\tctx = context.Background()", "TestRewindReadStall", "stalled read delivered a stale result"},
		{"ignore canceled segment", archive, "input := archiveInput{ctx: ctx, file: f}", "input := archiveInput{ctx: context.Background(), file: f}", "TestCanceledIndexedRange", "canceled indexed range yielded"},
		{"lose shared history cache", archive, "archiveSource: r.archiveSource, ctx: ctx", "archiveSource: &archiveSource{dir: r.dir, writer: r.writer, session: r.session}, ctx: ctx", "TestArchiveCanceledSnapshot", "lost the shared cache"},
		{"repaint cached rows", packetTable, "t.Model.SetRows(make([]table.Row, size))", "t.Model.SetRows(t.fixed)", "TestSnapshotPaint", "navigation re-renders cached rows"},
		{"retain old page", packetTable, `t.rendered = ""`, "", "TestSnapshotPaint", "live view retained a fixed page"},
		{"lose selection style", packetTable, "line = styles.Selected.Render(line)", "line = strings.Clone(line)", "TestSnapshotPaint", "wrong selected row"},
		{"ignore scrolling", packetTable, "min(t.top, cursor)", "cursor", "TestSnapshotVisibleRows", "visible row"},
		{"blocking offline export", model, "return m.pendingExport.run", "m.pendingExport.run(); return nil", "TestOfflineExportCommand", "export key blocked"},
		{"lost export offsets", model, "newOfflineExport(path, m.offline.file, m.offline.matches)", "newOfflineExport(path, m.offline.file, nil)", "TestOfflineExportSelection", "no pending flow export"},
		{"accepted stale export", exportUI, "job == nil || job != msg.job", "job == nil", "TestOfflineExportSelection", "stale export result changed retry"},
		{"lost export exit error", exportUI, "errors.Join(m.shutdownErr, msg.err)", "errors.Join(m.shutdownErr, nil)", "TestOfflineExportQuit", "wrong export exit"},
		{"lost terminal export", model, "_, err := job.write()", "var err error", "TestOfflineExportDirectExit", "direct exit outcome"},
		{"lost live selection", model, "newLiveExport(path, m.displayed)", "newLiveExport(path, packetSelection{})", "TestLiveExportSelection", "live export did not defer"},
		{"blocking live export", model, "m.pendingExport = newLiveExport(path, m.displayed)", "m.pendingExport = newLiveExport(path, m.displayed); m.pendingExport.run()", "TestLiveExportSelection", "live export did not defer"},
		{"capture left open", model, "\t\t\tm.stopCapture()\n", "", "TestLiveExportQuit", "capture was not retired"},
		{"delayed capture drain", model, "\tm.stopCapture()\n\tif job := m.pendingExport", "\tdefer m.stopCapture()\n\tif job := m.pendingExport", "TestLiveExportDirectExit", "terminal exit waited on export before draining capture"},
		{"lost prior shutdown error", exportUI, "errors.Join(m.shutdownErr, msg.err)", "errors.Join(msg.err)", "TestLiveExportStall", "missing shutdown error"},
		{"missed export exit screen", "internal/ui/terminal_test.go", "if marker == exportExitMarker {", "if marker == \"\" {", "TestTerminalExportExitFrame", "expected complete true"},
		{"missing reconnect process", remote, "return o.cmdFactory()", `return exec.Command("")`, "TestSSH_Stress_RapidReconnectDoesNotHang", "expected empty command output"},
		{"missing retry process", remote, "return o.cmdFactory()", `return exec.Command("")`, "TestSSH_CommandFailureReportsErrorAndRetries", "expected empty command output"},
		{"lost retry", remote, "backoff *= 2", "return", "TestSSH_CommandFailureReportsErrorAndRetries", "stream ended after 1 of 2 failures"},
		{"bypass signal drain", "main.go", "model.Shutdown()", "", "TestProgramShutdown", "source closed 0 times"},
		{"discard interrupt error", "main.go", "errors.Join(err, model.ShutdownError())", "model.ShutdownError()", "TestProgramShutdown", "exit error"},
		{"repeat keyboard drain", "internal/ui/model.go", "m.closed = true", "m.closed = false", "TestRepeatedShutdown", "repeated drain"},
		{"strand saturated producer", "internal/capture/live.go", "PacketsCtx(ctx)", "PacketsCtx(context.WithoutCancel(ctx))", "TestLiveSaturatedShutdown", "blocked goroutines remain"},
		{"trust replacement segment", archive, "!os.SameFile(expected, current)", "!os.SameFile(current, current)", "TestSessionSnapshotReplacement", "substituted segment"},
		{"inspect unrelated sessions", archive, "!strings.HasSuffix(segmentStem(f.name), r.session.suffix)", "false", "TestSessionRetention", "unrelated segment selected"},
		{"unmatched relative segment", archive, "filepath.Clean(f.Name())", "f.Name()", "TestRotationWorkingDirectory", "working directory segment missing"},
		{"append to prior segment", archive, "os.O_EXCL", "os.O_APPEND", "TestRotationExistingFile", "original segment changed"},
		{"forget retained ordinal", archive, "lastRotation(files)", "lastRotation(files[:0])", "TestRotationRestart", "restart reordered"},
		{"variable width rotation", archive, "%020d", "%d", "TestRotationTimestamp", "rotation "},
		{"accept altered payload", retained, "return bytes.Equal(payload, expected[:])", "return bytes.Equal(payload[1:], expected[1:])", "TestRetainedUDP", "want"},
		{"trust sequence alone", retained, "return bytes.Equal(payload, expected[:])", "return len(payload) == frameBytes && bytes.Equal(payload[frameBytes-sequenceBytes:], expected[frameBytes-sequenceBytes:])", "TestLivePayload", "missed corruption at byte 0"},
		{"lose terminal frame", retained, "if next != total", "if next > total", "TestRetainedUDP", "want"},
		{"ignore archive corruption", retained, "return count, err", "return count, nil", "TestRetainedUDPRecovery", "expected one corrupt line"},
		{"lose comparison failure", retained, "if err := observe(frame); err != nil {", "if err := observe(frame); err == nil {", "TestRetainedObserver", "observer failure"},
		{"stale encoder input", archive, "a.jsonInput = p", "", "TestArchiveEncoder", "JSONL bytes changed"},
		{"retained encoder input", archive, "a.jsonInput = Packet{}", "", "TestArchiveEncoder", "retained packet"},
		{"wrong binary destination", "internal/store/binary.go", "p.DstIP.AppendBinary", "p.SrcIP.AppendBinary", "TestArchiveEncoderAddresses", "address round trip"},
		{"wrong binary source", "internal/store/binary.go", "p.SrcIP.AppendBinary", "p.DstIP.AppendBinary", "TestArchiveEncoderAddresses", "address round trip"},
		{"phantom legacy eviction", ring, "r.AppendEvictions(p, nil)", "r.AppendEvictions(p, []Packet{{}})", "TestRing_AddAndSnapshot_Order", "unexpected eviction"},
		{"lost age eviction", ring, "\t\t\tdst = append(dst, r.evictOldestLocked())", "\t\t\tr.evictOldestLocked()", "TestRingAppendEvictions", "want"},
		{"discard eviction buffer", ring, "if r.count == r.cap {", "if r.count == r.cap { dst = dst[:len(dst):len(dst)]", "TestRingAppendEvictions", "capacity eviction allocated"},
		{"forget drop peak", "internal/capture/pipeline.go", "max(p.progress.longestDropRun, p.dropRun)", "p.dropRun", "TestArchiveDropRuns", "drop run:"},
		{"join drop runs", "internal/capture/pipeline.go", "p.dropRun = 0", "", "TestArchiveDropRuns", "drop run:"},
		{"unpublished index group", "internal/store/index.go", "idx.files[path] = groups", "", "TestIndexGroupPublication", "published 0 groups"},
		{"omit last index group", "internal/store/index.go", "idx.files[path] = groups", "idx.files[path] = groups[:len(groups)-1]", "TestIndexGroupPublication", "published 0 groups"},
		{"forget frame peak", "internal/capture/pipeline.go", "max(p.progress.PeakPending, p.progress.Pending)", "p.progress.Pending", "TestPendingPeaks", "unexpected peaks"},
		{"forget payload peak", "internal/capture/pipeline.go", "max(p.progress.PeakPayloadBytes, p.progress.PendingPayloadBytes)", "p.progress.PendingPayloadBytes", "TestPendingPeaks", "unexpected peaks"},
		{"spurious eviction", "internal/capture/pipeline.go", "scratch[:0]", "scratch[:1]", "TestPendingWrap", "window"},
		{"missing time shown as midnight", "internal/ui/detail.go", "if !p.HasTime()", "if p.HasTime()", navigation, "row "},
		{"untimed table row", "internal/ui/model.go", `packetTime(p, "15:04:05.000")`, `p.Time.Format("15:04:05.000")`, navigation, "row "},
		{"untimed detail", "internal/ui/detail.go", `packetTime(p, "2006-01-02 15:04:05.000000")`, `p.Time.Format("2006-01-02 15:04:05.000000")`, navigation, "row "},
		{"seek through missing times", browser, "if !present", "if present", navigation, "moved to"},
		{"missing seek anchor", browser, "if !timed", "if timed", navigation, "moved to"},
		{"lost seek fallback", browser, "fallbackStart = i", "", navigation, "moved to"},
		{"untimed block edge", browser, "return j", "return fallbackStart", "TestOfflineBlockSeek", "position "},
		{"reverse seek direction", browser, "at.Sub(candidate)", "candidate.Sub(at)", navigation, "moved to"},
		{"collapsed capture parent", archive, "dir, name = filepath.Split(path)", "dir, name = filepath.Dir(path), filepath.Base(path)", "TestSplitCapturePath", "split "},
		{"inferred capture name", archive, "dir, name = filepath.Split(path)", "dir, name = filepath.Split(path); name = filepath.Base(path)", "TestCaptureDirectoryPath", "opened a directory path as a file"},
		{"unbounded classic reservation", offline, "min(max(remaining, 0)/largest, recordsPerBlock)", "max(remaining, 0)/largest", "TestClassicIndexCapacity", "reserved"},
		{"unchecked classic snapshot declaration", offline, "int64(min(snapLength, maxRecordSize))", "int64(snapLength)", "TestClassicIndexCapacity", "reserved"},
		{"negative classic payload budget", offline, "max(remaining, 0)/largest", "remaining/largest", "TestClassicIndexCapacity", "reserved"},
		{"discarded classic reservation", offline, "classicIndexCapacity(o.initial.Size()-offset, iface.SnapLength)", "0", "TestOfflineClassicReservation", "indexed 257 frames in"},
		{"oversized verification buffer", offline, "min(tail, headerChunkSize)", "headerChunkSize", "TestOfflineVerificationSpace", "verification storage"},
		{"unbounded verification buffer", offline, "min(tail, headerChunkSize)", "tail", "TestOfflineVerificationSpace", "verification storage"},
		{"undersized verification buffer", offline, "tail = max(tail, h.size)", "tail = h.size", "TestOfflineVerificationSpace", "verification storage"},
		{"lost capture identity", offline, "!os.SameFile(o.initial, info) || ", "", "TestOfflineBeforeIndex", "replacement indexed"},
		{"lost capture stat error", offline, "errors.Join(err, root.Close())", "root.Close()", "TestOfflineInspectionErrors", "missing input returned"},
		{"forget enhanced option", offline, "seen[code] = true", "seen[code] = false", "TestOfflineEnhancedMultiplicity", "accepted conflicting options"},
		{"forget section or DNS option", offline, "seenMetadata |= mask", "seenMetadata = 0", "TestOfflineOptionMultiplicity", "accepted duplicate"},
		{"forget statistics option", offline, "seenStatistics[code] = true", "seenStatistics[code] = false", "TestOfflineStatisticsMultiplicity", "accepted duplicate statistics"},
		{"discard retention storage", archive, "a.retention = files[:cap(files)]", "a.retention = nil", "TestRetentionGrowth", "missing retention storage"},
		{"forget interface option", offline, "fields[code] = true", "fields[code] = false", "TestOfflineInterfaceOptions", "published partial interface index"},
		{"clamped classic snapshot", offline, "SnapLength: reader.Snaplen()", "SnapLength: min(reader.Snaplen(), maxRecordSize)", "TestOfflineClassicSnapLength", "snapshot length"},
		{"lost file interface", offline, "packet.InterfaceOffset = header.offset", "", "TestOfflineSections", "interface offset"},
		{"stale section interfaces", offline, "b.interfaces = b.interfaces[:0]", "", "TestOfflineSections", "interface offset"},
		{"wrong interface description", offline, "blocks.interfaces[ci.InterfaceIndex]", "blocks.interfaces[0]", "TestOfflineSections", "interface offset"},
		{"publish unflushed capture", "internal/export/pcapng.go", "flushed := false", "flushed := true", "TestExportPanic", "panic left output"},
		{"omit data barrier", "internal/export/pcapng.go", "syncStage(f)", "error(nil)", "TestExportSync", "expected one data sync"},
		{"sync before buffer flush", "internal/export/pcapng.go", "stream.finish()", "syncStage(f)", "TestExportSync", "data sync before final flush"},
		{"discard section error", "internal/export/pcapng.go", "if err := s.writer.Flush(); err != nil {\n\t\treturn err\n\t}\n\tif s.stage != nil", "s.writer.Flush()\n\tif s.stage != nil", "TestExportStageRecovery", "lost write"},
		{"merge staging and section buffers", "internal/export/pcapng.go", "output: struct{ io.Writer }{stage}", "output: stage", "TestExportStageBatches", "stage writes"},
		{"discard staging buffer", "internal/export/pcapng.go", "return s.stage.Flush()", "return nil", "TestExportSync", "data sync before final flush"},
		{"discard final staging error", "internal/export/pcapng.go", "return s.stage.Flush()", "s.stage.Flush(); return nil", "TestExportStageRecovery", "lost write"},
		{"discard data sync error", "internal/export/pcapng.go", "if err := syncStage(f); err != nil", "if err := syncStage(f); err == nil", "TestExportSync", "lost data sync failure"},
		{"lose unsupported link failure", "internal/export/pcapng.go", "err = link(stage, target)", "err = nil", "TestExportUnavailablePublication", "unsupported publication"},
		{"remove competing capture", "internal/export/pcapng.go", "errors.Join(err, dir.Remove(stage))\n}", "errors.Join(err, dir.Remove(target))\n}", "TestExportPublication", "competing capture changed"},
		{"merged export interfaces", "internal/export/pcapng.go", "interfaceOffset: p.InterfaceOffset,", "", "TestExportInterfaceIdentity", "merged distinct interface descriptions"},
		{"merged flow interfaces", "internal/ui/flow.go", "interfaceOffset: p.InterfaceOffset(),", "", "TestFlowInterfaceIdentity", "reopened=false selected"},
		{"missed gap", "internal/ui/terminal_test.go", "incomplete = true", "incomplete = false", "TestIncompleteSnapshotFrame", "want recent history incomplete"},
		{"partial gap", "internal/ui/terminal_test.go", "incomplete = true", "return 0, errIncompleteSnapshot", "TestIncompleteSnapshotFrame", "want EOF"},
		{"wrong snapshot count", "internal/ui/terminal_test.go", "return rows, nil", "return rows + 1, nil", "TestSnapshotMarker", "incorrect snapshot count"},
		{"gap outside snapshot", "internal/ui/terminal_test.go", "marker == recentSnapshotMarker && bytes.Contains", "bytes.Contains", "TestIncompleteSnapshotFrame", "want <nil>"},
		{"empty cursor row", "internal/ui/terminal_test.go", "return len(text) > 0", "return true", "TestTerminalFrameEnd", "cursor recognition differs"},
		{"malformed cursor row", "internal/ui/terminal_test.go", "c < '0' || c > '9'", "c < '0' || c > ':'", "TestTerminalFrameEnd", "cursor recognition differs"},
		{"first cursor only", "internal/ui/terminal_test.go", "bytes.LastIndex(command,", "bytes.Index(command,", "TestTerminalFrameEnd", "cursor recognition differs"},
		{"partial terminal output", "internal/ui/terminal_test.go", "if terminalFrameEnd(span) {", "if matched {", "TestTerminalMarker", "want EOF"},
		{"unrelated terminal output", "internal/ui/terminal_test.go", "if matched {", "if true {", "TestTerminalMarker", "want EOF"},
		{"buffered precedence", "config.go", `!explicitFlags["archive-buffered"]`, `explicitFlags["archive-buffered"]`, "TestArchiveBuffered", "buffered queue want"},
		{"replace remote host", "main.go", `singleInputFlag(fs, "remote",`, `fs.String("remote", "",`, "TestCaptureSourceArguments", "source selection returned 1"},
		{"replace remote interface", "main.go", `singleInputFlag(fs, "remote-iface",`, `fs.String("remote-iface", "",`, "TestCaptureSourceArguments", "source selection returned 1"},
		{"ignore buffered flag", "main.go", "buffered: *bufferedArchive,", "buffered: !*bufferedArchive,", "TestArchiveBuffered", "buffered queue want"},
		{"ignore queue at startup", "internal/ui/model.go", "write, m.queueProfile", "write, capture.DefaultQueue", "TestBufferedArchiveAdmission", "queue admission session"},
		{"binary precedence", "config.go", `!explicitFlags["archive-binary"]`, `explicitFlags["archive-binary"]`, cliTest, "unexpected binary archive"},
		{"lost binary option", "main.go", "ac.binary,", "false,", cliTest, "unexpected binary archive"},
		{"missing binary payload", "internal/store/binary.go", "out = append(out, p.Raw...)", "", "TestBinaryArchive", "round trip failed"},
		{"unstable archive sort", archive, "sort.SliceStable(out,", "sort.Slice(out,", "TestArchivedTimestampTies", "got frame"},
		{"reversed archive and ring", "internal/ui/model.go", "slices.Concat(m.rewindArchive, pkts)", "slices.Concat(pkts, m.rewindArchive)", "TestRewindTimestampTies", "got frame"},
		{"reversed pending and live frames", "internal/capture/pipeline.go", "append(queued, live...)", "append(live, queued...)", "TestPipelineWindowTies", "got frame"},
		{"raw bytes", archive, "p.Raw = nil", "", storageTest, "archive contains sensitive data"},
		{"free text", archive, `p.Summary = ""`, "", storageTest, "archive contains sensitive data"},
		{"missing marker", archive, "p.MetadataOnly = true", "", storageTest, "redaction or ownership failed"},
		{"reversed precedence", "config.go", `!explicitFlags["archive-metadata-only"]`, `explicitFlags["archive-metadata-only"]`, cliTest, "unexpected retention"},
		{"lost option", "main.go", "ac.metadataOnly,", "false,", cliTest, "unexpected retention"},
		{"partial export", selection, "if packet.MetadataOnly", "if packet.MetadataOnly && packet.Raw != nil", "TestMetadataOnlyExport", "mixed history export"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			verifySourceMutation(t, tc)
		})
	}
}
