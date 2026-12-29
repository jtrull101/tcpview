//go:build architecture

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDependencyPolicy verifies package boundaries and checked diagnostics in an isolated module.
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
			const bubbles = "github.com/charmbracelet/bubbles"
			write("go.mod", "module "+module+"\n\ngo 1.26\n\nrequire "+bubbles+" v1.0.0\nreplace "+bubbles+" => ./bubbles\n")
			write("bubbles/go.mod", "module "+bubbles+"\n\ngo 1.26\n")
			write("bubbles/viewport/viewport.go", "package viewport\n")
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
