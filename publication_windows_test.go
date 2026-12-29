package main

import "testing"

// TestWindowsPublicationMutations checks native operations that Linux mutation runs cannot execute.
func TestWindowsPublicationMutations(t *testing.T) {
	t.Parallel()
	const adapter = "internal/export/publish_windows.go"
	for _, tc := range []sourceMutation{
		{"wrap clean directory close", adapter, "finishRename(err, dir.Close())", "errors.Join(err, dir.Close())", "TestExportWindowsFallback", "clean native rejection lost its fallback signal"},
		{"wrap clean file close", adapter, "finishRename(err, windows.CloseHandle(file))", "errors.Join(err, windows.CloseHandle(file))", "TestExportWindowsFallback", "clean native rejection lost its fallback signal"},
		{"reopen stale directory", adapter, `root.Open(".")`, "os.Open(root.Name())", "TestExportReusedDirectory", "retired directory accepted"},
		{"allow destination replacement", adapter, "renameInformation{directory: parent}", "renameInformation{directory: parent, replaceIfExists: 1}", "TestExportPublication", "publication error"},
		{"truncate Unicode destination", adapter, "uint32(name.Length)", "uint32(name.Length)-2", "TestExportWindowsRename", "capture:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			verifySourceMutation(t, tc)
		})
	}
}
