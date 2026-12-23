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
		"performance-soak-defaults", "performance-soak-defaults-buffered", "performance-soak-compact",
		"performance-soak-recent", "performance-soak-recent-compact", "performance-soak-dedicated",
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

// TestWorkspaceSoak checks that queue selection leaves the workload and error handling intact.
func TestWorkspaceSoak(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		target            string
		buffered, compact bool
	}{
		{"performance-soak-defaults", false, false},
		{"performance-soak-defaults-buffered", true, false},
		{"performance-soak-compact", true, true},
		{"performance-soak-recent", true, false}, {"performance-soak-recent-compact", true, true},
	} {
		t.Run(tc.target, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), "make", "-n", tc.target)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, output)
			}
			recipe := strings.Join(strings.Fields(string(output)), " ")
			for _, part := range []string{"for trial in SharedJSONL SharedBinary;", "-tags=loopback,performance,sustained,soak ", `-run "^Test${trial}TargetRate$"`, "|| result=1;", "exit $result"} {
				if !strings.Contains(recipe, part) {
					t.Fatalf("missing %q in %s", part, recipe)
				}
			}
			for _, part := range []string{"systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0", "-quarter-gib-retention"} {
				if strings.Contains(recipe, part) != tc.compact {
					t.Fatalf("wrong compact settings in %s", recipe)
				}
			}
			if strings.Contains(recipe, "-shared-recent") != strings.HasPrefix(tc.target, "performance-soak-recent") {
				t.Fatalf("wrong snapshot mode in %s", recipe)
			}
			if strings.Contains(recipe, "-args -buffered-archive-queue") != tc.buffered || strings.Contains(recipe, "-large-archive-queue") {
				t.Fatalf("wrong queue in %s", recipe)
			}
		})
	}
}

// TestWorkspaceDedicated keeps the dedicated HDD control at full duration and retention.
func TestWorkspaceDedicated(t *testing.T) {
	t.Parallel()
	output, err := exec.CommandContext(t.Context(), "make", "-n", "performance-soak-dedicated").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	recipe := strings.Join(strings.Fields(string(output)), " ")
	for _, part := range []string{"-count=1 -tags=loopback,performance,sustained,soak ", "systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0", "scripts/loopback-test.sh", `-run '^TestDedicatedBinaryTargetRate$' -args -buffered-archive-queue`} {
		if !strings.Contains(recipe, part) {
			t.Fatalf("missing %q in %s", part, recipe)
		}
	}
}

// TestWorkspaceMutations checks fixture placement and the sustained workload.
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
	const dedicated = "performance-soak-dedicated requires Linux\" >&2; exit 1; }\n\tgo test -v -count=1 -tags=loopback,performance,sustained"
	const fixture = "^TestWorkspaceFixtures$/^test-ssh-replay$"
	const compact = "^TestWorkspaceSoak$/^performance-soak-compact$"
	const soak = "^TestWorkspaceSoak$/^performance-soak-defaults-buffered$"
	for _, tc := range []struct{ name, before, after, want, run string }{
		{"dedicated duration", dedicated + ",soak", dedicated, "missing", "^TestWorkspaceDedicated$"},
		{"dedicated workload", "TestDedicatedBinaryTargetRate", "TestSharedBinaryTargetRate", "missing", "^TestWorkspaceDedicated$"},
		{"dedicated queue", "TestDedicatedBinaryTargetRate$$' -args -buffered-archive-queue", "TestDedicatedBinaryTargetRate$$'", "missing", "^TestWorkspaceDedicated$"},
		{"snapshot mode", "-buffered-archive-queue -shared-recent", "-buffered-archive-queue", "wrong snapshot mode", "^TestWorkspaceSoak$/^performance-soak-recent$"},
		{"bounded temp", "TMPDIR=/var/tmp", "TMPDIR=/tmp", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"compiler in workspace", "go test -exec", "TMPDIR=$(CURDIR)/internal go test -exec", "compiler must use caller", fixture},
		{"fixtures on system disk", "TMPDIR=$(CURDIR)/internal", "TMPDIR=/tmp", "test must use workspace", fixture},
		{"short duration", "performance-soak-defaults-buffered: duration_tags := ,soak", "performance-soak-defaults-buffered: duration_tags :=", "missing", soak},
		{"memory cap", "MemoryMax=4G", "MemoryMax=8G", "wrong compact settings", compact},
		{"swap", "MemorySwapMax=0", "MemorySwapMax=1G", "wrong compact settings", compact},
		{"retention", "-quarter-gib-retention", "-other-retention", "wrong compact settings", compact},
		{"wrong queue", "performance-soak-defaults-buffered: shared_args := -args -buffered-archive-queue", "performance-soak-defaults-buffered: shared_args :=", "wrong queue", soak},
		{"one format", "for trial in SharedJSONL SharedBinary;", "for trial in SharedJSONL;", "missing", soak},
		{"lost failure", "$(shared_args) || result=1", "$(shared_args) || result=0", "missing", soak},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			mutant := strings.Replace(string(source), tc.before, tc.after, 1)
			if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mutant), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), binary, "-test.run="+tc.run)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.want) {
				t.Fatalf("expected %q: %v %s", tc.want, err, out)
			}
		})
	}
}

// TestWorkspaceFuzz keeps the encoder in the same smoke suite locally and on Linux CI.
func TestWorkspaceFuzz(t *testing.T) {
	t.Parallel()
	workflow, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(workflow), "\n      - name: Fuzz smoke tests\n        run: make fuzz\n") {
		t.Error("CI must use the shared fuzz suite")
	}
	cmd := exec.CommandContext(t.Context(), "make", "-n", "fuzz")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	const encoder = "go test ./internal/store/... -run=^$ -fuzz=FuzzArchiveEncoder -fuzztime=10s -fuzzminimizetime=0"
	if !strings.Contains("\n"+string(output), "\n"+encoder+"\n") {
		t.Error("missing archive encoder fuzz smoke test")
	}
}

// TestWorkspaceBoundedMutation requires identical mutation commands inside the Linux resource limits.
func TestWorkspaceBoundedMutation(t *testing.T) {
	t.Parallel()
	recipe := func(target string) string {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "make", "-n", target, "MUTATION_BASE=HEAD").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	const prefix = "systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 env TMPDIR=/var/tmp "
	regular, bounded := recipe("mutation"), recipe("mutation-bounded")
	if strings.Count(bounded, prefix) != 3 || strings.ReplaceAll(bounded, prefix, "") != regular {
		t.Fatalf("missing mutation limits or changed recipe: %s", bounded)
	}
}
