//go:build linux || darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const ciWorkflow = ".github/workflows/ci.yml"

// TestWorkspaceFreshCI requires uncached native tests and the full Linux stall simulation.
func TestWorkspaceFreshCI(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(ciWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	header, jobs, ok := strings.Cut(string(data), "\njobs:\n")
	if !ok || !strings.Contains(header, "\nenv:\n  GOFLAGS: -count=1\n") || strings.Contains(jobs, "GOFLAGS:") {
		t.Fatal("missing or overridden CI test count")
	}
	_, tests, found := strings.Cut(jobs, "\n  test:\n")
	linux, _, _ := strings.Cut(tests, "\n  test-macos:\n")
	if !found || !strings.Contains(linux, "\n        run: make performance-stall\n") {
		t.Fatal("missing archive stall checks in Linux CI")
	}
}

// TestWorkspaceFixtures requires capture data on the workspace disk without compiling into the source tree.
func TestWorkspaceFixtures(t *testing.T) {
	t.Parallel()
	for _, target := range []string{
		"performance", "profile-performance", "performance-rate", "performance-binary",
		"performance-rewind", "performance-rewind-export", "performance-rewind-filter", "performance-rewind-memory",
		"performance-hdd-full", "performance-hdd-export", "performance-export-load", "performance-offline-hdd",
		"performance-terminal", "performance-detail", "performance-detail-binary",
		"performance-stall-reopen", "performance-stall-live",
		"performance-default", "performance-loopback", "performance-sustained",
		"performance-soak-defaults", "performance-soak-defaults-buffered", "performance-soak-compact",
		"performance-soak-recent", "performance-soak-recent-compact", "performance-soak-dedicated",
		"performance-offline-clock", "performance-offline-export", "performance-history", "test-ssh-replay", "test-ssh-live",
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
			if !ok || !strings.Contains(command, "TMPDIR="+root) || !strings.Contains(command, "env -u GOTMPDIR ") {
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
	for _, part := range []string{"sh scripts/require-pass.sh TestDedicatedBinaryTargetRate go test ", "-count=1 -tags=loopback,performance,sustained,soak ", "systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0", "scripts/loopback-test.sh", `-run '^TestDedicatedBinaryTargetRate$' -args -buffered-archive-queue`} {
		if !strings.Contains(recipe, part) {
			t.Fatalf("missing %q in %s", part, recipe)
		}
	}
}

// TestWorkspaceHDDRequirement checks both comparison and rotational evidence modes for every fully retained trial.
func TestWorkspaceHDDRequirement(t *testing.T) {
	t.Parallel()
	const rewind = "performance-rewind-export"
	const filter = "performance-rewind-filter"
	const memory = "performance-rewind-memory"
	for _, target := range []string{"performance-hdd-full", "performance-hdd-export", "performance-soak-hdd-full", "performance-soak-hdd-shared-full", rewind, filter, memory} {
		for _, required := range []string{"true", "false", "", "typo", "true -require-rotational=false"} {
			t.Run(target+"/rotational="+required, func(t *testing.T) {
				t.Parallel()
				cmd := exec.CommandContext(t.Context(), "make", "-n", target, "REQUIRE_ROTATIONAL="+required)
				out, err := cmd.CombinedOutput()
				if required != "true" && required != "false" {
					if err == nil || !strings.Contains(string(out), "REQUIRE_ROTATIONAL must be true or false") {
						t.Fatalf("invalid rotational setting %q: %v, %s", required, err, out)
					}
					return
				}
				if err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				if !strings.Contains(string(out), "systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0") {
					t.Fatalf("missing 4 GiB scope in %s", out)
				}
				want := "-args -buffered-archive-queue -require-rotational=" + required
				if target == rewind || target == filter || target == memory {
					want = "-args -require-rotational=" + required
				}
				if !strings.Contains(string(out), want+"\n") || strings.Count(string(out), "-require-rotational=") != 1 {
					t.Fatalf("expected full archive arguments %q in %s", want, out)
				}
			})
		}
	}
}

// TestWorkspaceHDDMediaOverride prevents a caller from replacing a validated medium flag.
func TestWorkspaceHDDMediaOverride(t *testing.T) {
	t.Parallel()
	for _, required := range []string{"true", "false", "typo"} {
		t.Run(required, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), "make", "-n", "performance-hdd-full",
				"REQUIRE_ROTATIONAL="+required, "HDD_MEDIA_FLAG=-require-rotational=invalid")
			out, err := cmd.CombinedOutput()
			if required == "typo" {
				if err == nil || !strings.Contains(string(out), "REQUIRE_ROTATIONAL must be true or false") {
					t.Fatalf("bypassed validation: %v %s", err, out)
				}
			} else if err != nil || !strings.Contains(string(out), "-require-rotational="+required+"\n") {
				t.Fatalf("replaced medium flag: %v %s", err, out)
			}
		})
	}
}

// TestWorkspaceExportLoad requires a fresh run of the durable export test in its own memory scope.
func TestWorkspaceExportLoad(t *testing.T) {
	t.Parallel()
	out, err := exec.CommandContext(t.Context(), "make", "-n", "performance-export-load").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	recipe := strings.Join(strings.Fields(string(out)), " ")
	for _, part := range []string{
		"sh scripts/require-pass.sh TestExportLoad go test -v -count=1 -exec ",
		"systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 ",
		"./internal/export -run '^TestExportLoad$'",
	} {
		if !strings.Contains(recipe, part) {
			t.Fatalf("missing export load step %q in %s", part, recipe)
		}
	}
}

