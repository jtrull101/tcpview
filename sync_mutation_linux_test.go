//go:build mutation

package main

import "testing"

// TestSyncDeadlineMutations checks the benchmark worker because Gremlins only edits production files.
func TestSyncDeadlineMutations(t *testing.T) {
	t.Parallel()
	const file = "internal/ui/sync_traffic_linux_test.go"
	const check = "if err := ctx.Err(); err != nil {\n\t\t\treturn err\n\t\t}\n\t\t"
	const barrier = "if err := file.Sync();"
	const credit = "s.completed.Add(1)"
	for _, tc := range []sourceMutation{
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
