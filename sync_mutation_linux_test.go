//go:build mutation

package main

import "testing"

// TestSyncDeadlineMutations checks Linux close accounting, input confinement and benchmark controls.
func TestSyncDeadlineMutations(t *testing.T) {
	t.Parallel()
	const archive = "internal/store/archive.go"
	const full = "internal/ui/full_archive_linux_test.go"
	const device = "internal/ui/hdd_device_linux_test.go"
	const terminal = "internal/ui/terminal_linux_test.go"
	const exported = "internal/ui/snapshot_export_linux_test.go"
	const busy = "TestSnapshotExportBusy"
	const file = "internal/ui/sync_traffic_linux_test.go"
	const check = "if err := ctx.Err(); err != nil {\n\t\t\treturn err\n\t\t}\n\t\t"
	const barrier = "started = now()\n\t\terr = file.Sync()"
	const completedSyncCall = "s.completed.Add(1)"
	const listing = "internal/store/listing_linux.go"
	for _, tc := range []sourceMutation{
		{"source escaped stage", "mutation_probe_test.go", "stage := os.Getenv(\"TCPVIEW_MUTATION_STAGE\")", "stage := \"\"", "TestMutationOverlayRecovery", "driver left source overlays in compiler storage"},
		{"orphaned active source", "mutation_probe_test.go", "if err := os.RemoveAll(dir); err != nil {", "if err := os.RemoveAll(filepath.Join(dir, \"probe\")); err != nil {", "TestMutationOverlayRecovery", "source overlay survived test cleanup"},
		{"silent stage fallback", "mutation_probe_test.go", "t.Fatalf(\"create source overlay: %v\", err)", "return t.TempDir()", "TestMutationOverlayRecovery", "missing stage accepted"},
		{"ordinary probe outside test directory", "mutation_probe_test.go", "if stage == \"\" {", "if stage == \"missing\" {", "TestMutationOverlayRecovery", "outside ordinary test directory"},
		{"cache without device", listing, "watch.Dev != parent.Dev || ", "", "TestWriterParentFields", "trusted detached name"},
		{"cache without inode", listing, " || watch.Ino != parent.Ino", "", "TestWriterParentFields", "trusted detached name"},
		{"lost permanent lookup error", listing, "Op: \"stat\", Path: file.Name(), Err: err", "Op: \"stat\", Path: file.Name(), Err: os.ErrClosed", "TestWriterStatInterruption", "stat result"},
		{"misdirected stat", listing, "return lookup(fd)", "return lookup(-1)", "TestWriterStatInterruption", "used descriptor"},
		{"active error unqualified", listing, "Op: \"stat\", Path: file.Name(), Err: err", "Op: \"invalid\", Path: file.Name(), Err: err", "TestClosedSegmentStat", "closed segment lookup"},
		{"interrupted file identity", listing, "case syscall.EINTR:\n\t\t\tcontinue", "case syscall.EINTR:\n\t\t\treturn err", "TestWriterStatInterruption", "stat result"},
		{"wrong directory device", listing, "info.Dev != expected.Dev || ", "", "TestWriterParentFields", "unverified directory accepted"},
		{"wrong directory inode", listing, " || info.Ino != expected.Ino", "", "TestWriterParentFields", "unverified directory accepted"},
		{"accept ordinary directory file", listing, "unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC", "unix.O_RDONLY | unix.O_CLOEXEC", "TestWriterDirectoryType", "wrong directory type reached inspection"},
		{"missing active file name", listing, "return &os.PathError{Op: \"fstatat\", Path: path, Err: err}", "return nil", "TestActiveArchiveReplacement", "replacement batch failed"},
		{"skip active file check", listing, "return verifyListed(fd, filepath.Base(a.cur.Name()), &held, \"verify archive segment\", a.cur.Name())", "verifyListed(fd, filepath.Base(a.cur.Name()), &held, \"verify archive segment\", a.cur.Name()); return nil", "TestActiveArchiveReplacement", "appended while detached"},
		{"leaked writer directory across exec", listing, "unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC", "unix.O_RDONLY | unix.O_DIRECTORY", "TestWriterDirectoryOpen", "invalid open"},
		{"fail interrupted writer open", listing, "case unix.EINTR:\n\t\t\tcontinue", "case unix.EINTR:\n\t\t\treturn fd, err", "TestWriterDirectoryOpen", "directory result"},
		{"accept last missing frame", "internal/ui/terminal_input_linux_test.go", "forwarded < expected", "forwarded+1 < expected", "TestTerminalInputCount", "wrong capture outcome"},
		{"lose terminal failure", "internal/ui/terminal_input_linux_test.go", "v.err = errors.Join(v.err, controller.SetReadDeadline(time.Now()))", "v.err = controller.SetReadDeadline(time.Now())", "TestTerminalInputRecovery", "missing immediate capture error"},
		{"discard terminal stop", "internal/ui/terminal_input_linux_test.go", "close(v.stopped)", "_ = v.stopped", "TestTerminalInputRecovery", "missing immediate capture error"},
		{"lose final redraw", "internal/ui/terminal_input_linux_test.go", "v.controller.SetReadDeadline(v.deadline)", "v.controller.SetReadDeadline(time.Now())", "TestTerminalInputRecovery", "lost final redraw"},
		{"abort on history error", "internal/ui/terminal_input_linux_test.go", "if errors.Is(v.err, errShortCapture) {\n\t\t\t// Publish", "if v.err != nil {\n\t\t\t// Publish", "TestTerminalInputCompletion", "premature interruption"},
		{"lose load errors", "internal/ui/terminal_input_linux_test.go", "return v.err\n}", "return nil\n}", "TestTerminalInputCompletion", "lost completed verification result"},
		{"reopened stable directory", archive, "if files, hit, err := a.cachedRetention(reuse); hit {", "if files, _, err := a.cachedRetention(reuse); false {", "TestStableRetentionOpens", "stable batch used"},
		{"forgot directory event", listing, "l.root, l.cached = nil, nil", "l.cached = nil", "TestStableRetentionRefresh", "missed neighbor"},
		{"trusted replaced parent", listing, "err != nil || watch.Dev != parent.Dev || watch.Ino != parent.Ino", "err != nil || watch == nil", "TestPinnedRetentionRecovery", "trusted detached name"},
		{"leaked scan parent", archive, "errors.Join(d.cursor.Close(), d.root.Close())", "d.cursor.Close()", "TestRetentionScanClose", "leaked parent after cursor failure"},
		{"unbound retention directory", listing, "fd := int(d.cursor.Fd())", "fd := unix.AT_FDCWD", "TestRetentionParentSwap", "wrong parent supplied retention metadata"},
		{"unbound snapshot directory", archive, "d.root.Lstat(name)", "os.Lstat(filepath.Join(d.path, name))", "TestRetentionParentSwap", "wrong parent supplied snapshot metadata"},
		{"idle directory watch", archive, "if a.cur == nil {\n\t\tnames, err =", "if false {\n\t\tnames, err =", "TestStableRetentionListing", "idle writer"},
		{"follow retention symlink", listing, "unix.AT_SYMLINK_NOFOLLOW", "0", "TestWriterRetentionMetadata", "files, want"},
		{"nested retention path", listing, "strings.IndexByte(name, '/') >= 0 || ", "", "TestRetentionBasenames", "invalid retention name"},
		{"leading zero in retention name", listing, "strings.IndexByte(name, 0) >= 0", "strings.IndexByte(name, 0) > 0", "TestRetentionBasenames/leading_zero", "invalid retention name"},
		{"stale retention size", listing, "size: info.Size", "size: 0", "TestRetentionBasenames", "retention size"},
		{"lost retention error", listing, `Path: name, Err: err`, `Path: name, Err: os.ErrNotExist`, "TestRetentionBasenames", "invalid retention name"},
		{"clean archive root", archive, "OpenCaptureRoot(a.opts.Dir)", "OpenCaptureRoot(filepath.Clean(a.opts.Dir))", "TestArchiveParentTraversal", "verify archive directory "},
		{"clean archive listing", archive, "path = archiveSegmentPath(dir, name)", "path = filepath.Join(dir, name)", "TestArchiveParentTraversal", "verify archive segment "},
		{"clean archive index", "internal/store/index.go", "archiveSegmentPath(filepath.Split(file.Name()))", "filepath.Clean(file.Name())", "TestArchiveParentTraversal", "session segment replaced"},
		{"clean active segment", archive, "archiveSegmentPath(filepath.Split(f.Name()))", "filepath.Clean(f.Name())", "TestArchiveParentTraversal", "missing active index"},
		{"detached append", archive, "if err := a.verifyWriter(); err != nil {", "if err := a.verifyWriter(); false {", "TestActiveArchiveReplacement", "appended while detached"},
		{"detached acknowledgment", archive, "errors.Join(err, a.verifyWriter())", "err", "TestArchiveReplacementDuringFlush", "detached batch acknowledged"},
		{"detached after close wait", archive, "if ownerErr := a.verifyWriter(); ownerErr != nil {", "if ownerErr := a.verifyWriter(); false {", "TestRetentionMoveWhileBlocked", "acknowledged detached batch after eviction"},
		{"unverified rotation", archive, "dir, err := a.writerRoot()\n\tif err != nil {\n\t\treturn err\n\t}\n\t// A writer", "dir, err := OpenCaptureRoot(a.opts.Dir)\n\tif err != nil {\n\t\treturn err\n\t}\n\t// A writer", "TestArchiveDirectoryIdentity", "created segment under replacement"},
		{"foreign unlink", archive, "dir.Remove(filepath.Base(file.Name()))", "os.Remove(file.Name())", "TestRetirementRootBinding", "removed the foreign entry"},
		{"stale close reservation", "internal/store/retirement.go", "delete(r.pending, result.file)", "", "TestRetirementAccounting", "first completion"},
		{"wrong close reservation", "internal/store/segment_unix.go", "closeResult{file: detached, err:", "closeResult{file: nil, err:", "TestRetirementDrain", "wrong remaining reservation"},
		{"missing close reservation", "internal/store/segment_unix.go", "r.pending[file] = size", "", "TestRetirementDrain", "wrong remaining reservation"},
		{"unbounded close count", "internal/store/segment_unix.go", "len(r.pending) < maxClosingFiles && ", "", "TestRetirementLimits/two_files", "over-budget unlink"},
		{"unbounded close bytes", "internal/store/segment_unix.go", " && size <= maxClosingBytes-r.reservedBytes()", "", "TestRetirementLimits/exact_bytes", "over-budget unlink"},
		{"unconfined inspection", "internal/capture/offline.go", "root.Stat(name)", "os.Stat(root.Name() + name)", "TestOfflineInspection", "inspection followed an escaped target"},
		{"missing export extension", exported, "!ok || !decimalDigits(number)", "!decimalDigits(number)", "TestExportBasename", "filename recognition differs"},
		{"trailing export text", exported, "len(tail) > 0 &&", "len(tail) > len(reply) &&", "TestExportBasename", "filename recognition differs"},
		{"missing export stamp", exported, "!decimalDigits(number)", "len(number) > 0 && !decimalDigits(number)", "TestExportBasename", "filename recognition differs"},
		{"late export reply", exported, "latency: time.Since(start)", "latency: renderInterval + time.Since(start)", "TestSnapshotExportTrial", "export terminal latency target missed"},
		{"long export fixture", exported, `return fmt.Sprintf("/proc/self/fd/%d", handle.Fd())`, "return dir", "TestSnapshotExportDirectory", "export filename outside"},
		{"missed export refusal", exported, "if bytes.Contains(frame, []byte(exportBusyNotice)) {", "if false {", busy, "invalid feedback accepted or lost"},
		{"credit previous export", exported, "if bytes.Contains(frame, []byte(exportBusyNotice)) {", "if !bytes.Contains(frame, marker) && bytes.Contains(frame, []byte(exportBusyNotice)) {", busy, "invalid feedback accepted or lost"},
		{"partial export refusal", exported, "if !terminalFrameEnd(frame) {", "if !terminalFrameEnd(frame) && !bytes.Contains(frame, []byte(exportBusyNotice)) {", busy, "invalid feedback accepted or lost"},
		{"truncated reader buffer", exported, "err != bufio.ErrBufferFull || len(span) != output.Size()", "err != bufio.ErrBufferFull || len(span) == output.Size()", "TestExportReplyBoundaries", "terminal response error"},
		{"incomplete cursor", exported, "if !terminalFrameEnd(frame) {", "if !terminalFrameEnd(span) {", "TestExportReplyBoundaries", "terminal response error"},
		{"different redraw", exported, "bytes.HasPrefix(pending, frame)", "len(pending) >= len(frame)", "TestDiscardRedraws", "wrong buffered redraws"},
		{"unconsumed duplicate", exported, "output.Discard(n - len(pending))", "output.Discard(0)", "TestDiscardRedraws", "wrong buffered redraws"},
		{"excess duplicate", exported, "output.Discard(n - len(pending))", "output.Discard(n)", "TestDiscardRedraws", "wrong buffered redraws"},
		{"credit stale redraw", exported, "!s.seen(name)", "true", "TestSnapshotExportRedraw", "stale export reply"},
		{"reuse terminal frame", exported, "frame = frame[:0]", "", "TestSnapshotExportRedraw", "stale export reply"},
		{"unbounded terminal frame", exported, "len(frame)+len(span) > bufio.MaxScanTokenSize", "false", busy, "invalid feedback accepted or lost"},
		{"wrong export file", exported, "f.Name() != selection.name", "f.Name() == selection.name", "TestSnapshotExportTrial", "unexpected export entry"},
		{"truncate inotify buffer", "internal/store/listing_linux.go", "l.notifications[:]", "l.notifications[:1]", "TestNotificationBatches", "retained old events"},
		{"missing export", exported, "first, stride = 5, 14", "first, stride = 5, 15", "TestSnapshotExportTrial", "wrong scheduled exports"},
		{"wrong export key", exported, `input.WriteString("e")`, `input.WriteString("L")`, "TestSnapshotExportTrial", "wrong scheduled exports"},
		{"mismatched response", exported, `" %d packet(s) to "`, `"%d packet(s) to "`, "TestSnapshotExportTrial", "accepted incorrect export count"},
		{"altered export bytes", exported, " || !bytes.Equal(data, want[i].Raw)", " || !bytes.Equal(data[:0], want[i].Raw[:0])", "TestSnapshotExportControl", "frame 1 differs"},
		{"incorrect export time", exported, "!want[i].Time.Equal(header.Timestamp)", "want[i].Time.After(header.Timestamp)", "TestSnapshotExportControl", "frame 1 differs"},
		{"incorrect wire length", exported, "header.Length != want[i].Length || ", "", "TestSnapshotExportControl", "frame 1 differs"},
		{"discard initial size", terminal, "if _, ok := msg.(tea.WindowSizeMsg); ok {\n\t\t\tstarted()", "if _, ok := msg.(tea.WindowSizeMsg); ok { started(); return nil", "TestTerminalExpiredBudget", "quit before initial resize"},
		{"leave final model for cleanup", terminal, "result = <-done", "result = terminalResult{model: Model{closed: true}}", "TestTerminalCaptureExit", "before replay closed"},
		{"omit capture shutdown", terminal, "result.model.Shutdown()\n\tresult.err", "result.err", "TestTerminalCaptureExit", "before replay closed"},
		{"skip queued export", terminal, "result.model.Shutdown()\n\tresult.err", "if !result.model.closed { result.model.Shutdown() }\n\tresult.err", "TestTerminalExportInterrupted", "terminal deadline lost the export outcome"},
		{"discard read deadline", terminal, "outputErr := errors.Join(result.err, controller.Close())", "outputErr := controller.Close()", "TestTerminalCaptureExit", "wrong terminal errors"},
		{"discard late program error", terminal, "result.err = errors.Join(outputErr, result.err)", "result.err = outputErr", "TestTerminalCaptureExit", "wrong terminal errors"},
		{"discard final drain error", terminal, "result.err = errors.Join(result.err, result.model.ShutdownError())", "", "TestTerminalCaptureExit", "wrong terminal errors"},
		{"accept nonrotational evidence", device, `requireRotational && value == "0"`, `requireRotational && value == "1"`, "TestHDDDeviceTraffic", "rotational requirement"},
		{"sample partition only", device, "device = filepath.Dir(device)", "device = filepath.Clean(device)", "TestHDDDeviceTraffic", "rotational requirement"},
		{"use physical sector size", device, "sectorBytes, bytesPerMB = 512", "sectorBytes, bytesPerMB = 4096", "TestHDDDeviceTraffic", "device report"},
		{"accept truncated counter row", device, "len(fields) < baseFields", "len(fields) < baseFields-1", "TestHDDDeviceFailure", "reported invalid counters"},
		{"accept write counter reset", device, " || after.written < trial.before.written", "", "TestHDDDeviceFailure", "reported invalid counters"},
		{"accept short soak", full, "frames != expected", "frames > expected", "TestFullArchiveLimit", "full archive limit"},
		{"allow unbuffered soak", full, " || !buffered", "", "TestFullArchiveLimit", "full archive limit"},
		{"truncate soak retention", full, "5 * minuteLimit", "minuteLimit", "TestFullArchiveLimit", "full archive limit"},
		{"skip segment sync", full, "barrier(filepath.Join(dir, entry.Name()))", "nil", "TestFullArchiveSync", "archive barriers"},
		{"skip directory sync", full, "errors.Join(failure, barrier(dir))", "failure", "TestFullArchiveSync", "archive barriers"},
		{"stop timing before sync", full, "err := syncArchive(dir, barrier)\n\treturn now().Sub(start), err", "elapsed := now().Sub(start); return elapsed,syncArchive(dir,barrier)", "TestFullArchiveSync", "archive barriers"},
		{"accept altered records", full, "!bytes.Equal(replayed.sum.Sum(nil), expected)", "bytes.Equal(replayed.sum.Sum(nil), expected)", "TestFullArchiveIdentity", "record identity"},
		{"discard raw headers", full, "return d.encoder.Encode(p)", "p.Raw = nil; return d.encoder.Encode(p)", "TestFullArchiveIdentity", "record identity"},
		{"allow expired prefix", full, "err == nil && count != total", "err == nil && count > total", "TestFullArchiveSequence", "full sequence"},
		{"allow missing first sample", "internal/ui/history_check_linux_test.go", "len(expired) != 1 || !bytes.Equal(expired[0].Raw, first.Raw)", "len(expired) > 1 || len(expired) == 1 && !bytes.Equal(expired[0].Raw, first.Raw)", "TestFullArchiveFirst", "first sample"},
		{"accept truncated traffic", file, "size != expected", "size > expected", "TestTrafficSize", "traffic size"},
		{"accept excessive traffic", file, "size != expected", "size < expected", "TestTrafficSize", "traffic size"},
		{"lost write total", file, "s.writeNanos.Add", "s.writeNanos.Store", "TestSyncTiming", "wrong timing totals"},
		{"lost sync total", file, "s.syncNanos.Add", "s.syncNanos.Store", "TestSyncTiming", "wrong timing totals"},
		{"omit failed barriers", file, "s.syncNanos.Add(int64(now().Sub(started)))", "if err == nil { s.syncNanos.Add(int64(now().Sub(started))) }", "TestSyncTraffic", "wrong failed call timings"},
		{"ignore cancellation", file, "file syncTarget, events <-chan struct{}, block []byte) error {", "file syncTarget, events <-chan struct{}, block []byte) error { ctx = context.WithoutCancel(ctx)", "TestSyncDeadline", "late writes"},
		{"wait forever for milestone", file, "case <-ctx.Done():\n\t\t\treturn ctx.Err()", "case <-context.Background().Done(): return ctx.Err()", "TestSyncDeadlineIdle", "idle worker did not stop"},
		{"start late sync", file, check + barrier, barrier, "TestSyncDeadlineInFlight", "late barrier credit"},
		{"credit late sync", file, check + completedSyncCall, completedSyncCall, "TestSyncDeadlineInFlight", "late barrier credit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			verifySourceMutation(t, tc)
		})
	}
}
