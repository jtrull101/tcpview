//go:build integration

package ui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

var offlineReadOnly = flag.Bool("offline-readonly", false, "require a private read-only fixture mount")
var offlineExecutable = flag.String("offline-executable", "", "test a prebuilt tcpview executable instead of building one")

// offlineBinary builds a private executable unless the caller supplied one.
func offlineBinary(t *testing.T) string {
	t.Helper()
	binary := *offlineExecutable
	if binary == "" {
		binary = filepath.Join(t.TempDir(), "tcpview")
		if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "../..").CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, output)
		}
	}
	return binary
}

// TestOfflineTerminal drives the compiled CLI through real key decoding and rendered responses.
func TestOfflineTerminal(t *testing.T) {
	t.Parallel()
	executable := offlineBinary(t)
	root, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/gopacket/gopacket").Output()
	if err != nil {
		t.Fatal(err)
	}
	const big = "pcapgo/tests/be/test001.pcapng"
	const little = "pcapgo/tests/le/test001.pcapng"
	const udpQuery = "proto=udp dport=67"
	for _, tc := range []struct {
		name, path, query, total, matches string
		version12                         binary.ByteOrder
		terminated                        bool
	}{
		{"PCAP", "pcap/test_ethernet.pcap", "proto=tcp dport=80", "10", "5", nil, false},
		{"PCAPNG big endian", big, udpQuery, "4", "2", nil, false},
		{"PCAPNG little endian", little, udpQuery, "4", "2", nil, false},
		{"PCAPNG 1.2 big", big, udpQuery, "4", "2", binary.BigEndian, false},
		{"PCAPNG 1.2 little", little, udpQuery, "4", "2", binary.LittleEndian, false},
		{"PCAPNG terminated big", big, terminatedFilter, "4", "2", nil, true},
		{"PCAPNG terminated little", little, terminatedFilter, "4", "2", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			original, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), tc.path))
			if err != nil {
				t.Fatal(err)
			}
			if tc.version12 != nil {
				const minorOffset, compatibleMinor = 14, 2
				tc.version12.PutUint16(original[minorOffset:], compatibleMinor)
			}
			if tc.terminated {
				terminateFixtureName(t, original)
			}
			for _, truncated := range []bool{false, true} {
				name, data := "browse", original
				if truncated {
					name, data = "truncated", original[:len(original)-1]
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					dir := t.TempDir()
					path := filepath.Join(dir, "saved traffic")
					writeOfflineFixture(t, path, data)
					watchReadOnlyDirectory(t, dir)
					if truncated {
						rejectOfflineInput(t, executable, path, tc.total)
					} else {
						driveOfflineTerminal(t, executable, path, tc.query, tc.total, tc.matches)
					}
					after, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(after, data) {
						t.Fatalf("input changed or unavailable: %v", err)
					}
					if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
						t.Fatalf("unexpected files %v: %v", files, err)
					}
				})
			}
		})
	}
}

// offlineCommand runs in the fixture directory so incidental relative writes are detectable.
func offlineCommand(ctx context.Context, executable, path string) *exec.Cmd {
	return offlineCommandIn(ctx, executable, path, filepath.Dir(path))
}

