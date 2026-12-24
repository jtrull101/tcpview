//go:build linux

package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestReleaseManifest executes the release checksum step against isolated artifact sets.
func TestReleaseManifest(t *testing.T) {
	t.Parallel()
	script, err := filepath.Abs("scripts/release-checksums.sh")
	if err != nil {
		t.Fatal(err)
	}
	const tag = "v1.2.3-rc.1"
	const prefix = "tcpview-" + tag + "-"
	platforms := []string{"linux-amd64.tar.gz", "linux-arm64.tar.gz", "darwin-amd64.tar.gz", "darwin-arm64.tar.gz", "windows-amd64.zip"}
	for _, tc := range []struct {
		name                        string
		missing, empty, link, extra int
		valid                       bool
	}{
		{"complete", -1, -1, -1, 0, true},
		{"missing Linux", 1, -1, -1, 0, false},
		{"missing macOS", 2, -1, -1, 0, false},
		{"missing Windows", 4, -1, -1, 0, false},
		{"empty", -1, 0, -1, 0, false},
		{"linked archive", -1, -1, 1, 0, false},
		{"extra assets", -1, -1, -1, 100, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			dir := filepath.Join(root, "artifacts")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			var expected strings.Builder
			for i, platform := range platforms {
				name := prefix + platform
				file := filepath.Join(dir, name)
				if i == tc.missing {
					continue
				}
				if i == tc.link {
					if err := os.Symlink(prefix+platforms[0], file); err != nil {
						t.Fatal(err)
					}
					continue
				}
				data := []byte(platform)
				if i == tc.empty {
					data = nil
				}
				if err := os.WriteFile(file, data, 0600); err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&expected, "%x  %s\n", sha256.Sum256(data), name)
			}
			for i := range tc.extra {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("extra%d.zip", i)), []byte("extra"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.valid {
				checkDigestRecovery(t, script, tag, platforms, expected.String())
			}
			cmd := exec.Command("bash", script)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GITHUB_REF_NAME="+tag)
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.valid {
				t.Fatalf("unexpected exit %v: %.120s", err, out)
			}
			manifest, readErr := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
			if tc.valid {
				if readErr != nil || string(manifest) != expected.String() {
					t.Fatalf("unexpected manifest: %v %s", readErr, manifest)
				}
			} else if !os.IsNotExist(readErr) {
				t.Fatalf("failed release left manifest: %v", readErr)
			}
		})
	}
}

// checkDigestRecovery requires a clean retry after every isolated generator failure.
func checkDigestRecovery(t *testing.T, script, tag string, platforms []string, expected string) {
	t.Helper()
	prefix := "tcpview-" + tag + "-"
	// A concurrent fork can briefly retain a writable descriptor to a new
	// executable. Source the double as data and keep real digest verification.
	const driver = `sha256sum() {
    if [ "$1" = --check ]; then
        command sha256sum "$@"
    else
        printf '%s' "$DIGEST_OUTPUT"
        return "$DIGEST_STATUS"
    fi
}
`
	first, rest, _ := strings.Cut(expected, "\n")
	for _, fault := range []struct{ name, output, status string }{
		{"interrupted digest", "partial\n", "1"},
		{"missing digest", rest, "0"},
		{"duplicate digest", strings.Repeat(first+"\n", len(platforms)), "0"},
		{"extra digest", expected + first + "\n", "0"},
		{"incorrect digest", strings.Repeat("0", sha256.Size*2) + expected[sha256.Size*2:], "0"},
		{"failed after output", expected, "1"},
	} {
		t.Run(fault.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			dir := filepath.Join(root, "artifacts")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for _, platform := range platforms {
				if err := os.WriteFile(filepath.Join(dir, prefix+platform), []byte(platform), 0600); err != nil {
					t.Fatal(err)
				}
			}
			shim := filepath.Join(root, "digest.bash")
			run := chaos.Builder{Name: fault.name, Faults: []chaos.Fault{{
				Inject: func() {
					if err := os.WriteFile(shim, []byte(driver), 0600); err != nil {
						t.Fatal(err)
					}
				},
				Remediate: func() {
					if err := os.Remove(shim); err != nil {
						t.Fatal(err)
					}
				},
			}}, During: []func(*testing.T){func(t *testing.T) {
				broken := exec.Command("bash", script)
				broken.Dir = root
				broken.Env = append(os.Environ(), "GITHUB_REF_NAME="+tag, "LC_ALL=C", "BASH_ENV="+shim, "DIGEST_OUTPUT="+fault.output, "DIGEST_STATUS="+fault.status)
				output, err := broken.CombinedOutput()
				if err == nil {
					t.Errorf("digest failure accepted for %s", fault.name)
				}
				if fault.name == "incorrect digest" && !strings.Contains(string(output), "FAILED") {
					t.Errorf("missing digest mismatch diagnostic: %v %s", err, output)
				}
				if (fault.name == "missing digest" || fault.name == "extra digest") && !strings.Contains(string(output), "Unexpected number of release digests") {
					t.Errorf("missing digest count diagnostic for %s: %s", fault.name, output)
				}
				if _, err := os.Stat(filepath.Join(dir, "SHA256SUMS")); !os.IsNotExist(err) {
					t.Fatalf("partial manifest published for %s", fault.name)
				}
			}}, After: []func(*testing.T){func(t *testing.T) {
				if _, err := os.Stat(shim); !os.IsNotExist(err) {
					t.Fatal("digest tool not restored")
				}
			}}}.Build()
			run(t)
			recovered := exec.CommandContext(t.Context(), "bash", script)
			recovered.Dir = root
			recovered.Env = append(os.Environ(), "GITHUB_REF_NAME="+tag)
			if err := recovered.Run(); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
			if err != nil || string(got) != expected {
				t.Fatalf("manifest after recovery: %v %s", err, got)
			}
		})
	}
}

