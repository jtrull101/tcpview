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

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/pcapgo"
	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

var offlineReadOnly = flag.Bool("offline-readonly", false, "require a private read-only fixture mount")
var offlineExecutable = flag.String("offline-executable", "", "test a prebuilt tcpview executable instead of building one")

// offlineBinary resolves a staged executable or private build before the browser changes directories.
func offlineBinary(t *testing.T, binary string) string {
	t.Helper()
	if binary == "" {
		binary = filepath.Join(t.TempDir(), "tcpview")
		cmd := exec.CommandContext(t.Context(), "go", "build", "-o")
		cmd.Args = append(cmd.Args, binary, "../..")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, output)
		}
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := testsupport.StagedPath(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// TestOfflineTerminal drives the compiled CLI through real key decoding and rendered responses.
func TestOfflineTerminal(t *testing.T) {
	t.Parallel()
	executable := offlineBinary(t, *offlineExecutable)
	t.Run("relative executable", func(t *testing.T) {
		t.Parallel()
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		relative, err := filepath.Rel(cwd, executable)
		if err != nil {
			t.Fatal(err)
		}
		staged := offlineBinary(t, "./"+relative)
		if !filepath.IsAbs(staged) || staged != executable {
			t.Fatalf("staged executable path %q, want %q", staged, executable)
		}
		const name = "truncated"
		dir := writeOfflineFixture(t, name, []byte{0x0a})
		watchReadOnlyDirectory(t, dir.Name())
		rejectOfflineInput(t, staged, filepath.Join(dir.Name(), name), "1")
	})
	t.Run("symlink executable", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		nested := filepath.Join(dir, "nested")
		child := filepath.Join(nested, "child")
		if err := os.MkdirAll(child, 0700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link")
		if err := os.Symlink(child, link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(executable, filepath.Join(nested, "tcpview")); err != nil {
			t.Fatal(err)
		}
		// Joining would strip the parent step before the kernel resolves link.
		if staged := offlineBinary(t, link+"/../tcpview"); staged != executable {
			t.Fatalf("symlink selected %q, want %q", staged, executable)
		}
	})
	root, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/gopacket/gopacket").Output()
	if err != nil {
		t.Fatal(err)
	}
	fixtures, err := os.OpenRoot(strings.TrimSpace(string(root)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, fixtures.Close) })
	fromModule := func(name string) func(*testing.T) []byte {
		return func(t *testing.T) []byte {
			t.Helper()
			data, err := fixtures.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
	big := fromModule("pcapgo/tests/be/test001.pcapng")
	little := fromModule("pcapgo/tests/le/test001.pcapng")
	ethernet := fromModule("pcap/test_ethernet.pcap")
	large := func(t *testing.T) []byte { return largeClassicTerminal(t, ethernet(t)) }
	const tcpQuery = "proto=tcp dport=80"
	const udpQuery = "proto=udp dport=67"
	for _, tc := range []struct {
		name                  string
		input                 func(*testing.T) []byte
		query, total, matches string
		version12             binary.ByteOrder
		terminated            bool
	}{
		{"PCAP", ethernet, tcpQuery, "10", "5", nil, false},
		{"PCAP large", large, tcpQuery, "3", "2", nil, false},
		{"PCAPNG big endian", big, udpQuery, "4", "2", nil, false},
		{"PCAPNG little endian", little, udpQuery, "4", "2", nil, false},
		{"PCAPNG 1.2 big", big, udpQuery, "4", "2", binary.BigEndian, false},
		{"PCAPNG 1.2 little", little, udpQuery, "4", "2", binary.LittleEndian, false},
		{"PCAPNG terminated big", big, terminatedFilter, "4", "2", nil, true},
		{"PCAPNG terminated little", little, terminatedFilter, "4", "2", nil, true},
		{"PCAPNG large", largeTerminalCapture, "iface=bulk", "3", "2", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			original := tc.input(t)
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
					const filename = "saved traffic"
					dir := writeOfflineFixture(t, filename, data)
					path := filepath.Join(dir.Name(), filename)
					watchReadOnlyDirectory(t, dir.Name())
					if truncated {
						rejectOfflineInput(t, executable, path, tc.total)
					} else {
						driveOfflineTerminal(t, executable, path, tc.query, tc.total, tc.matches)
					}
					after, err := dir.ReadFile(filename)
					if err != nil || !bytes.Equal(after, data) {
						t.Fatalf("input changed or unavailable: %v", err)
					}
					if files, err := os.ReadDir(dir.Name()); err != nil || len(files) != 1 {
						t.Fatalf("unexpected files %v: %v", files, err)
					}
				})
			}
		})
	}
}