// TestWorkspaceHDDCheck fails each child after its pass line and checks ordered recovery with parallel Make.
func TestWorkspaceHDDCheck(t *testing.T) {
	t.Parallel()
	const driver = `#!/bin/sh
set -eu
if [ "$1" = env ]; then echo linux; exit 0; fi
while [ "$1" != -run ]; do shift; done
trial=$(printf '%s' "$2" | tr -d '^$')
if [ "$trial" = TestExportLoad ]; then
 test "$#" = 2
else
 test "$#" = 5
 test "$3 $4 $5" = "-args -buffered-archive-queue -require-rotational=true"
fi
printf '%s\n' "$trial" >> "$TRACE"
echo "--- PASS: $trial (0.01s)"
test "$trial" != "$FAULT"
`
	trials := []string{"TestFullHDDTargetRate", "TestExportLoad", "TestFullHDDSoak", "TestSharedFullHDDSoak"}
	for i, name := range trials {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go"), []byte(driver), 0700); err != nil {
				t.Fatal(err)
			}
			var fault string
			check := func(t *testing.T) {
				t.Helper()
				trace := filepath.Join(t.TempDir(), "trace")
				cmd := exec.CommandContext(t.Context(), "make", "-j8", "performance-hdd-check",
					"REQUIRE_ROTATIONAL=false", "HDD_MEDIA_FLAG=-require-rotational=false")
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAULT="+fault, "TRACE="+trace)
				out, err := cmd.CombinedOutput()
				want := trials
				if fault != "" {
					want = trials[:i+1]
				}
				calls, readErr := os.ReadFile(trace)
				if (err != nil) != (fault != "") || readErr != nil || string(calls) != strings.Join(want, "\n")+"\n" {
					t.Fatalf("wrong HDD sequence for fault %q: got %q, want %v: %v %v %s", fault, calls, want, readErr, err, out)
				}
			}
			run := chaos.Builder{Name: name, Faults: []chaos.Fault{{
				Inject: func() { fault = name }, Remediate: func() { fault = "" },
			}}, During: []func(*testing.T){check}, After: []func(*testing.T){check}}.Build()
			run(t)
		})
	}
}

