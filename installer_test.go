//go:build linux || darwin

package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstallerChecksum exercises the actual installer with isolated release files and no network.
func TestInstallerChecksum(t *testing.T) {
	t.Parallel()
	const asset = "tcpview-v1.2.3-linux-amd64.tar.gz"
	const entry = "DIGEST  " + asset + "\n"
	for _, tc := range []struct {
		name, manifest       string
		interrupted, success bool
	}{
		{"exact entry", entry, false, true},
		{"download interrupted", entry, true, false},
		{"missing asset", "", false, false},
		{"checksum mismatch", "invalid  " + asset + "\n", false, false},
		{"duplicate asset", entry + entry, false, false},
		{"similar name", strings.ReplaceAll(entry, ".", "X"), false, false},
		{"many unrelated assets", strings.Repeat("irrelevant  other.tar.gz\n", 10000) + entry, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write := func(name, body string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			const release = "tcpview-v1.2.3-linux-amd64"
			if err := os.Mkdir(filepath.Join(dir, release), 0o700); err != nil {
				t.Fatal(err)
			}
			write(release+"/tcpview", "new")
			write("tcpview", "original")
			archive := exec.Command("tar", "-czf", asset, release)
			archive.Dir = dir
			if out, err := archive.CombinedOutput(); err != nil {
				t.Fatalf("tar: %v %s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(dir, asset))
			if err != nil {
				t.Fatal(err)
			}
			write("SHA256SUMS", strings.ReplaceAll(tc.manifest, "DIGEST", fmt.Sprintf("%x", sha256.Sum256(data))))
			// Execute doubles in the child shell. Concurrent forks can inherit a
			// fixture's writable descriptor until exec and cause ETXTBSY.
			const harness = `
uname() { case "$1" in -s) echo Linux;; -m) echo x86_64;; esac; }
curl() (
 name=${2##*/}
 cp "$INSTALL_DIR/$name" "$4" || exit 1
 if [ "$name" = SHA256SUMS ] && [ "$INTERRUPTED" = true ]; then exit 18; fi
)
. ./install.sh
`
			cmd := exec.Command("sh", "-c", harness)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "VERSION=v1.2.3", "INSTALL_DIR=" + dir, fmt.Sprintf("INTERRUPTED=%t", tc.interrupted)}
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.success {
				t.Errorf("installer exit %v: %s", err, out)
			}
			if !tc.success {
				reason := "expected one matching checksum"
				if tc.interrupted {
					reason = "cannot download SHA256SUMS"
				}
				if !strings.Contains(string(out), reason) {
					t.Errorf("missing %q in %s", reason, out)
				}
			}
			want := "original"
			if tc.success {
				want = "new"
			}
			got, readErr := os.ReadFile(filepath.Join(dir, "tcpview"))
			if readErr != nil || string(got) != want {
				t.Fatalf("installed %q want %q: %v", got, want, readErr)
			}
		})
	}
}

// TestInstallerMutations proves the checksum suite rejects each weakened installer in isolation.
func TestInstallerMutations(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, original, mutated, scenario string }{
		{"ignore interrupted download", "if ! curl", "if curl", "download_interrupted"},
		{"regex comparison", "$2 == asset", "$2 ~ asset", "similar_name"},
		{"accept first duplicate", "{ print $1 }", "{ print $1; exit }", "duplicate_asset"},
		{"ignore mismatched digest", `[ "$WANT" != "$GOT" ]`, `[ "$WANT" = "$GOT" ]`, "checksum_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			mutated := strings.Replace(string(script), tc.original, tc.mutated, 1)
			if err := os.WriteFile(filepath.Join(dir, "install.sh"), []byte(mutated), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(binary, "-test.run=^TestInstallerChecksum$/^"+tc.scenario+"$")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), `installed "new" want "original"`) {
				t.Fatalf("mutation did not trigger expected regression: %v %s", err, out)
			}
		})
	}
}
