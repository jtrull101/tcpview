//go:build integration

package remote

import (
	"context"
	"net"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

const (
	linkHelper    = "TCPVIEW_PRIVATE_LINK"
	serverLink    = "tvserver"
	clientLink    = "tvclient"
	serverAddress = "192.0.2.1"
	clientAddress = "192.0.2.2"
	linkPrefix    = "/30"
	linkFD        = 3
)

// privateLink pins only the disposable namespaces created by TestPrivateLink.
type privateLink struct {
	userNS, serverNS, clientNS *os.File
	login                      string
}

// runLinkCommand configures a private interface and surfaces command diagnostics.
func runLinkCommand(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", cmd, err, out)
	}
}

// TestPrivateLink creates both endpoints inside a disposable user namespace and
// passes the listener to the normal user so sshd retains its normal host identity.
func TestPrivateLink(t *testing.T) {
	t.Parallel()
	if os.Getenv(linkHelper) != "1" {
		return
	}
	devices, err := net.Interfaces()
	if err != nil || len(devices) != 1 || devices[0].Flags&net.FlagLoopback == 0 {
		t.Fatal("requires a private network namespace")
	}
	ctx, cancel := context.WithTimeout(t.Context(), liveDeadline)
	defer cancel()
	peer := exec.CommandContext(ctx, "cat")
	peer.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWNET}
	hold, err := peer.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := peer.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := hold.Close(); err != nil {
			t.Error(err)
		}
		if err := peer.Wait(); err != nil {
			t.Error(err)
		}
	}()
	pid := strconv.Itoa(peer.Process.Pid)
	runLinkCommand(t, exec.CommandContext(ctx, "ip", "link", "add", serverLink, "type", "veth", "peer", "name", clientLink, "netns", pid))
	runLinkCommand(t, exec.CommandContext(ctx, "ip", "addr", "add", serverAddress+linkPrefix, "dev", serverLink))
	runLinkCommand(t, exec.CommandContext(ctx, "ip", "link", "set", serverLink, "up"))
	runLinkCommand(t, exec.CommandContext(ctx, "nsenter", "-t", pid, "-n", "ip", "addr", "add", clientAddress+linkPrefix, "dev", clientLink))
	runLinkCommand(t, exec.CommandContext(ctx, "nsenter", "-t", pid, "-n", "ip", "link", "set", clientLink, "up"))
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(serverAddress)})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, listener.Close)
	fd, err := listener.File()
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, fd.Close)
	rights := []int{int(fd.Fd())}
	for _, path := range []string{"/proc/self/ns/user", "/proc/self/ns/net", "/proc/" + pid + "/ns/net"} {
		ns, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer testsupport.Cleanup(t, ns.Close)
		rights = append(rights, int(ns.Fd()))
	}
	if err := unix.Sendmsg(linkFD, []byte{1}, unix.UnixRights(rights...), nil, 0); err != nil {
		t.Fatal(err)
	}
}

// openPrivateLink imports a TCP listener and namespace handles from a short-lived helper.
func openPrivateLink(t *testing.T, ctx context.Context, binaryPath string) (*net.TCPListener, *privateLink) {
	t.Helper()
	identity, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, func() error { return unix.Close(pair[0]) })
	control := os.NewFile(uintptr(pair[1]), "link-control")
	defer testsupport.Cleanup(t, control.Close)
	cmd := exec.CommandContext(ctx, "unshare", "--user", "--map-root-user", "--net", binaryPath, "-test.run=^TestPrivateLink$")
	cmd.Env = append(os.Environ(), linkHelper+"=1")
	cmd.ExtraFiles = []*os.File{control}
	runLinkCommand(t, cmd)
	const handles = 4
	data := make([]byte, unix.CmsgSpace(handles*4))
	_, n, _, _, err := unix.Recvmsg(pair[0], make([]byte, 1), data, unix.MSG_CMSG_CLOEXEC|unix.MSG_DONTWAIT)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := unix.ParseSocketControlMessage(data[:n])
	if err != nil || len(messages) != 1 {
		t.Fatalf("control message: %v", err)
	}
	fds, err := unix.ParseUnixRights(&messages[0])
	if err != nil || len(fds) != handles {
		t.Fatalf("link descriptors: %v", err)
	}
	files := make([]*os.File, handles)
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "private-link")
		t.Cleanup(func() {
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		})
		files[i] = f
	}
	listener, err := net.FileListener(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return listener.(*net.TCPListener), &privateLink{files[1], files[2], files[3], identity.Username}
}

// command joins the fixture's user namespace and one of its two network namespaces.
func (l *privateLink) command(ctx context.Context, endpoint *os.File, args ...string) *exec.Cmd {
	// Root mapping disables setgroups. Keep the caller’s credentials when joining.
	cmd := exec.CommandContext(ctx, "nsenter", append([]string{"--preserve-credentials", "--user=/proc/self/fd/3", "--net=/proc/self/fd/4"}, args...)...)
	cmd.ExtraFiles = []*os.File{l.userNS, endpoint}
	return cmd
}