// TestWorkspaceMutations checks fixture placement and the sustained workload.
func TestWorkspaceMutations(t *testing.T) {
	t.Parallel()
	checkMutationWrapper(t)
	source, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("scripts/require-pass.sh")
	if err != nil {
		t.Fatal(err)
	}
	const terminalTrial = "^TestWorkspaceTrialEvidence$/^test-offline-terminal$"
	const fuzz = "^TestWorkspaceTrialEvidence$/^fuzz$"
	const evidence = "^TestWorkspaceTrialEvidence$/^performance-offline-terminal$"
	const dedicated = "sh scripts/require-pass.sh TestDedicatedBinaryTargetRate go test -v -count=1 -tags=loopback,performance,sustained"
	const fixture = "^TestWorkspaceFixtures$/^test-ssh-replay$"
	const compact = "^TestWorkspaceSoak$/^performance-soak-compact$"
	const rewind = "^TestWorkspaceHDDRequirement$/^performance-rewind-export$/^rotational=true$"
	const filter = "^TestWorkspaceHDDRequirement$/^performance-rewind-filter$/^rotational=true$"
	const memory = "^TestWorkspaceHDDRequirement$/^performance-rewind-memory$/^rotational=true$"
	const soak = "^TestWorkspaceSoak$/^performance-soak-defaults-buffered$"
	const hdd = "^TestWorkspaceHDDRequirement$/^performance-hdd-full$/"
	const qualification = "^TestWorkspaceHDDCheck$/^TestFullHDDSoak$"
	const dedicatedHDD = "$(MAKE) REQUIRE_ROTATIONAL=true performance-soak-hdd-full"
	const buildGuide = "^TestWorkspaceGuide$"
	const navigation = "^TestGuideNavigation$"
	const fresh = "^TestWorkspaceFreshCI$"
	for _, tc := range []struct{ name, before, after, want, run string }{
		{"missing archive stall simulation", "run: make performance-stall", "run: make performance-stall-live", "missing archive stall checks", fresh},
		{"cached native results", "  GOFLAGS: -count=1", "", "missing or overridden CI test count", fresh},
		{"duplicate native execution", "  GOFLAGS: -count=1", "  GOFLAGS: -count=2", "missing or overridden CI test count", fresh},
		{"shadowed test count", "  test-windows:", "  test-windows:\n    env:\n      GOFLAGS: -p=2", "missing or overridden CI test count", fresh},
		{"guide without strict mode", "zensical build --strict", "zensical build", "missing guide step", buildGuide},
		{"unchecked guide links", "awk -f " + guideValidator, "cat", "missing guide step", buildGuide},
		{"unchecked preview", "docs-serve: docs", "docs-serve:", "missing guide step", buildGuide},
		{"omitted page", "links[dest] != 1", "links[dest] > 1", "missed guide fault", navigation},
		{"duplicate menu item", "links[target]++", "links[target] = 1", "missed guide fault", navigation},
		{"missing target", "if (!(dest in pages))", "if (0)", "missed guide fault", navigation},
		{"stale page output", "pages[$0]++", "pages[$0] = 1", "missed guide fault", navigation},
		{"unchecked page reference", "!(target in pages)", "0", "missed guide fault", navigation},
		{"override accepted device", "override HDD_MEDIA_FLAG := -require-rotational=true", "HDD_MEDIA_FLAG := -require-rotational=true", "replaced medium flag", "^TestWorkspaceHDDMediaOverride$/^true$"},
		{"check accepts SSD", dedicatedHDD, "$(MAKE) REQUIRE_ROTATIONAL=false performance-soak-hdd-full", "wrong HDD sequence", qualification},
		{"check omits synced exports", "$(MAKE) performance-export-load", "", "wrong HDD sequence", qualification},
		{"cached synced exports", "TestExportLoad go test -v -count=1", "TestExportLoad go test -v", "missing export load step", "^TestWorkspaceExportLoad$"},
		{"check omits shared load", "$(MAKE) REQUIRE_ROTATIONAL=true performance-soak-hdd-shared-full", "", "wrong HDD sequence", qualification},
		{"check repeats trial", dedicatedHDD, dedicatedHDD + " performance-hdd-full", "wrong HDD sequence", qualification},
		{"check misses failed child", dedicatedHDD, dedicatedHDD + " FAULT=", "wrong HDD sequence", qualification},
		{"wrong HDD medium", "-require-rotational=true", "-require-rotational=false", "expected full archive arguments", hdd + "^rotational=true$"},
		{"malformed media flag", "-require-rotational=false", "-require-rotational=falsex", "expected full archive arguments", hdd + "^rotational=false$"},
		{"unknown media fallback", "$(error REQUIRE_ROTATIONAL must be true or false)", "-require-rotational=false", "invalid rotational setting", hdd + "^rotational=typo$"},
		{"missing large-packet fuzzer", "FuzzLargePacket", "FuzzDecode", "missing \"FuzzLargePacket\"", fuzz},
		{"missing large classic fuzzer", "FuzzLargeClassic", "FuzzDecode", "missing \"FuzzLargeClassic\"", fuzz},
		{"missing staged path check", " TestOfflineTerminal/relative_executable", "", "missing \"TestOfflineTerminal/relative_executable\"", terminalTrial},
		{"missing symlink path check", " TestOfflineTerminal/symlink_executable", "", "missing \"TestOfflineTerminal/symlink_executable\"", terminalTrial},
		{"missing large terminal case", " PCAPNG_large,", ",", "missing \"TestOfflineTerminal/PCAPNG_large/browse\"", terminalTrial},
		{"missing large classic terminal case", " PCAP_large ", " ", "missing \"TestOfflineTerminal/PCAP_large/browse\"", terminalTrial},
		{"missing PCAPNG fuzzer", "FuzzOfflinePCAPNG", "FuzzDecode", "missing \"FuzzOfflinePCAPNG\"", fuzz},
		{"missing offline fuzzer", "FuzzOfflineRoundTrip", "FuzzDecode", "missing \"FuzzOfflineRoundTrip\"", fuzz},
		{"missing decoder fuzzer", "FuzzArchiveDecoder", "FuzzArchiveEncoder", "missing \"FuzzArchiveDecoder\"", fuzz},
		{"missing clock fuzzer", "FuzzBinaryClock", "FuzzArchiveEncoder", "missing \"FuzzBinaryClock\"", fuzz},
		{"missing summary fuzzer", "FuzzBinarySummary", "FuzzArchiveEncoder", "missing \"FuzzBinarySummary\"", fuzz},
		{"accept skipped trial", `$2 == "PASS:"`, `$2 == "SKIP:" || $2 == "PASS:"`, "missing", evidence},
		{"ignore missing trial", "if (failed) exit 1", "if (failed) exit 0", "missing", evidence},
		{"ignore failed command", `exit "$result"`, "exit 0", "status 1", evidence},
		{"dedicated duration", dedicated + ",soak", dedicated, "missing", "^TestWorkspaceDedicated$"},
		{"dedicated evidence", "TestDedicatedBinaryTargetRate go test", "TestSharedBinaryTargetRate go test", "missing", "^TestWorkspaceDedicated$"},
		{"dedicated workload", "^TestDedicatedBinaryTargetRate", "^TestSharedBinaryTargetRate", "missing", "^TestWorkspaceDedicated$"},
		{"dedicated queue", "TestDedicatedBinaryTargetRate$$' -args -buffered-archive-queue", "TestDedicatedBinaryTargetRate$$'", "missing", "^TestWorkspaceDedicated$"},
		{"snapshot mode", "-buffered-archive-queue -shared-recent", "-buffered-archive-queue", "wrong snapshot mode", "^TestWorkspaceSoak$/^performance-soak-recent$"},
		{"bounded inherited Go scratch", "env -u GOTMPDIR TMPDIR=/var/tmp", "env TMPDIR=/var/tmp", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"cached metadata mutation", "-count=1 -tags=mutation", "-tags=mutation", "uncached mutation", "^TestWorkspaceBoundedMutation$"},
		{"unbounded overlay builds", "-tags=mutation -parallel=2", "-tags=mutation", "overlay build budget", "^TestWorkspaceBoundedMutation$"},
		{"unbounded mutation packages", " -p=2$(if", " -p=16$(if", "mutation package budget", "^TestWorkspaceBoundedMutation$"},
		{"discard inherited mutation options", "$${GOFLAGS} -p=2", "-p=2", "mutation package budget", "^TestWorkspaceBoundedMutation$"},
		{"cached workspace mutation", "-count=1 . -run \"^Test(Installer", ". -run \"^Test(Installer", "uncached mutation", "^TestWorkspaceBoundedMutation$"},
		{"missing mutation stage", "sh scripts/mutation-test.sh --stage systemd-run", "systemd-run", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"missing mutation wrapper", "$(CURDIR)/scripts/mutation-test.sh", "scripts/other.sh", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"redirected mutation fixtures", "env -u GOTMPDIR -u TMPDIR", "env -u GOTMPDIR", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"inherited worker scratch", "env -u GOTMPDIR -u TMPDIR", "env -u TMPDIR", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"compiler without disk scratch", "MUTATION_DRIVER := -exec env", "MUTATION_DRIVER :=", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"bounded temp", "TMPDIR=/var/tmp", "TMPDIR=/tmp", "missing mutation limits", "^TestWorkspaceBoundedMutation$"},
		{"compiler in workspace", "go test -exec", "TMPDIR=$(CURDIR)/internal go test -exec", "compiler must use caller", fixture},
		{"inherited Go temporary directory", "env -u GOTMPDIR ", "env ", "test must use workspace", fixture},
		{"fixtures on system disk", "TMPDIR=$(CURDIR)/internal", "TMPDIR=/tmp", "test must use workspace", fixture},
		{"short duration", "performance-soak-defaults-buffered: duration_tags := ,soak", "performance-soak-defaults-buffered: duration_tags :=", "missing", soak},
		{"memory cap", "MemoryMax=4G", "MemoryMax=8G", "wrong compact settings", compact},
		{"swap", "MemorySwapMax=0", "MemorySwapMax=1G", "wrong compact settings", compact},
		{"unbounded rewind", "performance-rewind-export performance-soak-dedicated", "performance-soak-dedicated", "missing 4 GiB scope", rewind},
		{"unbounded filter", "performance-rewind-filter performance-rewind-export performance-soak-dedicated", "performance-rewind-export performance-soak-dedicated", "missing 4 GiB scope", filter},
		{"wrong rewind medium", "TestRewindExportResponse$$' -args $(HDD_MEDIA_FLAG)", "TestRewindExportResponse$$' -args -require-rotational=false", "expected full archive arguments", rewind},
		{"wrong filter medium", "TestRewindFilterResponse$$' -args $(HDD_MEDIA_FLAG)", "TestRewindFilterResponse$$' -args -require-rotational=false", "expected full archive arguments", filter},
		{"unbounded window replacement", "performance-rewind-memory performance-rewind-filter performance-rewind-export", "performance-rewind-filter performance-rewind-export", "missing 4 GiB scope", memory},
		{"wrong replacement medium", "TestRewindMemory$$' -args $(HDD_MEDIA_FLAG)", "TestRewindMemory$$' -args -require-rotational=false", "expected full archive arguments", memory},
		{"retention", "-quarter-gib-retention", "-other-retention", "wrong compact settings", compact},
		{"wrong queue", "performance-soak-defaults-buffered: shared_args := -args -buffered-archive-queue", "performance-soak-defaults-buffered: shared_args :=", "wrong queue", soak},
		{"one format", "for trial in SharedJSONL SharedBinary;", "for trial in SharedJSONL;", "missing", soak},
		{"lost failure", "$(shared_args) || result=1", "$(shared_args) || result=0", "missing", soak},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			mutant := string(source)
			if tc.run == evidence || tc.run == fuzz || tc.run == terminalTrial || tc.run == qualification {
				if err := os.Mkdir(filepath.Join(dir, "scripts"), 0700); err != nil {
					t.Fatal(err)
				}
				changed := string(script)
				if tc.run == evidence {
					changed = strings.Replace(changed, tc.before, tc.after, 1)
				}
				if err := os.WriteFile(filepath.Join(dir, "scripts", "require-pass.sh"), []byte(changed), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.run == navigation || tc.run == fresh {
				file := guideValidator
				if tc.run == fresh {
					file = ciWorkflow
				}
				source, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				target := filepath.Join(dir, file)
				if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
					t.Fatal(err)
				}
				changed := strings.Replace(string(source), tc.before, tc.after, 1)
				if err := os.WriteFile(target, []byte(changed), 0600); err != nil {
					t.Fatal(err)
				}
			} else if tc.run != evidence {
				mutant = strings.Replace(mutant, tc.before, tc.after, 1)
			}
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

// checkMutationWrapper exercises the shell wrapper in isolated directories, including controls that leave files behind.
func checkMutationWrapper(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile("scripts/mutation-test.sh")
	if err != nil {
		t.Fatal(err)
	}
	const (
		invoke  = `TMPDIR="$fixtures" "$@"`
		cleanup = `trap 'rm -rf -- "$fixtures"' EXIT`
		failed  = 23
		child   = `set -eu
printf '%s' "$TMPDIR"
mkdir "$TMPDIR/unfinished"
exit "$1"`
	)
	for _, tc := range []struct {
		name, before, after string
		status              int
		private, clean      bool
	}{
		{"preserve failure", "", "", failed, true, true},
		{"missing cleanup", cleanup, "", failed, true, false},
		{"shared directory", invoke, `"$@"`, failed, false, false},
		{"discarded failure", invoke, "if " + invoke + "; then exit 1; fi", 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			script := string(data)
			if tc.before != "" {
				if strings.Count(script, tc.before) != 1 {
					t.Fatalf("missing or repeated wrapper operation %q", tc.before)
				}
				script = strings.Replace(script, tc.before, tc.after, 1)
			}
			root := filepath.Join(t.TempDir(), "worker scratch")
			if err := os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), "sh", "-c", script, "runner", "sh", "-c", child, "test", strconv.Itoa(failed))
			cmd.Env = append(os.Environ(), "TMPDIR="+root)
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.status {
				t.Fatalf("wrong child status: %v: %s", err, out)
			}
			dir := string(out)
			private := filepath.Dir(dir) == root && strings.HasPrefix(filepath.Base(dir), "tcpview-mutation.")
			if private != tc.private || !private && dir != root {
				t.Fatalf("wrong fixture location %q in %s", dir, root)
			}
			if _, err := os.Lstat(dir); tc.clean && !os.IsNotExist(err) || !tc.clean && err != nil {
				t.Fatalf("cleanup of %s: %v", dir, err)
			}
			if _, err := os.Stat(root); err != nil {
				t.Fatalf("parent directory was removed: %v", err)
			}
		})
	}
}

