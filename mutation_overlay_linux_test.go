package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const (
	overlayMode     = "TCPVIEW_OVERLAY_TEST"
	abortOverlay    = "abort"
	finishOverlay   = "finish"
	missingOverlay  = "missing"
	ordinaryOverlay = "ordinary"
	overlayFailure  = 23
)

// runOverlayChild mimics a driver that may exit before any test cleanup runs.
func runOverlayChild(t *testing.T, mode string) {
	t.Helper()
	var dirs []string
	t.Cleanup(func() {
		for _, dir := range dirs {
			if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("source overlay survived test cleanup: %s, %v", dir, err)
			}
		}
	})
	for range 2 {
		dir := mutationOverlayDir(t)
		dirs = append(dirs, dir)
		if err := os.Mkdir(filepath.Join(dir, "probe"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if mode == abortOverlay {
		os.Exit(overlayFailure)
	}
	if mode == missingOverlay {
		t.Fatal("unexpected fallback to compiler storage")
	}
	for _, dir := range dirs {
		if mode == ordinaryOverlay {
			if filepath.Dir(filepath.Dir(dir)) != os.TempDir() {
				t.Fatalf("outside ordinary test directory: %s", dir)
			}
		} else if filepath.Dir(dir) != os.Getenv("TCPVIEW_MUTATION_STAGE") || filepath.Dir(dir) == os.TempDir() {
			t.Fatalf("source overlay outside stage: %s", dir)
		}
	}
}

// TestMutationOverlayRecovery verifies the outer stage reclaims even an abruptly terminated driver.
func TestMutationOverlayRecovery(t *testing.T) {
	t.Parallel()
	if mode := os.Getenv(overlayMode); mode != "" {
		runOverlayChild(t, mode)
		return
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	parent, build := t.TempDir(), t.TempDir()
	const sibling = "unrelated"
	if err := os.Mkdir(filepath.Join(parent, sibling), 0700); err != nil {
		t.Fatal(err)
	}
	mode := finishOverlay
	check := func(t *testing.T) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "sh", "scripts/mutation-test.sh", "--stage", "env")
		cmd.Args = append(cmd.Args, "TMPDIR="+build)
		switch mode {
		case ordinaryOverlay:
			cmd.Args = append(cmd.Args, "TCPVIEW_MUTATION_STAGE=")
		case missingOverlay:
			cmd.Args = append(cmd.Args, "TCPVIEW_MUTATION_STAGE="+filepath.Join(parent, "missing"))
		}
		cmd.Args = append(cmd.Args, binary, "-test.v", "-test.run=^TestMutationOverlayRecovery$")
		cmd.Env = append(os.Environ(), "TMPDIR="+parent, overlayMode+"="+mode)
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		switch mode {
		case abortOverlay:
			if !errors.As(err, &exit) || exit.ExitCode() != overlayFailure {
				t.Fatalf("lost driver exit: %v: %s", err, out)
			}
		case missingOverlay:
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "create source overlay:") {
				t.Fatalf("missing stage accepted: %v: %s", err, out)
			}
		default:
			if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" (") {
				t.Fatalf("driver failed after recovery: %v: %s", err, out)
			}
		}
		if entries, err := os.ReadDir(build); err != nil || len(entries) != 0 {
			t.Fatalf("driver left source overlays in compiler storage: %v, %v", entries, err)
		}
		if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 || entries[0].Name() != sibling || !entries[0].IsDir() {
			t.Fatalf("driver changed unrelated storage or leaked its stage: %v, %v", entries, err)
		}
	}
	run := chaos.Builder{Name: "interrupted source driver",
		Faults: []chaos.Fault{{Inject: func() { mode = abortOverlay }, Remediate: func() { mode = finishOverlay }}},
		During: []func(*testing.T){check}, After: []func(*testing.T){check},
	}.Build()
	run(t)
	mode = missingOverlay
	check(t)
	mode = ordinaryOverlay
	check(t)
}
