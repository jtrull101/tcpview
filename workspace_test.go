//go:build linux || darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorkspaceFixtures requires capture data on the workspace disk without compiling into the source tree.
func TestWorkspaceFixtures(t *testing.T) {
	t.Parallel()
	for _, target := range []string{
		"performance", "profile-performance", "performance-rate", "performance-binary",
		"performance-terminal", "performance-detail", "performance-detail-binary",
		"performance-default", "performance-loopback", "performance-sustained",
		"performance-history", "test-ssh-replay", "test-ssh-live",
	} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			root, err := filepath.Abs("internal")
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), "make", "-n", target)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, output)
			}
			before, args, ok := strings.Cut(string(output), "go test ")
			if !ok || strings.Contains(before, "TMPDIR=") {
				t.Fatalf("compiler must use caller temporary directory: %s", output)
			}
			_, command, ok := strings.Cut(args, "-exec ")
			if !ok || !strings.Contains(command, "TMPDIR="+root) {
				t.Fatalf("test must use workspace storage: %s", output)
			}
		})
	}
}

// TestWorkspaceMutations checks both sides of the compiler and fixture directory boundary.
func TestWorkspaceMutations(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, before, after, want string }{
		{"compiler in workspace", "go test -exec", "TMPDIR=$(CURDIR)/internal go test -exec", "compiler must use caller"},
		{"fixtures on system disk", "TMPDIR=$(CURDIR)/internal", "TMPDIR=/tmp", "test must use workspace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			mutant := strings.Replace(string(source), tc.before, tc.after, 1)
			if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mutant), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestWorkspaceFixtures$/^test-ssh-replay$")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.want) {
				t.Fatalf("expected %q: %v %s", tc.want, err, out)
			}
		})
	}
}