// TestWorkspaceFuzz requires every named fuzz target in the same smoke suite locally and on Linux CI.
func TestWorkspaceFuzz(t *testing.T) {
	t.Parallel()
	workflow, err := os.ReadFile(ciWorkflow)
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
	for _, tc := range []struct{ pkg, name string }{
		{"./internal/filter/...", "FuzzParseExpression"},
		{"./internal/filter/...", "FuzzFilterMatches"},
		{"./internal/capture/...", "FuzzDecode"},
		{"./internal/capture/...", "FuzzOfflineRoundTrip"},
		{"./internal/capture/...", "FuzzOfflinePCAPNG"},
		{"./internal/capture/...", "FuzzLargePacket"},
		{"./internal/capture/...", "FuzzLargeClassic"},
		{"./internal/store/...", "FuzzReadArchiveFile"},
		{"./internal/store/...", "FuzzArchiveEncoder"},
		{"./internal/store/...", "FuzzArchiveDecoder"},
		{"./internal/store/...", "FuzzBinaryClock"},
		{"./internal/store/...", "FuzzBinarySummary"},
		{"./internal/remote/...", "FuzzParseTcpdumpList"},
		{".", "FuzzParseCapEff"},
	} {
		command := "sh scripts/require-pass.sh " + tc.name + " go test -v " + tc.pkg + " -run='^$' -fuzz='^" + tc.name + "$' -fuzztime=10s -fuzzminimizetime=0"
		if !strings.Contains("\n"+string(output), "\n"+command+"\n") {
			t.Errorf("missing fuzz smoke test for %s", tc.name)
		}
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
		return strings.Join(strings.Fields(string(out)), " ")
	}
	const prefix = "env -u TMPDIR -u TCPVIEW_MUTATION_STAGE sh scripts/mutation-test.sh --stage systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 env -u GOTMPDIR TMPDIR=/var/tmp "
	regular, bounded := recipe("mutation"), recipe("mutation-bounded")
	if strings.Count(regular, "go test -race -count=1 ") != 2 {
		t.Errorf("expected two uncached mutation stages: %s", regular)
	}
	if !strings.Contains(regular, `-tags=mutation -parallel=2 . -run "^Test(Metadata|SyncDeadline)Mutations$"`) {
		t.Errorf("missing overlay build budget: %s", regular)
	}
	const packages = `GOFLAGS="${GOFLAGS} -p=2" `
	if strings.Count(regular, packages+"go test -race") != 2 || !strings.Contains(regular, packages+"GOTOOLCHAIN=") {
		t.Errorf("missing mutation package budget: %s", regular)
	}
	wrapper, err := filepath.Abs("scripts/mutation-test.sh")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := `GOFLAGS="${GOFLAGS} -p=2 '-exec=env -u GOTMPDIR -u TMPDIR sh \"` + wrapper + `\"'" `
	want := strings.ReplaceAll(regular, packages, prefix+fixtures)
	want = strings.Replace(want, "-parallel=2 .", "-parallel=2 -exec env .", 1)
	want = strings.Replace(want, "go run ", "go run -exec env ", 1)
	if bounded != want {
		t.Fatalf("missing mutation limits or changed recipe: %s", bounded)
	}
}