// offlineCommandIn optionally mounts the source read-only before entering the requested working directory.
func offlineCommandIn(ctx context.Context, executable, path, cwd string) *exec.Cmd {
	dir := filepath.Dir(path)
	args := []string{"-read", path, "-archive-dir", filepath.Join(dir, "archive")}
	if *offlineReadOnly {
		const mountFixture = `dir=$1
dest=$2
shift 2
cd /
mount -o bind,ro "$dir" "$dir"
cd "$dest"
findmnt -rn -M "$dir" -O ro >/dev/null || { echo "expected read-only fixture mount" >&2; exit 1; }
exec "$@"`
		args = append([]string{"--user", "--map-root-user", "--mount", "--propagation", "private",
			"sh", "-ec", mountFixture, "offline", dir, cwd, executable}, args...)
		executable = "unshare"
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = cwd
	return cmd
}

// rejectOfflineInput verifies that a damaged final record fails before terminal startup.
func rejectOfflineInput(t *testing.T, executable, path, record string) {
	t.Helper()
	dir := filepath.Dir(path)
	ctx, cancel := context.WithTimeout(t.Context(), terminalTimeout)
	defer cancel()
	cmd := offlineCommand(ctx, executable, path)
	cmd.Env = append(os.Environ(), "HOME="+dir)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(out) != 0 {
		t.Fatalf("expected rejection with empty stdout, got %q and %v", out, err)
	}
	want := "tcpview: capture: index record " + record + ": "
	if !bytes.HasPrefix(exit.Stderr, []byte(want)) {
		t.Fatalf("expected diagnostic starting with %q, got %q", want, exit.Stderr)
	}
}

// driveOfflineTerminal waits for each screen update before issuing the next key sequence.
func driveOfflineTerminal(t *testing.T, binary, path, query, total, matches string) {
	t.Helper()
	dir := filepath.Dir(path)
	controller, terminal := terminalPair(t)
	ctx, cancel := context.WithTimeout(t.Context(), terminalTimeout)
	defer cancel()
	if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
		t.Fatal(err)
	}
	cmd := offlineCommand(ctx, binary, path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal, terminal, terminal
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "HOME="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if t.Failed() {
			cancel()
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("browser exit: %v", err)
		}
	}()
	reader := bufio.NewReaderSize(controller, bufio.MaxScanTokenSize)
	for _, step := range []struct{ keys, marker string }{
		{"", "1 of " + total + " matches"},
		{"/", "enter apply"},
		{query + "\r", "1 of " + matches + " matches"},
		{"j", "2 of " + matches + " matches"},
		{"\r", "tcpview - packet detail"},
		{"q", "2 of " + matches + " matches"},
		{"d", "Selection dashboard • " + matches + " frames"},
		{"q", "2 of " + matches + " matches"},
		{"/", "enter apply"},
		{"\x15dport=65534\r", "0 of 0 matches"},
	} {
		if step.keys != "" {
			if _, err := controller.WriteString(step.keys); err != nil {
				t.Fatal(err)
			}
		}
		if err := awaitTerminalFrame(reader, step.marker); err != nil {
			t.Fatalf("waiting for %q: %v", step.marker, err)
		}
	}
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(err)
	}

}

// writeOfflineFixture waits for the final writable close before the read-only watch starts.
// A concurrent fork can retain the writer until exec, even after WriteFile returns.
func writeOfflineFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	events := os.NewFile(uintptr(fd), "fixture-close")
	defer testsupport.Cleanup(t, events.Close)
	if _, err := unix.InotifyAddWatch(fd, filepath.Dir(path), unix.IN_CLOSE_WRITE); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0400); err != nil {
		t.Fatal(err)
	}
	if err := events.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
		t.Fatal(err)
	}
	var event [unix.SizeofInotifyEvent + unix.NAME_MAX + 1]byte
	n, err := events.Read(event[:])
	if err != nil {
		t.Fatal(err)
	}
	const maskOffset = 4
	if n < unix.SizeofInotifyEvent || binary.NativeEndian.Uint32(event[maskOffset:]) != unix.IN_CLOSE_WRITE || string(bytes.TrimRight(event[unix.SizeofInotifyEvent:n], "\x00")) != filepath.Base(path) {
		t.Fatalf("unexpected fixture close %x", event[:n])
	}
}

// watchReadOnlyDirectory detects transient writes that a final directory listing misses.
func watchReadOnlyDirectory(t *testing.T, dir string) {
	t.Helper()
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(fd); err != nil {
			t.Error(err)
		}
	})
	const mutations = unix.IN_MODIFY | unix.IN_ATTRIB | unix.IN_CLOSE_WRITE |
		unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF
	if _, err := unix.InotifyAddWatch(fd, dir, mutations); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The child has exited. Any queued event, including watch loss, fails the check.
		var event [unix.SizeofInotifyEvent + unix.NAME_MAX + 1]byte
		n, err := unix.Read(fd, event[:])
		if err == nil {
			t.Errorf("unexpected filesystem activity in %s: %x", dir, event[:n])
		} else if err != unix.EAGAIN {
			t.Error(err)
		}
	})
}
