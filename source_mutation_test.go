//go:build mutation || windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// verifySourceMutation uses an isolated Go overlay to test an edit without modifying the checkout.
func verifySourceMutation(t *testing.T, tc sourceMutation) {
	t.Helper()
	dir := mutationOverlayDir(t)
	const sourceName, configName = "mutant.go", "overlay.json"
	cmd, err := tc.command(t.Context(), filepath.Join(dir, configName))
	if err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs(tc.file)
	if err != nil {
		t.Fatal(err)
	}
	project, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, project.Close)
	data, err := project.ReadFile(tc.file)
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := tc.replacement(string(data))
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, files.Close)
	if err := files.WriteFile(sourceName, []byte(replacement), 0600); err != nil {
		t.Fatal(err)
	}
	// Go overlays require the absolute source path as a dynamic JSON key.
	overlay, err := json.Marshal(struct{ Replace map[string]string }{map[string]string{path: filepath.Join(dir, sourceName)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := files.WriteFile(configName, overlay, 0600); err != nil {
		t.Fatal(err)
	}
	output, err := cmd.CombinedOutput()
	if cause := t.Context().Err(); cause != nil {
		t.Fatal(cause)
	}
	if !tc.detected(output, err) {
		t.Fatalf("mutation did not trigger expected assertion: %v %s", err, output)
	}
}