// TestWorkspaceOfflinePlatforms keeps the same offline response suite in all three native jobs.
func TestWorkspaceOfflinePlatforms(t *testing.T) {
	t.Parallel()
	checkPerformanceJobs(t, "make performance-offline", "sh scripts/offline-response.sh")
}

// TestWorkspaceSummaryPlatforms checks that each native job verifies read-only CLI results.
func TestWorkspaceSummaryPlatforms(t *testing.T) {
	t.Parallel()
	checkPerformanceJobs(t, "make test-summary", "sh scripts/summary.sh")
}

// TestWorkspaceRetentionPlatforms requires all three jobs to run the same retention checks.
func TestWorkspaceRetentionPlatforms(t *testing.T) {
	t.Parallel()
	checkPerformanceJobs(t, "make performance-retention", "sh scripts/retention.sh")
}

// checkPerformanceJobs scopes each command check to its own CI job.
func checkPerformanceJobs(t *testing.T, native, windows string) {
	t.Helper()
	data, err := os.ReadFile(ciWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ job, command string }{
		{"test", native},
		{"test-macos", native},
		{"test-windows", windows},
	} {
		t.Run(tc.job, func(t *testing.T) {
			t.Parallel()
			_, rest, ok := strings.Cut(string(data), "\n  "+tc.job+":\n")
			if !ok {
				t.Fatalf("missing job %s", tc.job)
			}
			for _, line := range strings.Split(rest, "\n") {
				if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "    ") {
					break
				}
				if line == "        run: "+tc.command {
					return
				}
			}
			t.Fatalf("missing %s in %s", tc.command, tc.job)
		})
	}
}

