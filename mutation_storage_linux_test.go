package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorkspaceMutationStorage checks actual compiler and fixture paths under the bounded coverage settings.
func TestWorkspaceMutationStorage(t *testing.T) {
	t.Parallel()
	const probe = "TCPVIEW_MUTATION_BUILD"
	if build := os.Getenv(probe); build != "" {
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		if rel, err := filepath.Rel(build, binary); err != nil || !filepath.IsLocal(rel) {
			t.Fatalf("compiler wrote %s outside %s", binary, build)
		}
		if root := filepath.Dir(filepath.Dir(t.TempDir())); root != "/tmp" {
			t.Fatalf("fixture used %s instead of the system test directory", root)
		}
		return
	}

	out, err := exec.CommandContext(t.Context(), "make", "-n", "mutation-bounded").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// Run the same nested go test as the coverage collector without requiring a user systemd session.
	recipe, _, ok := strings.Cut(string(out), " go run ")
	line := recipe[strings.LastIndexByte(recipe, '\n')+1:]
	_, settings, found := strings.Cut(line, " env ")
	if !ok || !found {
		t.Fatalf("missing coverage environment in %s", out)
	}
	const test = " go test -v -count=1 -run '^TestWorkspaceMutationStorage$' mutation_storage_linux_test.go"
	settings = strings.ReplaceAll(settings, "/var/tmp", `"$`+probe+`"`)
	cmd := exec.CommandContext(t.Context(), "sh", "-ec", "env "+settings+test)
	cmd.Env = append(os.Environ(), probe+"="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: TestWorkspaceMutationStorage (") {
		t.Fatalf("bounded storage: %v: %s", err, out)
	}
}
