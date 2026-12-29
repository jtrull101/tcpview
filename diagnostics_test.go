package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestSummaryDiagnostics gives the real binary a read-only stderr and then a usable pipe.
func TestSummaryDiagnostics(t *testing.T) {
	t.Parallel()
	path := buildSummaryCLI(t)
	for _, tc := range []struct {
		name    string
		args    []string
		want    int
		message string
	}{
		{"version", []string{"-version"}, 0, "tcpview "},
		{"parse", []string{"-bad-argument"}, 2, "flag provided but not defined"},
		{"help", []string{"-help"}, 2, "Usage of tcpview:"},
		{"selection", []string{"-summary"}, 2, "-summary requires -read"},
		{"filter", []string{"-summary", "-read", "absent", "-filter", "invalid"}, 2, "invalid filter:"},
		{"runtime", []string{"-summary", "-read", "absent"}, 1, "tcpview: summary:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			// Passing the read end gives the child a real descriptor without write access.
			file, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := file.Close(); err != nil {
					t.Error(err)
				}
			}()
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			invoke := func(stderr io.Writer, want int) {
				t.Helper()
				var stdout bytes.Buffer
				cmd := exec.CommandContext(t.Context(), path, tc.args...)
				cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, stderr
				err := cmd.Run()
				var exit *exec.ExitError
				if err != nil && !errors.As(err, &exit) {
					t.Fatal(err)
				}
				if code := cmd.ProcessState.ExitCode(); code != want || stdout.Len() != 0 {
					t.Fatalf("exit %d, want %d with %d stdout bytes", code, want, stdout.Len())
				}
			}
			invoke(file, 1)
			var message bytes.Buffer
			invoke(&message, tc.want)
			if !strings.Contains(message.String(), tc.message) || !strings.HasSuffix(message.String(), "\n") {
				t.Fatalf("diagnostic %q", message.String())
			}
		})
	}
}

// incompleteOutput reproduces a truncated report even when the writer fails to return an error.
type incompleteOutput struct {
	missing int
	err     error
}

// Write reports the injected byte count and result without forwarding the report.
func (w incompleteOutput) Write(buf []byte) (int, error) { return len(buf) - w.missing, w.err }

// TestSummaryOutputContract requires complete JSON and a fresh invocation after a broken pipe.
func TestSummaryOutputContract(t *testing.T) {
	t.Parallel()
	path := summaryFixture(t, "pcap/test_dns.pcap")
	for _, tc := range []struct {
		name  string
		fault incompleteOutput
		want  error
	}{
		{"short write", incompleteOutput{missing: 1}, io.ErrShortWrite},
		{"short with cause", incompleteOutput{missing: 1, err: io.ErrClosedPipe}, io.ErrClosedPipe},
		{"complete with error", incompleteOutput{err: io.ErrClosedPipe}, io.ErrClosedPipe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var output io.Writer
			var recovered bytes.Buffer
			test := chaos.Builder{
				Name: "incomplete summary output",
				Faults: []chaos.Fault{{
					Inject:    func() { output = tc.fault },
					Remediate: func() { output = &recovered },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					var diagnostic bytes.Buffer
					code := runSummary(path, "", output, &diagnostic)
					if code != 1 || !strings.Contains(diagnostic.String(), tc.want.Error()) {
						t.Fatalf("summary exit %d, diagnostic %q", code, diagnostic.String())
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					var diagnostic bytes.Buffer
					if code := runSummary(path, "", output, &diagnostic); code != 0 || diagnostic.Len() != 0 || !strings.Contains(recovered.String(), "\"dns_queries\":10") {
						t.Fatalf("exit %d, stdout %q, stderr %q", code, recovered.String(), diagnostic.String())
					}
				}},
			}
			test.Build()(t)
		})
	}
}

// TestArchiveCloseStatus injects a failure after releasing a real archive and checks the next startup.
func TestArchiveCloseStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		terminal error
		want     string
	}{
		{"clean terminal", nil, ""},
		{"failed terminal", io.ErrUnexpectedEOF, "tcpview: unexpected EOF\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			withStubs(t, tc.terminal, nil, func(cli command, _ *tea.Model) {
				closeArchive := cli.closeArchive
				args := []string{"-config", filepath.Join(t.TempDir(), "absent.json")}
				check := func(t *testing.T, status int, message string) {
					t.Helper()
					var stderr bytes.Buffer
					if code := cli.run(args, &stderr); code != status || stderr.String() != message {
						t.Fatalf("archive shutdown exit %d, stderr %q", code, stderr.String())
					}
				}
				test := chaos.Builder{
					Name: "final archive write",
					Faults: []chaos.Fault{{
						Inject: func() {
							cli.closeArchive = func(a *store.Archive) error {
								return errors.Join(closeArchive(a), io.ErrShortWrite)
							}
						},
						Remediate: func() { cli.closeArchive = closeArchive },
					}},
					During: []func(*testing.T){func(t *testing.T) {
						check(t, 1, tc.want+"tcpview: archive: short write\n")
					}},
					After: []func(*testing.T){func(t *testing.T) {
						if tc.terminal != nil {
							check(t, 1, tc.want)
							return
						}
						check(t, 0, "")
					}},
				}
				test.Build()(t)
			})
		})
	}
}

// TestDiagnosticWrites checks short and failed writes without sharing a writer across commands.
func TestDiagnosticWrites(t *testing.T) {
	t.Parallel()
	const repetitions = 16
	const tokenBytes = 256 << 10
	arg := "-" + strings.Repeat("x", tokenBytes)
	for _, tc := range []struct {
		name  string
		fault incompleteOutput
	}{
		{"partial", incompleteOutput{missing: 1}},
		{"partial and error", incompleteOutput{missing: 1, err: io.ErrClosedPipe}},
		{"complete and error", incompleteOutput{err: io.ErrClosedPipe}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cli := newCommand()
			for range repetitions {
				var recovered strings.Builder
				if status := cli.run([]string{arg}, tc.fault); status != 1 {
					t.Fatalf("diagnostic failure returned %d", status)
				}
				if status := cli.run([]string{arg}, &recovered); status != 2 ||
					!strings.HasPrefix(recovered.String(), "flag provided but not defined: "+arg+"\nUsage of tcpview:\n") ||
					!strings.HasSuffix(recovered.String(), "\n") || strings.HasSuffix(recovered.String(), "\n\n") {
					t.Fatalf("diagnostic recovery returned %d with %d bytes", status, recovered.Len())
				}
			}
		})
	}
}
