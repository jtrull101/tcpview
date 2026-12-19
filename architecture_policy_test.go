//go:build architecture

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDependencyPolicy exercises each real depguard glob against an isolated, compilable module.
func TestDependencyPolicy(t *testing.T) {
	t.Parallel()
	config, err := filepath.Abs(".golangci.yml")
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
			write := func(name, body string) {
				file := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", "module "+module+"\n\ngo 1.26\n")
			write("internal/forbidden/fixture.go", "package forbidden\n")
			layers := []struct{ dir, allowed, denied string }{
				{"store", "", "filter"}, {"filter", "store", "capture"}, {"capture", "store", "ui"}, {"export", "store", "remote"}, {"remote", "capture", "ui"}, {"ui", "export", "testsupport/chaos"}, {"testsupport/chaos", "", "forbidden"},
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
			cmd := exec.CommandContext(t.Context(), "golangci-lint", "run", "--config", config, "--allow-parallel-runners", "--max-same-issues=0", "./...")
			cmd.Dir = dir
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
			for _, layer := range layers {
				if !strings.Contains(filepath.ToSlash(string(output)), "internal/"+layer.dir+"/fixture.go:2:") {
					t.Errorf("missing rejection for %s: %s", layer.dir, output)
				}
			}
		})
	}
}
