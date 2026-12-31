//go:build integration

package remote

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestLocalTcpdumpDiscovery exercises the actual tcpdump listing without requiring an SSH server.
func TestLocalTcpdumpDiscovery(t *testing.T) {
	t.Parallel()
	got, err := ListInterfaces(Options{
		Host: "localhost",
		cmdFactory: func() *exec.Cmd {
			return exec.Command("tcpdump", "-D")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("tcpdump reported no usable devices")
	}
	for _, device := range got {
		if device.Name == "" {
			t.Fatal("empty interface name")
		}
	}
}

// TestSSHDiscoveryDeadline verifies that OpenSSH closes its socket when the server withholds its banner.
func TestSSHDiscoveryDeadline(t *testing.T) {
	t.Parallel()
	const budget = time.Second
	const watchdog = 5 * time.Second
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, listener.Close)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	banner := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			banner <- err.Error()
			return
		}
		if err := conn.SetReadDeadline(time.Now().Add(watchdog)); err != nil {
			banner <- errors.Join(err, conn.Close()).Error()
			return
		}
		data, err := io.ReadAll(conn)
		if err := errors.Join(err, conn.Close()); err != nil {
			banner <- err.Error()
			return
		}
		banner <- string(data)
	}()
	opts := Options{Host: "127.0.0.1", cmdFactory: func() *exec.Cmd {
		return exec.Command("ssh", "-F", os.DevNull, "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-p", port, "127.0.0.1", "tcpdump", "-D")
	}}
	start := time.Now()
	got, err := listInterfaces(opts, budget)
	if !errors.Is(err, context.DeadlineExceeded) || got != nil || time.Since(start) >= watchdog {
		t.Fatalf("expected discovery deadline, got %v, %v", got, err)
	}
	select {
	case line := <-banner:
		if !strings.HasPrefix(line, "SSH-2.0-") {
			t.Fatalf("expected SSH banner and clean disconnect, got %q", line)
		}
	case <-time.After(watchdog):
		t.Fatal("SSH client never connected or failed to disconnect")
	}
}
