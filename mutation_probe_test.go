package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// sourceMutation describes one source edit and the precise test failure it must trigger.
type sourceMutation struct{ name, file, before, after, test, want string }

// replacement requires exactly one source site and identifies the probe on failure.
func (tc sourceMutation) replacement(source string) (string, error) {
	if tc.before == "" || tc.before == tc.after || strings.Count(source, tc.before) != 1 {
		return "", fmt.Errorf("%s: expected one changed source site in %s", tc.name, tc.file)
	}
	return strings.Replace(source, tc.before, tc.after, 1), nil
}

// command confines each probe to one source package and one exact test path.
func (tc sourceMutation) command(ctx context.Context, config string) (*exec.Cmd, error) {
	if !filepath.IsLocal(tc.file) || filepath.Ext(tc.file) != ".go" || strings.Contains(tc.file, "...") || !strings.HasPrefix(tc.test, "Test") {
		return nil, os.ErrInvalid
	}
	for part := range strings.SplitSeq(tc.test, "/") {
		if !token.IsIdentifier(part) {
			return nil, os.ErrInvalid
		}
	}
	// Go matches each slash-delimited component against a separate expression.
	selector := "^" + strings.ReplaceAll(tc.test, "/", "$/^") + "$"
	pkg := "./" + filepath.ToSlash(filepath.Dir(tc.file))
	// Limit compiler backend work for the two simultaneous builds. Test parallelism is unchanged.
	const compilerWorkers = "-gcflags=-c=4"
	cmd := exec.CommandContext(ctx, "go", "test", compilerWorkers, "-overlay")
	cmd.Args = append(cmd.Args, config, "-run", selector, pkg)
	return cmd, nil
}

// detected requires a real failure header for the selected test and its expected diagnostic.
func (tc sourceMutation) detected(output []byte, err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || tc.want == "" || !bytes.Contains(output, []byte(tc.want)) {
		return false
	}
	marker := []byte("--- FAIL: " + tc.test + " (")
	for line := range bytes.Lines(output) {
		if bytes.HasPrefix(bytes.TrimSpace(line), marker) {
			return true
		}
	}
	return false
}

// TestMutationCommand checks literal arguments and both ends of every test and subtest selector.
func TestMutationCommand(t *testing.T) {
	t.Parallel()
	config := filepath.Join(t.TempDir(), "probe in a directory with spaces.json")
	for _, tc := range []struct {
		name, file, test, run, pkg string
	}{
		{"root", "main.go", "TestProbe", "^TestProbe$", "./."},
		{"nested", "internal/store/retirement.go", "TestRetirementLimits/two_files", "^TestRetirementLimits$/^two_files$", "./internal/store"},
		{"parent traversal", "../other.go", "TestProbe", "", ""},
		{"package wildcard", "internal/.../other.go", "TestProbe", "", ""},
		{"selector wildcard", "main.go", "TestProbe.*", "", ""},
		{"empty subtest", "main.go", "TestProbe/", "", ""},
		{"benchmark only", "main.go", "BenchmarkProbe", "", ""},
		{"other command", "Makefile", "TestProbe", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			probe := sourceMutation{file: tc.file, test: tc.test, want: "failed assertion"}
			cmd, err := probe.command(t.Context(), config)
			if tc.run == "" {
				if !errors.Is(err, os.ErrInvalid) || cmd != nil {
					t.Fatalf("accepted invalid target: %v", err)
				}
				return
			}
			want := []string{"go", "test", "-gcflags=-c=4", "-overlay", config, "-run", tc.run, tc.pkg}
			if err != nil || cmd == nil || !slices.Equal(cmd.Args, want) {
				t.Fatalf("wrong mutation invocation: %v, %v", cmd, err)
			}
		})
	}
}

// TestMutationEvidence rejects similar names, printed examples and unrelated failures.
func TestMutationEvidence(t *testing.T) {
	t.Parallel()
	probe := sourceMutation{test: "TestProbe/check", want: "unexpected row"}
	const evidence = "    --- FAIL: TestProbe/check (0.01s)\n        probe_test.go:10: unexpected row\n"
	failed := errors.New("exit status 1")
	if (sourceMutation{test: probe.test}).detected([]byte(evidence), failed) {
		t.Error("accepted an empty diagnostic")
	}
	for _, tc := range []struct {
		name, output string
		err          error
		want         bool
	}{
		{"nested test", evidence, failed, true},
		{"different suffix", strings.Replace(evidence, "check", "checkExtra", 1), failed, false},
		{"message only", "unexpected row", failed, false},
		{"header only", strings.Replace(evidence, "unexpected row", "another error", 1), failed, false},
		{"unrelated test output", "probe_test.go:2: " + evidence, failed, false},
		{"successful child", evidence, nil, false},
		{"canceled child", evidence, context.Canceled, false},
		{"expired child", evidence, context.DeadlineExceeded, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := probe.detected([]byte(tc.output), tc.err); got != tc.want {
				t.Fatalf("wrong mutation verdict %t", got)
			}
		})
	}
}

// TestMutationCancellation blocks an interrupted compiler and proves a new child can run.
func TestMutationCancellation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const name = "empty overlay.json"
	config := filepath.Join(dir, name)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	if err := root.WriteFile(name, []byte(`{"Replace":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	probe := sourceMutation{file: "internal/testsupport/cleanup.go", test: "TestCleanup", want: "calls"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run := func(t *testing.T) ([]byte, error) {
		t.Helper()
		cmd, err := probe.command(ctx, config)
		if err != nil {
			t.Fatal(err)
		}
		return cmd.CombinedOutput()
	}
	check := chaos.Builder{
		Name:   "canceled mutation",
		Faults: []chaos.Fault{{Inject: cancel, Remediate: func() { ctx = t.Context() }}},
		During: []func(*testing.T){func(t *testing.T) {
			if _, err := run(t); !errors.Is(err, context.Canceled) {
				t.Fatalf("lost compiler cancellation: %v", err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if out, err := run(t); err != nil || strings.Contains(string(out), "no tests to run") {
				t.Fatalf("fresh probe: %v %s", err, out)
			}
		}},
	}.Build()
	check(t)
}

// TestMutationReplacement permits a single deletion or substitution and rejects ambiguous edits.
func TestMutationReplacement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, input, after, want string }{
		{"delete", "return draft", "", "return "},
		{"replace", "return draft", "final", "return final"},
		{"no change", "return draft", "draft", ""},
		{"missing", "return final", "drafted", ""},
		{"ambiguous", "draft or draft", "final", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			probe := sourceMutation{name: tc.name, file: "sample.go", before: "draft", after: tc.after}
			got, err := probe.replacement(tc.input)
			if tc.want == "" {
				if err == nil || got != "" || !strings.Contains(err.Error(), tc.name) || !strings.Contains(err.Error(), probe.file) {
					t.Fatalf("invalid mutation or wrong diagnostic: %q, %v", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("wrong mutation: %q, %v", got, err)
			}
		})
	}
}

// mutationOverlayDir keeps source edits under the outer wrapper if the driver exits before Go cleanup.
func mutationOverlayDir(t *testing.T) string {
	t.Helper()
	stage := os.Getenv("TCPVIEW_MUTATION_STAGE")
	if stage == "" {
		return t.TempDir()
	}
	dir, err := os.MkdirTemp(stage, "tcpview-probe.")
	if err != nil {
		t.Fatalf("create source overlay: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("remove source overlay: %v", err)
		}
	})
	return dir
}
