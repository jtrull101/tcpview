//go:build integration

package remote

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const (
	liveBurst    = 2048
	livePayload  = 256
	liveDeadline = 20 * time.Second
)

// TestPrivateDump is the forced SSH command. Descriptor 3 carries only pcap data.
func TestPrivateDump(t *testing.T) {
	t.Parallel()
	if os.Getenv("TCPVIEW_PRIVATE_DUMP") != "1" {
		return
	}
	devices, err := net.Interfaces()
	if err != nil || len(devices) != 1 || devices[0].Name != "lo" || devices[0].Flags&net.FlagLoopback == 0 {
		t.Fatal("requires private loopback")
	}
	target, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, target.Close)
	address := target.LocalAddr().(*net.UDPAddr)
	sender, err := net.DialUDP("udp4", nil, address)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, sender.Close)
	stream := os.NewFile(3, "capture")
	defer testsupport.Cleanup(t, stream.Close)
	ctx, cancel := context.WithTimeout(t.Context(), liveDeadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tcpdump", "-Z", "root", "-i", "lo", "-B", "8192", "-U", "-w", "-", "udp", "dst", "port", strconv.Itoa(address.Port))
	cmd.Stdout = stream
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// sshd closes the session input on disconnect. Stop tcpdump only then.
	stopped := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, os.Stdin)
		stopped <- errors.Join(err, cmd.Process.Signal(os.Interrupt))
	}()
	scanner := bufio.NewScanner(stderr)
	sent := false
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Fprintln(os.Stderr, line)
		if strings.Contains(line, "listening on lo") {
			sent = true
			var payload [livePayload]byte
			for i := range liveBurst {
				binary.BigEndian.PutUint32(payload[livePayload-4:], uint32(i))
				if _, err := sender.Write(payload[:]); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil || !sent {
		t.Fatalf("private capture: %v", err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

// sshResponses drops replies after injection while leaving the authenticated TCP stream open.
type sshResponses struct {
	socket    *net.TCPConn
	blocked   atomic.Bool
	discarded atomic.Int64
}

// Write relays the SSH server output until the fault starts.
func (r *sshResponses) Write(data []byte) (int, error) {
	if r.blocked.Load() {
		r.discarded.Add(int64(len(data)))
		return len(data), nil
	}
	return r.socket.Write(data)
}

// acceptSSH serves one authenticated inetd connection and retains the TCP socket for fault injection.
func acceptSSH(t *testing.T, listener *net.TCPListener, pair testSSH, silent bool) *sshResponses {
	t.Helper()
	conn, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testsupport.Cleanup(t, conn.Close) })
	fd, err := conn.File()
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, fd.Close)
	ctx, cancel := context.WithTimeout(context.Background(), liveDeadline)
	t.Cleanup(cancel)
	server := exec.CommandContext(ctx, pair.server, "-i", "-e", "-f", pair.config)
	server.Stdin, server.Stdout, server.Stderr = fd, fd, os.Stderr
	responses := &sshResponses{socket: conn}
	if silent {
		server.Stdout = responses
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Wait(); err != nil {
			// OpenSSH reports an ungraceful transport close as 255.
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 255 {
				t.Errorf("sshd: %v", err)
			}
		}
	})
	return responses
}

// verifyBurst requires ordered packets from the current session and the exact accumulated gap count.
func verifyBurst(t *testing.T, ctx context.Context, s *SSH, gaps uint64) {
	t.Helper()
	for i := range liveBurst {
		select {
		case p, ok := <-s.Packets():
			if !ok || len(p.Raw) < livePayload || binary.BigEndian.Uint32(p.Raw[len(p.Raw)-4:]) != uint32(i) {
				t.Fatalf("missing or reordered packet %d", i)
			}
		case err := <-s.Errors():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatalf("packet %d: %v", i, ctx.Err())
		}
	}
	if streaming, got := s.StreamStatus(); !streaming || got != gaps {
		t.Fatalf("streaming %t gaps %d want %d", streaming, got, gaps)
	}
}

// interruption identifies which part of the SSH transport fails.
type interruption uint8

const (
	halfClose interruption = iota
	silentReplies
	linkDown
)