// TestReleaseMutations proves the asset checks reject weakened manifest generation.
func TestReleaseMutations(t *testing.T) {
	t.Parallel()
	const script = "scripts/release-checksums.sh"
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, original, mutated, scenario, want string }{
		{"empty", " || ! -s $asset", "", "empty", "unexpected exit"},
		{"symlink", " || -L $asset", "", "linked_archive", "unexpected exit"},
		{"extra", " != ", " < ", "extra_assets", "unexpected exit"},
		{"extra digest", "${#lines[@]} !=", "${#lines[@]} <", "complete", "digest failure accepted for extra digest"},
		{"missing digest", "${#lines[@]} !=", "${#lines[@]} >", "complete", "missing digest count diagnostic for missing digest"},
		{"duplicate digest", "${assets[i]}", "${assets[0]}", "complete", "digest failure accepted for duplicate digest"},
		{"incorrect digest", "sha256sum --check --strict -", "cat >/dev/null", "complete", "digest failure accepted for incorrect digest"},
		{"partial", "set -euo pipefail", "set -uo pipefail", "complete", "partial manifest published"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "scripts"), 0700); err != nil {
				t.Fatal(err)
			}
			mutant := strings.Replace(string(data), tc.original, tc.mutated, 1)
			if err := os.WriteFile(filepath.Join(dir, script), []byte(mutant), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(binary, "-test.run=^TestReleaseManifest$/^"+tc.scenario+"$")
			cmd.Dir = dir
			output, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(output), tc.want) {
				t.Fatalf("mutation survived or failed unexpectedly: %v %s", err, output)
			}
		})
	}
}

// TestReleaseSummaryBinary rejects a runner that silently rebuilds instead of using its supplied binary.
func TestReleaseSummaryBinary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, path, diagnostic string
	}{
		{"missing", filepath.Join(t.TempDir(), "missing program"), "no such file or directory"},
		{"wrong program", "/bin/false", "expected exit 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), "sh", "scripts/summary.sh", tc.path)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.diagnostic) || !strings.Contains(string(out), "Missing pass for TestSummaryExecutable/classic_outbound") {
				t.Fatalf("expected staged program rejection, got %v: %.300s", err, out)
			}
		})
	}
}

// TestReleaseSummaryPlacement keeps the staged check between copying and archiving on both platforms.
func TestReleaseSummaryPlacement(t *testing.T) {
	t.Parallel()
	workflow, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, packaging, ok := strings.Cut(string(workflow), "      - name: Package\n")
	if !ok {
		t.Fatal("missing package step")
	}
	for _, line := range []string{
		`binary=tcpview`,
		`if [ "$RUNNER_OS" = "Windows" ]; then binary=tcpview.exe; fi`,
		`cp "dist/$binary" README.md LICENSE "pkg/${name}/"`,
		`sh scripts/summary.sh "pkg/${name}/$binary"`,
		`if [ "$RUNNER_OS" = "Windows" ]; then`,
		`  (cd pkg && 7z a`,
		`  tar -C pkg`,
	} {
		_, packaging, ok = strings.Cut(packaging, "\n          "+line)
		if !ok {
			t.Fatalf("missing or misplaced package command %q", line)
		}
	}
}
