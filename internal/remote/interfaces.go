package remote

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
)

// maxListOutput bounds how much `tcpdump -D` output ListInterfaces will
// read - a real interface list is a few KiB at most, so anything past this
// is a misbehaving remote, not more interfaces worth showing.
const maxListOutput = 1 << 20

const (
	discoveryTimeout = 30 * time.Second
	pipeDrainTimeout = time.Second
)

// listScript splits the same literal command words as captureScript without expanding remote files.
const listScript = `set -f; exec $1 -D`

// listArgs keeps the plain default command and quotes custom programs for the login shell.
func (o Options) listArgs() []string {
	if o.TcpdumpPath == defaultTcpdump {
		return []string{o.Host, defaultTcpdump, "-D"}
	}
	return []string{o.Host, "sh", "-c", shellQuote(listScript), "tcpview", shellQuote(o.TcpdumpPath)}
}

// ListInterfaces enumerates the capturable interfaces on opts.Host by
// running the remote's own `tcpdump -D` over SSH - the same "just SSH and
// tcpdump" requirement as capture itself, no agent needed. opts.Iface is
// ignored.
func ListInterfaces(opts Options) ([]capture.Interface, error) {
	return listInterfaces(opts, discoveryTimeout)
}

// listInterfaces accepts a discovery budget for deterministic deadline tests.
func listInterfaces(opts Options, timeout time.Duration) ([]capture.Interface, error) {
	command, err := opts.prepare(listDevices)
	if err != nil {
		return nil, err
	}

	cmd := command.buildCmd()
	// One byte of lookahead distinguishes a complete final name from a cut prefix.
	stdout := &boundedBuffer{maxLen: maxListOutput + 1}
	stderr := &boundedBuffer{maxLen: maxStderrCapture}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := runDiscovery(cmd, timeout); err != nil {
		return nil, withStderr(fmt.Errorf("remote: list interfaces on %s: %w", opts.Host, err), stderr)
	}

	output := stdout.buf.Bytes()
	if len(output) > maxListOutput {
		end := bytes.LastIndexByte(output, '\n')
		if end < 0 {
			return nil, fmt.Errorf("remote: list interfaces on %s: first record exceeds %d bytes", opts.Host, maxListOutput)
		}
		output = output[:end]
	}
	ifaces := parseTcpdumpList(output)
	if len(ifaces) == 0 {
		return nil, withStderr(fmt.Errorf("remote: list interfaces on %s: tcpdump -D reported none", opts.Host), stderr)
	}
	return ifaces, nil
}

// runDiscovery reaps a stalled SSH client and bounds pipe draining if a descendant inherited stdout.
func runDiscovery(cmd *exec.Cmd, timeout time.Duration) error {
	cmd.WaitDelay = pipeDrainTimeout
	if err := cmd.Start(); err != nil {
		return err
	}
	killed := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		// Wait may have already reaped the process when the deadline fires.
		_ = cmd.Process.Kill()
		close(killed)
	})
	err := cmd.Wait()
	if !timer.Stop() {
		<-killed
		return context.DeadlineExceeded
	}
	return err
}

// parseTcpdumpList parses `tcpdump -D` output, one interface per line:
//
//	1.eth0 [Up, Running, Connected]
//	2.any (Pseudo-device that captures on all interfaces) [Up, Running]
//	3.nflog (Linux netfilter log (NFLOG) interface) [none]
//
// Older tcpdumps omit the bracketed flags, and some omit descriptions
// entirely, so both are optional. Lines that don't look like an entry are
// skipped rather than failing the whole list.
func parseTcpdumpList(out []byte) []capture.Interface {
	var ifaces []capture.Interface
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		num, rest, ok := strings.Cut(line, ".")
		if !ok || num == "" || strings.Trim(num, "0123456789") != "" {
			continue
		}

		// Trailing flags, e.g. "[Up, Running]".
		if strings.HasSuffix(rest, "]") {
			if i := strings.LastIndex(rest, " ["); i >= 0 {
				rest = rest[:i]
			}
		}

		name, desc, _ := strings.Cut(rest, " ")
		if name == "" {
			continue
		}
		desc = strings.TrimSpace(desc)
		if strings.HasPrefix(desc, "(") && strings.HasSuffix(desc, ")") {
			desc = desc[1 : len(desc)-1]
		}
		ifaces = append(ifaces, capture.Interface{Name: name, Description: desc})
	}
	return ifaces
}
