package remote

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// buildPcapFile writes n synthetic TCP packets to a pcap file on disk and
// returns its path, standing in for "a remote machine's tcpdump output"
// without needing a real SSH session or remote host.
func buildPcapFile(t *testing.T, n int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "capture.pcap")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create pcap file: %v", err)
	}
	defer testsupport.Cleanup(t, f.Close)

	w := pcapgo.NewWriter(f)
	if err := w.WriteFileHeader(65536, layers.LinkTypeEthernet); err != nil {
		t.Fatalf("write pcap header: %v", err)
	}

	eth := &layers.Ethernet{
		SrcMAC: net.HardwareAddr{0, 1, 2, 3, 4, 5}, DstMAC: net.HardwareAddr{6, 7, 8, 9, 10, 11},
		EthernetType: layers.EthernetTypeIPv4,
	}
	ip := &layers.IPv4{Version: 4, TTL: 64, Protocol: layers.IPProtocolTCP,
		SrcIP: net.ParseIP("10.1.1.1").To4(), DstIP: net.ParseIP("10.1.1.2").To4()}
	tcp := &layers.TCP{SrcPort: 2222, DstPort: 80, SYN: true}
	_ = tcp.SetNetworkLayerForChecksum(ip)

	buf := gopacket.NewSerializeBuffer()
	opts := gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}
	for i := 0; i < n; i++ {
		if err := buf.Clear(); err != nil {
			t.Fatalf("clear buffer: %v", err)
		}
		if err := gopacket.SerializeLayers(buf, opts, eth, ip, tcp); err != nil {
			t.Fatalf("serialize packet %d: %v", i, err)
		}
		ci := gopacket.CaptureInfo{Timestamp: time.Now(), CaptureLength: len(buf.Bytes()), Length: len(buf.Bytes())}
		if err := w.WritePacket(ci, buf.Bytes()); err != nil {
			t.Fatalf("write packet %d: %v", i, err)
		}
	}
	return path
}

func catFactory(path string) func() *exec.Cmd {
	return func() *exec.Cmd { return helperCmd("cat", path) }
}

// failFactory avoids reloading the instrumented test binary on every rapid
// reconnect. Keep the portable subprocess for hosts without POSIX false.
func failFactory() func() *exec.Cmd {
	if path, err := exec.LookPath("false"); err == nil {
		return func() *exec.Cmd { return exec.Command(path) }
	}
	return func() *exec.Cmd { return helperCmd("fail") }
}

func collectPackets(t *testing.T, s *SSH, want int, timeout time.Duration) int {
	t.Helper()
	got := 0
	deadline := time.After(timeout)
	for got < want {
		select {
		case _, ok := <-s.Packets():
			if !ok {
				return got
			}
			got++
		case <-deadline:
			t.Fatalf("timed out after collecting %d/%d packets", got, want)
		}
	}
	return got
}

// awaitFailures requires each reconnect to report an actual command failure.
func awaitFailures(t *testing.T, s *SSH, count int) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for i := range count {
		select {
		case err, ok := <-s.Errors():
			if !ok || err == nil {
				t.Fatalf("stream ended after %d of %d failures", i, count)
			}
			if !errors.Is(err, io.EOF) {
				t.Fatalf("expected empty command output on attempt %d, got %v", i+1, err)
			}
		case <-deadline:
			t.Fatalf("received %d of %d failures before deadline", i, count)
		}
	}
}

// --- positive ---

func TestSSH_DecodesPacketsFromFakeRemoteCommand(t *testing.T) {
	t.Parallel()
	path := buildPcapFile(t, 5)
	s, err := New(Options{Host: "fake-host", Iface: "eth0", cmdFactory: catFactory(path)})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	defer testsupport.Cleanup(t, s.Close)

	n := collectPackets(t, s, 5, 5*time.Second)
	if n != 5 {
		t.Fatalf("collected %d packets, want 5", n)
	}
}

