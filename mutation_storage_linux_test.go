package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const mutationBuildRoot = "TCPVIEW_MUTATION_BUILD"

// TestWorkspaceMutationStorage checks actual compiler and fixture paths under the bounded coverage settings.
func TestWorkspaceMutationStorage(t *testing.T) {
	t.Parallel()
	if build := os.Getenv(mutationBuildRoot); build != "" {
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		if rel, err := filepath.Rel(build, binary); err != nil || !filepath.IsLocal(rel) {
			t.Fatalf("compiler wrote %s outside %s", binary, build)
		}
		root := filepath.Dir(filepath.Dir(t.TempDir()))
		if filepath.Dir(root) != "/tmp" || !strings.HasPrefix(filepath.Base(root), "tcpview-mutation.") ||
			root != os.TempDir() || os.Getenv("GOTMPDIR") != "" {
			t.Fatalf("fixture used %s instead of a private system test directory", root)
		}
		return
	}

	cmd := mutationStorageProbe(t, t.TempDir(), t.Name())
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: TestWorkspaceMutationStorage (") {
		t.Fatalf("bounded storage: %v: %s", err, out)
	}
}

// mutationStorageProbe runs a real nested Go test using the bounded coverage environment.
func mutationStorageProbe(t *testing.T, build, name string) *exec.Cmd {
	t.Helper()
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
	const test = ` go test -v -count=1 -run "$1" mutation_storage_linux_test.go`
	settings = strings.ReplaceAll(settings, "/var/tmp", `"$`+mutationBuildRoot+`"`)
	cmd := exec.CommandContext(t.Context(), "sh", "-ec", "env "+settings+test, "mutation-probe", "^"+name+"$")
	cmd.Env = append(os.Environ(), mutationBuildRoot+"="+build)
	return cmd
}

// TestWorkspaceMutationCleanup checks that even an abrupt exit cannot charge the next test for abandoned fixtures.
func TestWorkspaceMutationCleanup(t *testing.T) {
	t.Parallel()
	const (
		state     = "TCPVIEW_MUTATION_CHILD"
		aborted   = "abort"
		completed = "complete"
		marker    = "unclaimed fixture "
		failCode  = 23
	)
	if mode := os.Getenv(state); mode != "" && os.Getenv(mutationBuildRoot) != "" {
		// Deliberately bypass testing.T cleanup, as a panicking sibling can.
		orphan, err := os.MkdirTemp("", "tcpview-unclaimed-")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println(marker + orphan)
		if mode == aborted {
			os.Exit(failCode)
		}
		return
	}
	build := t.TempDir()
	mode := completed
	check := func(t *testing.T) {
		t.Helper()
		cmd := mutationStorageProbe(t, build, t.Name())
		cmd.Env = append(cmd.Env, state+"="+mode)
		out, err := cmd.CombinedOutput()
		if mode == aborted {
			var exit *exec.ExitError
			// The go command translates a nonzero test result to its own status 1.
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "FAIL\tcommand-line-arguments") {
				t.Fatalf("lost child failure: %v: %s", err, out)
			}
		} else if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" (") {
			t.Fatalf("mutation child did not recover: %v: %s", err, out)
		}
		_, tail, ok := strings.Cut(string(out), marker)
		orphan, _, _ := strings.Cut(tail, "\n")
		private := filepath.Dir(orphan)
		if !ok || filepath.Dir(private) != "/tmp" || !strings.HasPrefix(filepath.Base(private), "tcpview-mutation.") ||
			!strings.HasPrefix(filepath.Base(orphan), "tcpview-unclaimed-") {
			t.Fatalf("missing fixture location: %s", out)
		}
		if _, err := os.Lstat(private); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("mutation fixture outlived %s child: %s: %v", mode, private, err)
		}
	}
	run := chaos.Builder{Name: "aborted test binary",
		Faults: []chaos.Fault{{Inject: func() { mode = aborted }, Remediate: func() { mode = completed }}},
		During: []func(*testing.T){check}, After: []func(*testing.T){check},
	}.Build()
	run(t)
}
