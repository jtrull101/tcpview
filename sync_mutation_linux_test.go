//go:build mutation

package main

import "testing"

// TestSyncDeadlineMutations checks the benchmark worker because Gremlins only edits production files.
func TestSyncDeadlineMutations(t *testing.T) {
	t.Parallel()
	const full = "internal/ui/full_archive_linux_test.go"
	const device = "internal/ui/hdd_device_linux_test.go"
	const file = "internal/ui/sync_traffic_linux_test.go"
	const check = "if err := ctx.Err(); err != nil {\n\t\t\treturn err\n\t\t}\n\t\t"
	const barrier = "started = now()\n\t\terr = file.Sync()"
	const credit = "s.completed.Add(1)"
	for _, tc := range []sourceMutation{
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
		{"credit late sync", file, check + credit, credit, "TestSyncDeadlineInFlight", "late barrier credit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			verifySourceMutation(t, tc)
		})
	}
}
