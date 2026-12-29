package remote

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

const helperEnv = "TCPVIEW_REMOTE_TEST_HELPER"

// helperCmd starts a portable stand-in for the remote command.
func helperCmd(mode string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], append([]string{"--", mode}, args...)...)
	cmd.Env = append(os.Environ(), helperEnv+"=1")
	return cmd
}

// TestMain dispatches subprocesses before the test runner can write to the capture stream.
func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) != "1" || len(os.Args) < 2 || os.Args[1] != "--" {
		os.Exit(m.Run())
	}
	args := os.Args[1:]
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "helper: no mode")
		os.Exit(2)
	}
	mode, args := args[1], args[2:]

	switch mode {
	case "cat", "stream": // cat FILE: stream a file to stdout, like tcpdump -w -
		f, err := os.Open(args[0])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		_, _ = io.Copy(os.Stdout, f)
		if mode == "stream" {
			_, _ = io.Copy(io.Discard, os.Stdin)
		}
		os.Exit(0)
	case "fail": // exit 1 without output
		os.Exit(1)
	case "blocked-list":
		if _, err := fmt.Fprintln(os.Stdout, "1.partial"); err != nil {
			os.Exit(1)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "script": // script STDOUT_FILE STDERR_TEXT CODE
		if b, err := os.ReadFile(args[0]); err == nil {
			_, _ = os.Stdout.Write(b)
		}
		fmt.Fprint(os.Stderr, args[1])
		code, _ := strconv.Atoi(args[2])
		os.Exit(code)
	case "ssh": // ssh HOST ARGS...: run ARGS like the real client does
		// ssh joins everything after the host with spaces and runs it
		// under the remote user's shell; SSH_CONNECTION comes from the
		// fake "sshd" side (the test's environment).
		cmd := exec.Command("sh", "-c", strings.Join(args[1:], " "))
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				os.Exit(exit.ExitCode())
			}
			os.Exit(1)
		}
		os.Exit(0)
	}
	fmt.Fprintf(os.Stderr, "helper: unknown mode %q\n", mode)
	os.Exit(2)
}

// requireSh skips tests that exercise the remote shell script itself:
// they need a POSIX sh, as the remote host has. Linux and macOS always
// have one, as do GitHub's Windows runners (Git's sh.exe).
func requireSh(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no POSIX sh on this machine to stand in for the remote shell")
	}
}