// TestLiveSSHInterruption interrupts a real TCP session while tcpdump captures synthetic datagrams.
func TestLiveSSHInterruption(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		fault interruption
	}{{"TCP half-close", halfClose}, {"silent replies", silentReplies}, {"private link down", linkDown}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runSSHInterruption(t, tc.fault)
		})
	}
}

// runSSHInterruption verifies the outage signal and a fresh burst on the same capture source.
func runSSHInterruption(t *testing.T, fault interruption) {
	t.Helper()
	binaryPath, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := "env TCPVIEW_PRIVATE_DUMP=1 unshare --user --map-root-user --net sh -ec " + shellQuote("ip link set dev lo up; exec "+shellQuote(binaryPath)+" -test.run=^TestPrivateDump$ -test.timeout=25s") + " 3>&1 1>&2"
	pair := newTestSSH(t, command)
	ctx, cancel := context.WithTimeout(t.Context(), liveDeadline)
	defer cancel()
	var listener *net.TCPListener
	var link *privateLink
	if fault == linkDown {
		listener, link = openPrivateLink(t, ctx, binaryPath)
		runLinkCommand(t, link.command(ctx, link.clientNS, "ip", "route", "get", serverAddress))
		pair.args = append(pair.args, "-l", link.login)
	} else {
		listener, err = net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
	}
	defer testsupport.Cleanup(t, listener.Close)
	host := listener.Addr().(*net.TCPAddr).IP.String()
	deadline, _ := ctx.Deadline()
	if err := listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	input, hold, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, input.Close)
	defer testsupport.Cleanup(t, hold.Close)
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if fault != halfClose {
		pair.args = append(pair.args, "-o", "ServerAliveInterval=1", "-o", "ServerAliveCountMax=2")
	}
	factory := func() *exec.Cmd {
		args := append(pair.args, "-o", "HostKeyAlias=replay", "-p", port, host, "tcpdump")
		var client *exec.Cmd
		if link != nil {
			client = link.command(ctx, link.clientNS, append([]string{"ssh"}, args...)...)
		} else {
			client = exec.CommandContext(ctx, "ssh", args...)
		}
		client.Env = append(os.Environ(), "LC_ALL=C")
		client.Stdin = input
		return client
	}
	s, err := New(Options{Host: host, Iface: "lo", cmdFactory: factory, Backoff: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, s.Close)
	first := acceptSSH(t, listener, pair, fault == silentReplies)
	verifyBurst(t, ctx, s, 0)
	var interrupted time.Time
	run := chaos.Builder{Name: "interrupt authenticated SSH capture", Faults: []chaos.Fault{{
		Inject: func() {
			interrupted = time.Now()
			if link != nil {
				runLinkCommand(t, link.command(ctx, link.serverNS, "ip", "link", "set", serverLink, "down"))
				return
			}
			if fault == silentReplies {
				first.blocked.Store(true)
				return
			}
			if err := first.socket.CloseWrite(); err != nil {
				t.Fatal(err)
			}
		},
		Remediate: func() {
			if link != nil {
				runLinkCommand(t, link.command(ctx, link.serverNS, "ip", "link", "set", serverLink, "up"))
			}
			first.blocked.Store(false)
			acceptSSH(t, listener, pair, false)
		},
	}},
		During: []func(*testing.T){func(t *testing.T) {
			select {
			case err := <-s.Errors():
				if err == nil {
					t.Fatal("missing transport error")
				}
				if fault != halfClose && !strings.Contains(err.Error(), "not responding") {
					t.Fatalf("expected keepalive timeout, got %v", err)
				}
				if fault == silentReplies && first.discarded.Load() == 0 {
					t.Fatalf("expected keepalive timeout after discarded responses, got %d bytes and %v", first.discarded.Load(), err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if live, gaps := s.StreamStatus(); live || gaps != 1 {
				t.Fatalf("during outage %t %d", live, gaps)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) { verifyBurst(t, ctx, s, 1) }},
	}.Build()
	run(t)
	t.Logf("verified %d frames per session, interruption through final recovered frame %s", liveBurst, time.Since(interrupted))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if live, gaps := s.StreamStatus(); live || gaps != 1 {
		t.Fatalf("after close %t %d", live, gaps)
	}
}