// TestWorkspaceOfflineRunner injects command outcomes and verifies exact selections and failure propagation.
func TestWorkspaceOfflineRunner(t *testing.T) {
	t.Parallel()
	trials := []string{
		"OfflineResponse", "ClassicOfflineResponse", "DenseOfflineResponse", "DenseClassicOfflineResponse",
		"OfflineClockJumpResponse/pcap", "OfflineClockJumpResponse/pcapng",
		"OfflineClockJumpResponse/partial", "OfflineClockJumpResponse/gap",
	}
	for _, fault := range []string{trials[1], trials[4], trials[5], trials[6], trials[7]} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			checkPerformanceRunner(t, "performance-offline", trials, fault)
		})
	}
}

// TestWorkspaceRetentionRunner rejects missing source verification even when both timed runs pass.
func TestWorkspaceRetentionRunner(t *testing.T) {
	t.Parallel()
	checkPerformanceRunner(t, "performance-retention", []string{"RetentionTargetRate", "TCPFrameSource", "EntropyRetentionTargetRate"}, "TCPFrameSource")
}

// checkPerformanceRunner faults a selected command and checks that all later trials still run.
func checkPerformanceRunner(t *testing.T, target string, trials []string, fault string) {
	t.Helper()
	type outcome struct {
		name, output string
		fail         bool
	}
	const parent = `echo "--- PASS: $trial (0.01s)"`
	complete := parent
	var cases []outcome
	if target == "performance-retention" {
		const fixed = `echo "    --- PASS: $trial/zero (0.01s)"`
		const entropy = `echo "    --- PASS: $trial/entropy (0.01s)"`
		complete = strings.Join([]string{parent, fixed, entropy}, "\n")
		cases = append(cases,
			outcome{"missing parent", fixed + "\n" + entropy, true},
			outcome{"missing fixed", parent + "\n" + entropy, true},
			outcome{"missing entropy", parent + "\n" + fixed, true},
			outcome{"skipped entropy", parent + "\n" + fixed + `
echo "    --- SKIP: $trial/entropy (0.00s)"
echo "    --- PASS: $trial/entropyExtra (0.01s)"`, true},
		)
	}
	cases = append(cases,
		outcome{"complete", complete, false},
		outcome{"no tests", "echo 'ok [no tests to run]'", true},
		outcome{"skipped", "echo \"--- SKIP: $trial (0.01s)\"", true},
		outcome{"other test", "echo '--- PASS: TestOther (0.01s)'", true},
		outcome{"late failure", complete + "; exit 1", true},
	)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			const driver = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$TRACE"
trial=$(printf '%s' "$7" | tr -d '^$')
if [ "$trial" = "$FAULT" ]; then
`
			body := driver + tc.output + "\nelse\necho \"--- PASS: $trial (0.01s)\"\nfi\n"
			if err := os.WriteFile(filepath.Join(dir, "go"), []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			trace := filepath.Join(dir, "trace")
			cmd := exec.CommandContext(t.Context(), "make", target)
			cmd.Env = append(os.Environ(), "FAULT=Test"+fault, "TRACE="+trace, "PATH="+dir+":"+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.fail {
				t.Fatalf("failure expected %t: %v %s", tc.fail, err, out)
			}
			calls, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			var want strings.Builder
			for _, name := range trials {
				want.WriteString("test -count=1 -tags=performance -v ./internal/ui -run ^Test" + strings.ReplaceAll(name, "/", "$/^") + "$\n")
			}
			if string(calls) != want.String() {
				t.Fatalf("unexpected performance commands %q", calls)
			}
		})
	}
}

// TestWorkspaceRetentionEmpty rejects a runner invocation with every trial omitted.
func TestWorkspaceRetentionEmpty(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "sh", "scripts/performance-trials.sh")
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 || !strings.Contains(string(out), "No performance trials specified") {
		t.Fatalf("empty suite: %v %s", err, out)
	}
}

// TestWorkspaceTrialEvidence verifies named subtests even when the Go process succeeds.
func TestWorkspaceTrialEvidence(t *testing.T) {
	t.Parallel()
	const executable = "TestSummaryExecutable/"
	const metadata = "TestSummaryTrailingMetadata/"
	const terminal = "TestOfflineTerminal/"
	const response = "TestOfflineTerminalResponse/"
	shared := []string{"TestSharedJSONLTargetRate", "TestSharedBinaryTargetRate"}
	for _, suite := range []struct {
		target string
		trials []string
	}{
		{"test-summary", []string{
			"TestCaptureSourceArguments",
			"TestCaptureSourceArguments/bare_capture",
			"TestCaptureSourceArguments/path_before_flags",
			"TestCaptureSourceArguments/remote_extra_capture",
			"TestCaptureSourceArguments/two_hosts",
			"TestCaptureSourceArguments/empty_first_host",
			"TestCaptureSourceArguments/two_interfaces",
			"TestCaptureSourceArguments/empty_host",
			"TestCaptureSourceArguments/orphan_interface",
			"TestCaptureSourceArguments/orphan_command",
			"TestOfflineMultipleInputs",
			"TestOfflineMultipleInputs/browser_extra_path",
			"TestOfflineMultipleInputs/browser_repeated_flag",
			"TestOfflineMultipleInputs/summary_repeated_flag",
			"TestOfflineMultipleInputs/empty_first_path",
			"TestOfflineMultipleInputs/same_path_twice",
			"TestSummaryCLIArtifact", "TestSummaryCLIArtifact/diagnostics", "TestSummaryCLIArtifact/summary",
			"TestSummaryCLI", "TestSummaryInvalid", "TestSummaryFailure", "TestSummaryLoad", "TestSummaryTruncation", "TestSummaryFilterSelection",
			"TestSummaryCLI/all",
			"TestSummaryCLI/empty",
			"TestSummaryCLI/outbound",
			"TestSummaryCLI/partial",
			"TestSummaryDiagnostics",
			"TestSummaryDiagnostics/version",
			"TestSummaryDiagnostics/parse",
			"TestSummaryDiagnostics/help",
			"TestSummaryDiagnostics/selection",
			"TestSummaryDiagnostics/filter",
			"TestSummaryDiagnostics/runtime",
			"TestSummaryOutputContract",
			"TestSummaryOutputContract/short_write",
			"TestSummaryOutputContract/short_with_cause",
			"TestSummaryOutputContract/complete_with_error",
			"TestSummaryExecutable",
			"TestSummaryFilterSelection/combined",
			"TestSummaryFilterSelection/discarded_invalid_term",
			"TestSummaryFilterSelection/discarded_port",
			"TestSummaryFilterSelection/empty_first",
			"TestSummaryFilterSelection/empty_last",
			"TestSummaryFilterSelection/explicit_empty",
			"TestSummaryFilterSelection/omitted",
			"TestSummaryInvalid/directory",
			"TestSummaryInvalid/extra_path",
			"TestSummaryInvalid/filter_alone",
			"TestSummaryInvalid/interactive_filter",
			"TestSummaryInvalid/invalid_filter",
			"TestSummaryInvalid/missing_read",
			"TestSummaryInvalid/remote",
			"TestSummaryTrailingMetadata",
			"TestSummaryTruncation/be",
			"TestSummaryTruncation/le",
			executable + "classic_outbound", executable + "explicit_archive_ignored", executable + "explicit_archive_invalid_input",
			executable + "reserved_link_flag", executable + "next_generation", executable + "empty_selection", executable + "malformed_capture", executable + "invalid_filter",
			executable + "big_endian", executable + "little_endian", executable + "truncated_big_endian", executable + "truncated_little_endian",
			executable + "short_simple_big", executable + "short_simple_little",
			executable + "version_1.2_big", executable + "version_1.2_little",
			executable + "terminated_big", executable + "terminated_little",
			metadata + "names_big", metadata + "names_little", metadata + "packet_big", metadata + "packet_little", metadata + "duplicate_big", metadata + "duplicate_little",
			metadata + "legacy_big", metadata + "legacy_little", metadata + "opaque_big", metadata + "opaque_little",
		}},
		{"fuzz", []string{"FuzzParseExpression", "FuzzFilterMatches", "FuzzDecode", "FuzzOfflineRoundTrip", "FuzzOfflinePCAPNG", "FuzzLargePacket", "FuzzLargeClassic", "FuzzReadArchiveFile", "FuzzArchiveEncoder", "FuzzArchiveDecoder", "FuzzBinaryClock", "FuzzBinarySummary", "FuzzParseTcpdumpList", "FuzzParseCapEff"}},
		{"test-offline-terminal", []string{
			terminal + "PCAP/browse", terminal + "PCAP/truncated",
			terminal + "PCAP_large/browse", terminal + "PCAP_large/truncated",
			terminal + "PCAPNG_big_endian/browse", terminal + "PCAPNG_big_endian/truncated",
			terminal + "PCAPNG_little_endian/browse", terminal + "PCAPNG_little_endian/truncated",
			terminal + "PCAPNG_1.2_big/browse", terminal + "PCAPNG_1.2_big/truncated",
			terminal + "PCAPNG_1.2_little/browse", terminal + "PCAPNG_1.2_little/truncated",
			terminal + "PCAPNG_terminated_big/browse", terminal + "PCAPNG_terminated_big/truncated",
			terminal + "PCAPNG_terminated_little/browse", terminal + "PCAPNG_terminated_little/truncated",
			terminal + "PCAPNG_large/browse", terminal + "PCAPNG_large/truncated",
			terminal + "relative_executable", terminal + "symlink_executable",
		}},
		{"performance-stall", []string{"TestStorageStallBudget", "TestStorageStallRecovery", "TestStorageStallBurst"}},
		{"performance-stall-live", []string{"TestLiveStallRecovery/JSONL", "TestLiveStallRecovery/binary"}},
		{"performance-stall-reopen", []string{"TestStalledArchiveReopen/JSONL", "TestStalledArchiveReopen/binary"}},
		{"performance-offline-hdd", []string{"TestOfflineDiskDetail", "TestClassicOfflineDiskDetail", "TestOfflineDetailTerminal"}},
		{"performance-offline-clock", []string{"TestOfflineClockJumpResponse/pcap", "TestOfflineClockJumpResponse/pcapng", "TestOfflineClockJumpResponse/partial", "TestOfflineClockJumpResponse/gap"}},
		{"performance-offline-terminal", []string{response + "pcap", response + "pcapng"}},
		{"performance-offline-export", []string{response + "export-pcap", response + "export-pcapng"}},
		{"performance-rewind-export", []string{"TestRewindExportResponse"}},
		{"performance-rewind-filter", []string{"TestRewindFilterResponse"}},
		{"performance-rewind-memory", []string{"TestRewindMemory"}},
		{"performance-offline-terminal-clock", []string{response + "jump-pcap", response + "gap-pcapng"}},
		{"performance-offline-mixed", []string{response + "mixed-pcap", response + "mixed-pcapng"}},
		{"test-loopback", []string{"TestIsolatedLoopback"}},
		{"performance-detail", []string{"TestDetailTargetRate"}},
		{"performance-detail-binary", []string{"TestBinaryDetailTargetRate"}},
		{"performance-default", []string{"TestDefaultTargetRate"}},
		{"performance-loopback", []string{"TestLoopbackTargetRate"}},
		{"performance-history", []string{"TestHistoryTargetRate"}},
		{"performance-sustained", []string{"TestHistoryTargetRate", "TestDetailTargetRate", "TestBinaryDetailTargetRate"}},
		{"performance-entropy", []string{"TestEntropyHistoryTargetRate", "TestEntropyDetailTargetRate", "TestEntropyBinaryDetailTargetRate"}},
		{"performance-shared-hdd", []string{"TestSharedDiskTargetRate"}},
		{"performance-soak-hdd", []string{"TestSharedDiskTargetRate"}},
		{"performance-soak-hdd-buffered", []string{"TestSharedDiskTargetRate"}},
		{"performance-soak-hdd-large", []string{"TestSharedDiskTargetRate"}},
		{"performance-soak-dedicated", []string{"TestDedicatedBinaryTargetRate"}},
		{"performance-shared-defaults", shared},
		{"performance-shared-buffered", shared},
		{"performance-shared-recent", shared},
		{"performance-soak-recent", shared},
		{"performance-soak-recent-compact", shared},
		{"performance-soak-compact", shared},
		{"performance-soak-defaults", shared},
		{"performance-soak-defaults-buffered", shared},
		{"performance-hdd-writeback", []string{"TestHDDTargetRate"}},
		{"performance-export-load", []string{"TestExportLoad"}},
		{"performance-hdd-check", []string{"TestFullHDDTargetRate", "TestExportLoad", "TestFullHDDSoak", "TestSharedFullHDDSoak"}},
		{"performance-hdd-full", []string{"TestFullHDDTargetRate"}},
		{"performance-hdd-export", []string{"TestFullHDDExport"}},
		{"performance-rewind-navigation", []string{"TestRewindNavigationStress"}},
		{"performance-soak-hdd-full", []string{"TestFullHDDSoak"}},
		{"performance-soak-hdd-shared-full", []string{"TestSharedFullHDDSoak"}},
		{"performance-soak-writeback", []string{"TestHDDTargetRate"}},
		{"performance-soak-writeback-dedicated", []string{"TestDedicatedHDDTargetRate"}},
	} {
		t.Run(suite.target, func(t *testing.T) {
			t.Parallel()
			const driver = `#!/bin/sh
set -eu
if [ "$1" = env ]; then echo linux; exit 0; fi
echo '--- PASS: TestOfflineTerminal (0.01s)'
echo '--- PASS: TestOfflineTerminalResponse (0.01s)'
for trial in $TRIALS; do
 if [ "$trial" = "$MISSING" ]; then
  echo "    --- SKIP: $trial (0.00s)"
  echo "    --- PASS: ${trial}Extra (0.01s)"
 else
  echo "    --- PASS: $trial (0.01s)"
 fi
done
exit "$STATUS"
`
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go"), []byte(driver), 0700); err != nil {
				t.Fatal(err)
			}
			check := func(t *testing.T, missing, status string) {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), "make", suite.target)
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TRIALS="+strings.Join(suite.trials, " "), "MISSING="+missing, "STATUS="+status)
				out, err := cmd.CombinedOutput()
				if (err != nil) != (missing != "" || status != "0") || missing != "" && !strings.Contains(string(out), "Missing pass for "+missing) {
					t.Fatalf("missing %q status %s: %v %s", missing, status, err, out)
				}
			}
			check(t, "", "0")
			check(t, "", "1")
			for _, name := range suite.trials {
				check(t, name, "0")
			}
		})
	}
}

// TestWorkspaceTempDir exercises the actual test runner with a conflicting Go build directory.
func TestWorkspaceTempDir(t *testing.T) {
	t.Parallel()
	const child = "TCPVIEW_FIXTURE_PROBE"
	if os.Getenv(child) == "1" {
		root, err := filepath.Abs("internal")
		if err != nil {
			t.Fatal(err)
		}
		if actual := filepath.Dir(filepath.Dir(t.TempDir())); actual != root {
			t.Fatalf("fixture landed in %s, want %s", actual, root)
		}
		return
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "internal"), 0700); err != nil {
		t.Fatal(err)
	}
	makefile, err := filepath.Abs("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "make", "-f", makefile, "-f", "-", "probe")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), child+"=1", "GOTMPDIR="+dir, "TCPVIEW_TEST_BINARY="+binary)
	cmd.Stdin = strings.NewReader("probe:\n\t$(WORKSPACE_EXEC) \"$$TCPVIEW_TEST_BINARY\" -test.run '^TestWorkspaceTempDir$$'\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture probe: %v: %s", err, out)
	}
}