func TestSSH_RecordsRemoteLinkType(t *testing.T) {
	t.Parallel()
	s, err := New(Options{Host: "fake-host", Iface: "eth0", cmdFactory: catFactory(buildPcapFile(t, 1))})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	defer testsupport.Cleanup(t, s.Close)
	select {
	case p := <-s.Packets():
		if !p.HasLinkType || p.LinkType != uint16(layers.LinkTypeEthernet) {
			t.Fatalf("link type = %d (known=%v), want the remote stream's Ethernet", p.LinkType, p.HasLinkType)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no packet from the fake remote")
	}
}

// --- negative ---

func TestSSH_MissingHostErrors(t *testing.T) {
	t.Parallel()
	_, err := New(Options{Iface: "eth0"})
	if err == nil {
		t.Fatal("New() with empty Host returned no error")
	}
}

// optionLikeHosts would be parsed by ssh as options, not as a destination:
// -oProxyCommand=... runs an arbitrary local command.
var optionLikeHosts = []struct{ name, host string }{
	{"proxy command option", "-oProxyCommand=touch pwned"},
	{"bare dash", "-"},
	{"verbose flag", "-v"},
	{"user prefix is still an option", "-lroot"},
}

func TestSSH_OptionLikeHostIsRejected(t *testing.T) {
	t.Parallel()
	for _, tc := range optionLikeHosts {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// A local failing command keeps a regression from contacting a host.
			s, err := New(Options{Host: tc.host, Iface: "eth0", cmdFactory: failFactory()})
			if err == nil {
				_ = s.Close()
				t.Fatalf("New() accepted host %q, which ssh would parse as an option", tc.host)
			}
			if !strings.Contains(err.Error(), "must not start with") {
				t.Fatalf("New() error = %q, want it to say the host must not start with '-'", err)
			}
		})
	}
}

func TestSSH_MissingIfaceErrors(t *testing.T) {
	t.Parallel()
	_, err := New(Options{Host: "fake-host"})
	if err == nil {
		t.Fatal("New() with empty Iface returned no error")
	}
}

