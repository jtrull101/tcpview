//go:build mutation || windows

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sourceMutation describes one source edit and the precise test failure it must trigger.
type sourceMutation struct{ name, file, before, after, test, want string }

// verifySourceMutation uses an isolated Go overlay to test an edit without modifying the checkout.
func verifySourceMutation(t *testing.T, tc sourceMutation) {
	t.Helper()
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
}
