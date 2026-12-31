package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// A package run has one read-only native executable. Each invocation still has its own process and fixtures.
var nativeCLI = newCLIArtifact(compileCLI)

// cliArtifact publishes just the build result to tests. Only the suite owner may clean it up after all calls.
type cliArtifact struct {
	path  func(context.Context) (string, error)
	close func() error
}

// newCLIArtifact defers compilation until a test needs the executable, including failures in the shared result.
func newCLIArtifact(compile func(context.Context, string) error) cliArtifact {
	var once sync.Once
	var dir, path string
	var err error
	return cliArtifact{
		path: func(ctx context.Context) (string, error) {
			once.Do(func() {
				work, createErr := os.MkdirTemp("", "tcpview-cli-")
				if createErr != nil {
					err = createErr
					return
				}
				dir = work
				output := filepath.Join(dir, "tcpview.exe")
				if err = compile(ctx, output); err == nil {
					path = output
				}
			})
			return path, err
		},
		close: func() error {
			if dir == "" {
				return nil
			}
			return os.RemoveAll(dir)
		},
	}
}

// resolve accepts a staged executable without compiling or taking ownership of it.
func (a cliArtifact) resolve(ctx context.Context, staged string) (string, error) {
	if staged != "" {
		return testsupport.StagedPath(staged)
	}
	return a.path(ctx)
}

// compileCLI supplies a private output filename as a literal argument to the Go tool.
func compileCLI(ctx context.Context, output string) error {
	cmd := exec.CommandContext(ctx, "go", "build", "-o")
	cmd.Args = append(cmd.Args, output, ".")
	if diagnostic, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build CLI: %w\n%s", err, diagnostic)
	}
	return nil
}

// TestMain keeps the private executable alive through the last parallel subtest.
func TestMain(m *testing.M) {
	code := m.Run()
	if err := nativeCLI.close(); err != nil {
		fmt.Fprintln(os.Stderr, "remove CLI fixture:", err)
		code = 1
	}
	os.Exit(code)
}

// TestSummaryCLIArtifact requires an immutable executable across independent process checks.
func TestSummaryCLIArtifact(t *testing.T) {
	t.Parallel()
	first := buildSummaryCLI(t)
	info, err := os.Stat(first)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("invalid summary executable: %v", err)
	}
	for _, name := range []string{"diagnostics", "summary"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := buildSummaryCLI(t)
			actual, err := os.Stat(path)
			if err != nil || path != first || !os.SameFile(actual, info) {
				t.Fatalf("test process rebuilt its executable: %q, want %q: %v", path, first, err)
			}
		})
	}
}

// TestCLIArtifactRecovery keeps partially written binaries private and removes them before a new suite.
func TestCLIArtifactRecovery(t *testing.T) {
	t.Parallel()
	const callers = 32
	for _, tc := range []struct {
		name    string
		failure error
	}{
		{"compiler stopped", context.Canceled},
		{"partial output", io.ErrShortWrite},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var fault error
			verify := func(t *testing.T) {
				t.Helper()
				var builds atomic.Int32
				var output string
				fixture := newCLIArtifact(func(_ context.Context, path string) error {
					builds.Add(1)
					output = path
					if err := os.WriteFile(path, []byte("test build"), 0600); err != nil {
						return err
					}
					return fault
				})
				var wg sync.WaitGroup
				for range callers {
					wg.Go(func() {
						path, err := fixture.path(t.Context())
						if !errors.Is(err, fault) || (fault != nil && path != "") || (fault == nil && path == "") {
							t.Errorf("unexpected build result %q, %v, want error %v", path, err, fault)
						}
					})
				}
				wg.Wait()
				if builds.Load() != 1 {
					t.Errorf("got %d builds for %d callers", builds.Load(), callers)
				}
				if _, err := os.Stat(output); err != nil {
					t.Errorf("missing compiler fixture: %v", err)
				}
				if err := fixture.close(); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Dir(output)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("retained private build directory: %v", err)
				}
			}
			scenario := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { fault = tc.failure },
					Remediate: func() { fault = nil },
				}},
				During: []func(*testing.T){verify},
				After:  []func(*testing.T){verify},
			}.Build()
			scenario(t)
		})
	}
}

// TestCLIArtifactStaged leaves caller-owned executables outside build and cleanup.
func TestCLIArtifactStaged(t *testing.T) {
	t.Parallel()
	fixture := newCLIArtifact(func(context.Context, string) error {
		t.Error("unexpected native build for staged executable")
		return os.ErrInvalid
	})
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "staged build")
	if err := os.WriteFile(want, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := fixture.resolve(t.Context(), want)
	if err != nil || path != want {
		t.Errorf("selected %q instead of staged artifact %q: %v", path, want, err)
	}
	if err := fixture.close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("lost staged file: %v", err)
	}
}

// TestCLIArtifactCanceled verifies cancellation reaches the actual compiler command.
func TestCLIArtifactCanceled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	path := filepath.Join(t.TempDir(), "canceled.exe")
	if err := compileCLI(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("missing compiler cancellation: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected canceled build output: %v", err)
	}
}