func TestSSH_CommandFailureIncludesRemoteStderr(t *testing.T) {
	t.Parallel()
	// Mirrors a real "remote tcpdump lacks CAP_NET_RAW" failure: the
	// process exits having written a diagnostic to stderr but produced no
	// pcap data at all. Found via a real end-to-end test against an
	// actual (locally-permission-denied) SSH target: the error reported
	// used to be an opaque "pcap header: EOF" with the actual reason
	// silently discarded.
	s, err := New(Options{
		Host: "fake-host", Iface: "eth0",
		cmdFactory: func() *exec.Cmd {
			return helperCmd("script", "", "tcpdump: eth0: permission denied\n", "1")
		},
		Backoff: time.Hour, MaxBackoff: time.Hour, // only need the first attempt
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	defer testsupport.Cleanup(t, s.Close)

	select {
	case e, ok := <-s.Errors():
		if !ok {
			t.Fatal("Errors() channel closed before reporting a failure")
		}
		if !strings.Contains(e.Error(), "permission denied") {
			t.Fatalf("error %q does not include the remote command's stderr", e.Error())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a reported error from a failing command")
	}
}

func TestSSH_CommandFailureReportsErrorAndRetries(t *testing.T) {
	t.Parallel()
	s, err := New(Options{
		Host: "fake-host", Iface: "eth0", cmdFactory: failFactory(),
		Backoff: 5 * time.Millisecond, MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	defer testsupport.Cleanup(t, s.Close)

	const initialAndRetry = 2
	awaitFailures(t, s, initialAndRetry)
}

// --- load ---

func TestSSH_Load_ManyPacketsStreamed(t *testing.T) {
	t.Parallel()
	const n = 5000
	path := buildPcapFile(t, n)
	s, err := New(Options{Host: "fake-host", Iface: "eth0", cmdFactory: catFactory(path)})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	defer testsupport.Cleanup(t, s.Close)

	got := collectPackets(t, s, n, 30*time.Second)
	if got != n {
		t.Fatalf("collected %d packets, want %d", got, n)
	}
}

// --- stress ---

func TestSSH_Stress_RapidReconnectDoesNotHang(t *testing.T) {
	t.Parallel()
	s, err := New(Options{
		Host: "fake-host", Iface: "eth0", cmdFactory: failFactory(),
		Backoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	const reconnectFailures = 20
	defer closeWithin(t, s, 5*time.Second)
	awaitFailures(t, s, reconnectFailures)
}

// closeWithin bounds shutdown independently of command startup.
func closeWithin(t *testing.T, s *SSH, budget time.Duration) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(budget):
		t.Fatal("SSH shutdown exceeded its deadline")
	}
}

// TestSSH_Chaos_CloseDuringBlockedReadUnsticksPromptly interrupts a live stream awaiting its next packet.
func TestSSH_Chaos_CloseDuringBlockedReadUnsticksPromptly(t *testing.T) {
	t.Parallel()
	path := buildPcapFile(t, 1)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, reader.Close)
	defer testsupport.Cleanup(t, writer.Close)
	var stream *SSH
	run := chaos.Builder{
		Name: "remote stops producing packets without exiting",
		Faults: []chaos.Fault{{
			Inject: func() {
				opts := Options{Host: "fake-host", Iface: "eth0", cmdFactory: func() *exec.Cmd {
					cmd := helperCmd("stream", path)
					cmd.Stdin = reader
					return cmd
				}}
				stream, err = New(opts)
				if err != nil {
					t.Fatal(err)
				}
			},
			Remediate: func() {
				if stream != nil {
					closeWithin(t, stream, 10*time.Second)
				}
			},
		}},
		During: []func(*testing.T){func(t *testing.T) {
			if collectPackets(t, stream, 1, 5*time.Second) != 1 {
				t.Fatal("stream closed before the first packet")
			}
			if active, gaps := stream.StreamStatus(); !active || gaps != 0 {
				t.Fatalf("before shutdown: active=%t gaps=%d", active, gaps)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if active, gaps := stream.StreamStatus(); active || gaps != 0 {
				t.Fatalf("after shutdown: active=%t gaps=%d", active, gaps)
			}
			select {
			case _, open := <-stream.Packets():
				if open {
					t.Fatal("unexpected packet after shutdown")
				}
			default:
				t.Fatal("packet channel remained open after shutdown")
			}
		}},
	}.Build()
	run(t)
}

func TestSSH_Chaos_ReconnectsAfterMidStreamDrop(t *testing.T) {
	t.Parallel()

	full := buildPcapFile(t, 10)
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("read full pcap: %v", err)
	}
	truncatedPath := filepath.Join(t.TempDir(), "truncated.pcap")
	// Cut off mid-stream (keep the header but only part of the packets) to
	// simulate a connection that drops partway through.
	cut := len(data) / 2
	if err := os.WriteFile(truncatedPath, data[:cut], 0o644); err != nil {
		t.Fatalf("write truncated pcap: %v", err)
	}

	calls := 0
	factory := func() *exec.Cmd {
		calls++
		if calls == 1 {
			return helperCmd("cat", truncatedPath)
		}
		return helperCmd("cat", full)
	}

	s, err := New(Options{
		Host: "fake-host", Iface: "eth0", cmdFactory: factory,
		Backoff: 5 * time.Millisecond, MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	defer testsupport.Cleanup(t, s.Close)

	// The first (truncated) session won't yield all 10 packets by itself,
	// but after it ends the loop should reconnect and the second (full)
	// session should let us accumulate at least 10 packets total.
	got := collectPackets(t, s, 10, 10*time.Second)
	if got < 10 {
		t.Fatalf("collected %d packets across reconnect, want at least 10", got)
	}
}

// --- boundedBuffer ---

func TestBoundedBuffer_WritesUnderCapAreKept(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{maxLen: 100}
	n, err := b.Write([]byte("hello"))
	if err != nil || n != 5 {
		t.Fatalf("Write() = (%d, %v), want (5, nil)", n, err)
	}
	if b.String() != "hello" {
		t.Fatalf("String() = %q, want %q", b.String(), "hello")
	}
}

func TestBoundedBuffer_WritesOverCapAreTruncatedNotErrored(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{maxLen: 5}
	n, err := b.Write([]byte("hello world"))
	if err != nil {
		t.Fatalf("Write() error: %v, want nil (never errors, even when truncating)", err)
	}
	if n != len("hello world") {
		t.Fatalf("Write() n = %d, want %d (reports full length even though truncated internally)", n, len("hello world"))
	}
	if b.String() != "hello" {
		t.Fatalf("String() = %q, want truncated to %q", b.String(), "hello")
	}
}

func TestBoundedBuffer_MultipleWritesStopAtCap(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{maxLen: 10}
	for i := 0; i < 5; i++ {
		if _, err := b.Write([]byte("abcde")); err != nil {
			t.Fatalf("Write() error: %v", err)
		}
	}
	if len(b.String()) > 10 {
		t.Fatalf("String() length = %d, want capped at 10", len(b.String()))
	}
}

func TestBoundedBuffer_EmptyBufferStringIsEmpty(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{maxLen: 100}
	if b.String() != "" {
		t.Fatalf("String() = %q, want empty for a never-written buffer", b.String())
	}
}

func TestBoundedBuffer_TrimsWhitespace(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{maxLen: 100}
	_, _ = b.Write([]byte("  padded with whitespace  \n"))
	if b.String() != "padded with whitespace" {
		t.Fatalf("String() = %q, want trimmed", b.String())
	}
}

func TestWithStderr_NilErrorStaysNil(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{maxLen: 100}
	_, _ = b.Write([]byte("some stderr output"))
	if err := withStderr(nil, b); err != nil {
		t.Fatalf("withStderr(nil, ...) = %v, want nil", err)
	}
}

func TestWithStderr_EmptyStderrLeavesErrorUnchanged(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{maxLen: 100}
	base := io.EOF
	got := withStderr(base, b)
	if got != base {
		t.Fatalf("withStderr with empty stderr = %v, want the original error unchanged", got)
	}
}

func TestWithStderr_ChaosRandomBytesNeverPanic(t *testing.T) {
	t.Parallel()
	rng := testsupport.NewSamples(11)
	for i := 0; i < 200; i++ {
		b := &boundedBuffer{maxLen: 1 + rng.Index(50)}
		data := make([]byte, rng.Index(200))
		rng.Fill(data)
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("panicked at i=%d: %v", i, rec)
				}
			}()
			n, err := b.Write(data)
			want := data[:min(len(data), b.maxLen)]
			if err != nil || n != len(data) || !bytes.Equal(b.buf.Bytes(), want) {
				t.Fatalf("wrong bounded write at %d: accepted %d of %d, kept %d of %d: %v", i, n, len(data), b.buf.Len(), len(want), err)
			}
			report := withStderr(io.EOF, b)
			message := io.EOF.Error()
			if detail := strings.TrimSpace(string(want)); detail != "" {
				message += " (remote stderr: " + detail + ")"
			}
			if !errors.Is(report, io.EOF) || report.Error() != message {
				t.Fatalf("wrong bounded diagnostic at %d: %v", i, report)
			}
		}()
	}
}

// TestStreamGaps separates interrupted streams from failed retries and deliberate shutdown.
func TestStreamGaps(t *testing.T) {
	t.Parallel()
	path := buildPcapFile(t, 1)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, reader.Close)
	defer testsupport.Cleanup(t, writer.Close)
	attempts := 0
	factory := func() *exec.Cmd {
		attempts++
		switch attempts {
		case 1:
			return helperCmd("cat", path)
		case 2:
			return helperCmd("fail")
		default:
			cmd := helperCmd("stream", path)
			cmd.Stdin = reader
			return cmd
		}
	}
	s, err := New(Options{Host: "test", Iface: "eth0", Backoff: time.Millisecond, cmdFactory: factory})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, s.Close)
	if got := collectPackets(t, s, 2, 10*time.Second); got != 2 {
		t.Fatalf("got %d packets", got)
	}
	if active, gaps := s.StreamStatus(); !active || gaps != 1 {
		t.Fatalf("recovery: active=%t gaps=%d", active, gaps)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if active, gaps := s.StreamStatus(); active || gaps != 1 {
		t.Fatalf("shutdown: active=%t gaps=%d", active, gaps)
	}
}

// TestMalformedStreamRecovery reaps a sender that keeps stdout open after an invalid PCAP record.
func TestMalformedStreamRecovery(t *testing.T) {
	t.Parallel()
	const (
		// The pinned PCAP reader accepts legacy files up to 256 KiB even with a smaller snapshot.
		readerFloor    = 256 << 10
		headerBytes    = 16
		capturedOffset = 8
		originalOffset = 12
		packetDeadline = 10 * time.Second
		errorDeadline  = 5 * time.Second
	)
	for _, tc := range []struct {
		name               string
		captured, original uint32
		reason             string
	}{
		{"above snapshot", readerFloor + 1, readerFloor + 1, "capture length exceeds snap length"},
		{"above original", 2, 1, "capture length exceeds original packet length"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			good := buildPcapFile(t, 1)
			data, err := os.ReadFile(good)
			if err != nil {
				t.Fatal(err)
			}
			var header [headerBytes]byte
			binary.LittleEndian.PutUint32(header[capturedOffset:], tc.captured)
			binary.LittleEndian.PutUint32(header[originalOffset:], tc.original)
			broken := filepath.Join(t.TempDir(), "malformed.pcap")
			if err := os.WriteFile(broken, append(data, header[:]...), 0600); err != nil {
				t.Fatal(err)
			}
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				testsupport.Cleanup(t, reader.Close)
				testsupport.Cleanup(t, writer.Close)
			})
			bad := helperCmd("stream", broken)
			bad.Stdin = reader
			restart := make(chan struct{})
			first := true
			factory := func() *exec.Cmd {
				if first {
					first = false
					return bad
				}
				<-restart
				cmd := helperCmd("stream", good)
				cmd.Stdin = reader
				return cmd
			}
			var s *SSH
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject: func() {
						s, err = New(Options{Host: "test", Iface: "eth0", Backoff: time.Millisecond, cmdFactory: factory})
						if err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { closeWithin(t, s, packetDeadline) })
					},
					Remediate: func() { close(restart) },
				}},
				During: []func(*testing.T){func(t *testing.T) {
					if collectPackets(t, s, 1, packetDeadline) != 1 {
						t.Fatal("missing packet before malformed record")
					}
					select {
					case err := <-s.Errors():
						if err == nil || !strings.Contains(err.Error(), "read packet: "+tc.reason) {
							t.Fatalf("lost packet read error: %v", err)
						}
					case <-time.After(errorDeadline):
						t.Fatal("stalled on malformed stream with sender still open")
					}
					if active, gaps := s.StreamStatus(); active || gaps != 1 || bad.ProcessState == nil {
						t.Fatalf("broken stream active=%t gaps=%d reaped=%t", active, gaps, bad.ProcessState != nil)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					if collectPackets(t, s, 1, packetDeadline) != 1 {
						t.Fatal("missing packet after restart")
					}
					if active, gaps := s.StreamStatus(); !active || gaps != 1 {
						t.Fatalf("restart active=%t gaps=%d", active, gaps)
					}
					closeWithin(t, s, packetDeadline)
					if active, gaps := s.StreamStatus(); active || gaps != 1 {
						t.Fatalf("shutdown active=%t gaps=%d", active, gaps)
					}
				}},
			}
			run.Build()(t)
		})
	}
}
