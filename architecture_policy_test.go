//go:build architecture

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// adapterPolicy identifies one production adapter and the exact system package it may import.
type adapterPolicy struct{ platform, file, allowed, denied string }

// TestDependencyPolicy verifies package boundaries and checked diagnostics in an isolated module.
func TestDependencyPolicy(t *testing.T) {
	t.Parallel()
	for _, adapter := range []adapterPolicy{
		{"linux", "listing_linux.go", "unix", "windows"},
		{"windows", "segment_windows.go", "windows", "unix"},
	} {
		t.Run(adapter.platform, func(t *testing.T) {
			t.Parallel()
			checkPlatformPolicy(t, adapter)
		})
	}
}

// checkPlatformPolicy lints an allowed and a forbidden fixture using the target build constraints.
func checkPlatformPolicy(t *testing.T, adapter adapterPolicy) {
	t.Helper()
	config, err := os.ReadFile(".golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	const module = "github.com/jtrull101/tcpview"
	for _, invalid := range []bool{false, true} {
		name := "allowed"
		if invalid {
			name = "forbidden"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, root.Close)
			write := func(name, body string) {
				t.Helper()
				if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
					t.Fatal(err)
				}
				if err := root.WriteFile(name, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(".golangci.yml", string(config))
			const bubbles = "github.com/charmbracelet/bubbles"
			const system = "golang.org/x/sys"
			write("go.mod", "module "+module+"\n\ngo 1.26\n\nrequire "+bubbles+" v1.0.1\nreplace "+bubbles+" => ./bubbles\nrequire "+system+" v0.45.0\nreplace "+system+" => ./system\n")
			write("system/go.mod", "module "+system+"\n\ngo 1.26\n")
			write("system/unix/unix.go", "package unix\n")
			write("system/windows/windows.go", "package windows\n")
			pkg := adapter.allowed
			if invalid {
				pkg = adapter.denied
				write("internal/store/extra.go", "package store\nimport _ \""+system+"/unix\"\nimport _ \""+system+"/windows\"\n")
			}
			write("internal/store/"+adapter.file, "package store\nimport _ \""+system+"/"+pkg+"\"\n")
			write("bubbles/go.mod", "module "+bubbles+"\n\ngo 1.26\n")
			write("bubbles/viewport/viewport.go", "package viewport\n")
			write("bubbles/key/key.go", "package key\n")
			write("internal/ui/model.go", "package ui\nimport _ \""+bubbles+"/key\"\n")
			write("bubbles/list/list.go", "package list\n")
			component := "viewport"
			if invalid {
				component = "list"
			}
			write("internal/ui/packet_table.go", "package ui\nimport _ \""+bubbles+"/"+component+"\"\n")
			const reports = "package main\nimport (\n\t\"fmt\"\n\t\"io\"\n)\nfunc Report(out io.Writer) error {\n"
			var report strings.Builder
			report.WriteString(reports)
			formats := []string{"Fprint", "Fprintf", "Fprintln"}
			for _, format := range formats {
				call := "fmt." + format + "(out, \"message\")"
				if invalid {
					report.WriteString(call + "\n")
				} else {
					report.WriteString("if _, err := " + call + "; err != nil { return err }\n")
				}
			}
			report.WriteString("return nil\n}\nfunc main() {}\n")
			write("main.go", report.String())
			const testDeclaration = "package main\nimport (\"os\"; \"testing\")\nfunc TestRelease(t *testing.T){ t.Parallel(); f, err := os.Open(\"fixture\"); if err!=nil {t.Fatal(err)}; "
			testCall := "if err := f.Close(); err != nil { t.Error(err) }"
			if invalid {
				testCall = "f.Close()"
			}
			write("release_test.go", testDeclaration+testCall+" }\n")
			write("internal/forbidden/fixture.go", "package forbidden\n")
			layers := []struct{ dir, allowed, denied string }{
				{"store", "", "filter"}, {"filter", "store", "capture"}, {"capture", "store", "ui"}, {"export", "store", "remote"}, {"remote", "capture", "ui"}, {"ui", "export", "testsupport/chaos"}, {"testsupport", "", "forbidden"}, {"testsupport/chaos", "", "forbidden"},
			}
			for _, layer := range layers {
				dep := "fmt"
				if layer.allowed != "" {
					dep = module + "/internal/" + layer.allowed
				}
				if invalid {
					dep = module + "/internal/" + layer.denied
				}
				write("internal/"+layer.dir+"/fixture.go", "package "+filepath.Base(layer.dir)+"\nimport _ \""+dep+"\"\n")
			}
			cmd := exec.CommandContext(t.Context(), "golangci-lint", "run", "--config", ".golangci.yml", "--allow-parallel-runners", "--max-same-issues=0", "./...")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOOS="+adapter.platform, "GOARCH=amd64", "CGO_ENABLED=0")
			output, err := cmd.CombinedOutput()
			if !invalid {
				if err != nil {
					t.Fatalf("allowed dependencies: %v\n%s", err, output)
				}
				return
			}
			if err == nil {
				t.Fatal("forbidden dependencies passed")
			}
			for _, site := range []string{adapter.file + ":2:", "extra.go:2:", "extra.go:3:"} {
				if !strings.Contains(filepath.ToSlash(string(output)), "internal/store/"+site) {
					t.Errorf("misplaced system package accepted at %s: %s", site, output)
				}
			}
			for _, format := range formats {
				if !strings.Contains(string(output), "fmt."+format+"`") {
					t.Errorf("unchecked fmt.%s accepted: %s", format, output)
				}
			}
			if !strings.Contains(filepath.ToSlash(string(output)), "release_test.go:3:") || !strings.Contains(string(output), "f.Close`") {
				t.Errorf("unchecked test close accepted: %s", output)
			}
			if !strings.Contains(filepath.ToSlash(string(output)), "internal/ui/packet_table.go:2:") {
				t.Errorf("unrelated terminal component accepted: %s", output)
			}
			for _, layer := range layers {
				if !strings.Contains(filepath.ToSlash(string(output)), "internal/"+layer.dir+"/fixture.go:2:") {
					t.Errorf("missing rejection for %s: %s", layer.dir, output)
				}
			}
		})
	}
}