const (
	pastTerminalCutoff   = 256<<10 + 1
	maximumTerminalFrame = 16 << 20
)

// largeClassicTerminal pads a known TCP frame on either side of a short, unrelated record.
func largeClassicTerminal(t *testing.T, ethernet []byte) []byte {
	t.Helper()
	source, err := pcapgo.NewReader(bytes.NewReader(ethernet))
	if err != nil {
		t.Fatal(err)
	}
	tcp, _, err := source.ReadPacketData()
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	writer := pcapgo.NewWriterNanos(&data)
	if err := writer.WriteFileHeader(maximumTerminalFrame, source.LinkType()); err != nil {
		t.Fatal(err)
	}
	for i, size := range [...]int{pastTerminalCutoff, 1, maximumTerminalFrame} {
		body := make([]byte, size)
		if size > 1 {
			copy(body, tcp)
			body[len(body)-1] = 0x53
		}
		info := gopacket.CaptureInfo{
			Timestamp:     time.Unix(1, int64(i)+1),
			CaptureLength: size,
			Length:        size,
		}
		if err := writer.WritePacket(info, body); err != nil {
			t.Fatal(err)
		}
	}
	return data.Bytes()
}

// largeTerminalCapture exports an enhanced frame, an unrelated packet and a maximum untimed match.
func largeTerminalCapture(t *testing.T) []byte {
	t.Helper()
	const (
		bulk = "bulk"
		name = "large.pcapng"
	)
	frames := []store.Packet{
		{Iface: bulk, Time: time.Unix(1, 0), Length: pastTerminalCutoff, Raw: bytes.Repeat([]byte{0x31}, pastTerminalCutoff)},
		{Iface: "other", Time: time.Unix(2, 0), Length: 1, Raw: []byte{1}},
		{Iface: bulk, Length: maximumTerminalFrame, Raw: bytes.Repeat([]byte{0x53}, maximumTerminalFrame)},
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, root.Close)
	path := filepath.Join(root.Name(), name)
	if result, err := export.WritePcapNG(path, frames); err != nil || result.Packets != len(frames) {
		t.Fatalf("large terminal export %+v: %v", result, err)
	}
	file, err := capture.OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	for i, want := range frames {
		got, err := file.Packet(i)
		if err != nil || got.Iface != want.Iface || got.Length != want.Length || !got.Time.Equal(want.Time) || !bytes.Equal(got.Raw, want.Raw) {
			t.Fatalf("large terminal frame %d changed: %v", i, err)
		}
	}
	data, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// offlineCommand runs in the fixture directory so incidental relative writes are detectable.
func offlineCommand(ctx context.Context, executable, path string) *exec.Cmd {
	return offlineCommandIn(ctx, executable, path, filepath.Dir(path))
}

// offlineCommandIn optionally mounts the source read-only before entering the requested working directory.
func offlineCommandIn(ctx context.Context, executable, path, cwd string) *exec.Cmd {
	dir := filepath.Dir(path)
	var cmd *exec.Cmd
	if *offlineReadOnly {
		const mountFixture = `dir=$1
dest=$2
shift 2
cd /
mount -o bind,ro "$dir" "$dir"
cd "$dest"
findmnt -rn -M "$dir" -O ro >/dev/null || { echo "expected read-only fixture mount" >&2; exit 1; }
exec "$@"`
		cmd = exec.CommandContext(ctx, "unshare", "--user", "--map-root-user", "--mount", "--propagation", "private",
			"sh", "-ec", mountFixture, "offline")
		// The mount script consumes the two directories as positional arguments before exec.
		cmd.Args = append(cmd.Args, dir, cwd, executable)
	} else {
		cmd = exec.CommandContext(ctx, executable)
	}
	cmd.Args = append(cmd.Args, "-read", path, "-archive-dir", filepath.Join(dir, "archive"))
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
func writeOfflineFixture(t *testing.T, name string, data []byte) *os.Root {
	t.Helper()
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, dir.Close) })
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	events := os.NewFile(uintptr(fd), "fixture-close")
	defer testsupport.Cleanup(t, events.Close)
	if _, err := unix.InotifyAddWatch(fd, dir.Name(), unix.IN_CLOSE_WRITE); err != nil {
		t.Fatal(err)
	}
	if err := dir.WriteFile(name, data, 0400); err != nil {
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
	if n < unix.SizeofInotifyEvent || binary.NativeEndian.Uint32(event[maskOffset:]) != unix.IN_CLOSE_WRITE || string(bytes.TrimRight(event[unix.SizeofInotifyEvent:n], "\x00")) != name {
		t.Fatalf("unexpected fixture close %x", event[:n])
	}
	return dir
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
