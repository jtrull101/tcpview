//go:build integration && !windows

package remote

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// replayClient authenticates to a private sshd over stdio using only temporary keys.
func replayClient(t *testing.T, fixture string) func() *exec.Cmd {
	t.Helper()
	dir := t.TempDir()
	server, err := exec.LookPath("sshd")
	if err != nil {
		t.Fatal(err)
	}
	dump, err := exec.LookPath("tcpdump")
	if err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(dir, "host")
	user := filepath.Join(dir, "user")
	known := filepath.Join(dir, "known_hosts")
	for _, key := range []string{host, user} {
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
			t.Fatalf("keygen: %v %s", err, out)
		}
	}
	pub, err := os.ReadFile(host + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(known, append([]byte("replay "), pub...), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "sshd_config")
	settings := fmt.Sprintf("HostKey %q\nAuthorizedKeysFile %q\nAuthenticationMethods publickey\nDisableForwarding yes\nPermitTTY no\nForceCommand %s -r %s -w -\n", host, user+".pub", shellQuote(dump), shellQuote(fixture))
	if err := os.WriteFile(config, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	proxy := "ProxyCommand=" + shellQuote(server) + " -i -e -f " + shellQuote(config)
	return func() *exec.Cmd {
		return exec.Command("ssh", "-F", os.DevNull, "-o", proxy, "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile="+known, "-i", user, "replay", "tcpdump")
	}
}

// TestAuthenticatedReplay checks decoded packets from two independent SSH sessions.
func TestAuthenticatedReplay(t *testing.T) {
	t.Parallel()
	factory := replayClient(t, buildPcapFile(t, 1))
	s, err := New(Options{Host: "replay", Iface: "eth0", cmdFactory: factory, Backoff: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	deadline := time.After(10 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case p, ok := <-s.Packets():
			if !ok || len(p.Raw) == 0 {
				t.Fatal("missing replayed packet")
			}
		case err := <-s.Errors():
			t.Fatal(err)
		case <-deadline:
			t.Fatal("SSH replay timed out")
		}
	}
	if _, gaps := s.StreamStatus(); gaps < 1 {
		t.Fatal("second session did not record a gap")
	}
}
