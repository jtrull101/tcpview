package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// summaryFixture reads a reference file from the pinned packet library.
func summaryFixture(t *testing.T, name string) string {
	t.Helper()
	root, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/gopacket/gopacket").Output()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(strings.TrimSpace(string(root)), name)
}

// TestSummaryCLI verifies that the CLI emits only one aggregate object for each selection.
func TestSummaryCLI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, path, filter string
		frames, syn, reply int
	}{
		{"all", "pcap/test_ethernet.pcap", "", 10, 1, 1},
		{"outbound", "pcap/test_ethernet.pcap", "proto=tcp dport=80", 5, 1, 0},
		{"empty", "pcap/test_ethernet.pcap", "proto=udp", 0, 0, 0},
		{"partial", "pcapgo/tests/epb.pcapng", "", 1, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := summaryFixture(t, tc.path)
			args := []string{"-read", path, "-summary", "-config", path}
			if tc.filter != "" {
				args = append(args, "-filter", tc.filter)
			}
			var out bytes.Buffer
			if code := runWithOutput(args, &out, devNull(t)); code != 0 {
				t.Fatal(code)
			}
			var s capture.Summary
			decoder := json.NewDecoder(bytes.NewReader(out.Bytes()))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&s); err != nil {
				t.Fatal(err)
			}
			if err := decoder.Decode(&s); err != io.EOF {
				t.Fatalf("trailing output: %v", err)
			}
			if s.Total.Frames != tc.frames || s.Protocols[store.ProtoTCP].Frames != tc.frames || s.Signals.SYN != tc.syn || s.Signals.SYNACK != tc.reply || s.Total.Wire != s.Total.Captured || s.Protocols == nil {
				t.Fatal(out.String())
			}
			if strings.Contains(out.String(), "10.1.1.") || strings.Contains(out.String(), path) || strings.Contains(out.String(), "\"first\"") != (tc.frames != 0) || strings.Contains(out.String(), "\"last\"") != (tc.frames != 0) {
				t.Fatal(out.String())
			}
		})
	}
}

// TestSummaryInvalid verifies usage and file failures produce no report.
func TestSummaryInvalid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"missing read", []string{"-summary"}, 2},
		{"filter alone", []string{"-filter", "proto=tcp"}, 2},
		{"interactive filter", []string{"-read", dir, "-filter", ""}, 2},
		{"invalid filter", []string{"-summary", "-read", dir, "-filter", "invalid"}, 2},
		{"extra path", []string{"-summary", "-read", dir, "extra"}, 2},
		{"remote", []string{"-summary", "-read", dir, "-remote", "example.invalid"}, 2},
		{"directory", []string{"-summary", "-read", dir}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			if code := runWithOutput(tc.args, &out, devNull(t)); code != tc.code || out.Len() != 0 {
				t.Fatalf("code %d output %q", code, out.String())
			}
		})
	}
}

// TestSummaryFailure exercises a broken output stream followed by a fresh successful invocation.
func TestSummaryFailure(t *testing.T) {
	t.Parallel()
	path := summaryFixture(t, "pcap/test_dns.pcap")
	closed, err := os.CreateTemp(t.TempDir(), "closed")
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	var output io.Writer
	var recovered bytes.Buffer
	run := chaos.Builder{Name: "failed output", Faults: []chaos.Fault{{Inject: func() { output = io.NewOffsetWriter(closed, 0) }, Remediate: func() { output = &recovered }}},
		During: []func(*testing.T){func(t *testing.T) {
			if runSummary(path, "", output, io.Discard) != 1 {
				t.Fatal("write failure missed")
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			if runSummary(path, "", output, io.Discard) != 0 || !strings.Contains(recovered.String(), "\"dns_queries\":10") {
				t.Fatal(recovered.String())
			}
		}},
	}.Build()
	run(t)
}

// TestSummaryLoad verifies bounded output across repeated large selections.
func TestSummaryLoad(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(summaryFixture(t, "pcap/test_dns.pcap"))
	if err != nil {
		t.Fatal(err)
	}
	const header = 24
	path := filepath.Join(t.TempDir(), "load.pcap")
	if err := os.WriteFile(path, append(data[:header], bytes.Repeat(data[header:], 1000)...), 0400); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for range 5 {
		var out bytes.Buffer
		if runSummary(path, "proto=udp", &out, io.Discard) != 0 || out.Len() > 1024 || !strings.Contains(out.String(), "\"dns_queries\":10000") {
			t.Fatalf("unexpected report: %d bytes", out.Len())
		}
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("five 10,000-frame reports exceeded ten seconds")
	}
}
