package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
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
			if code := newCommand().runWithOutput(args, &out, devNull(t)); code != 0 {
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
			if code := newCommand().runWithOutput(tc.args, &out, devNull(t)); code != tc.code || out.Len() != 0 {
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

// TestSummaryExecutable checks native process exits and stream separation without a terminal.
func TestSummaryExecutable(t *testing.T) {
	t.Parallel()
	exe := buildSummaryCLI(t)
	type fixtureEdit uint8
	const (
		unchanged fixtureEdit = iota
		cutTrailer
		reservedLink
		shortSimple
		compatibleVersion
		terminatedName
	)
	const classic = "pcap/test_ethernet.pcap"
	const big = "pcapgo/tests/be/test001.pcapng"
	const little = "pcapgo/tests/le/test001.pcapng"
	for _, tc := range []struct {
		name, fixture, filter string
		code, frames          int
		archive               bool
		edit                  fixtureEdit
	}{
		{"classic outbound", classic, "proto=tcp dport=80", 0, 5, false, unchanged},
		{"explicit archive ignored", classic, "proto=tcp dport=80", 0, 5, true, unchanged},
		{"explicit archive invalid input", "", "proto=tcp", 1, 0, true, unchanged},
		{"reserved link flag", classic, "proto=tcp", 1, 0, true, reservedLink},
		{"next generation", "pcapgo/tests/epb.pcapng", "proto=tcp", 0, 1, false, unchanged},
		{"empty selection", classic, "proto=udp", 0, 0, false, unchanged},
		{"malformed capture", "", "proto=tcp", 1, 0, false, unchanged},
		{"invalid filter", classic, "invalid", 2, 0, false, unchanged},
		{"big endian", big, "proto=udp dport=67", 0, 2, false, unchanged},
		{"little endian", little, "proto=udp dport=67", 0, 2, false, unchanged},
		{"truncated big endian", big, "proto=udp dport=67", 1, 0, true, cutTrailer},
		{"truncated little endian", little, "proto=udp dport=67", 1, 0, true, cutTrailer},
		{"short simple big", big, "proto=udp dport=67", 1, 0, true, shortSimple},
		{"short simple little", little, "proto=udp dport=67", 1, 0, true, shortSimple},
		{"version 1.2 big", big, "proto=udp dport=67", 0, 2, false, compatibleVersion},
		{"version 1.2 little", little, "proto=udp dport=67", 0, 2, false, compatibleVersion},
		{"terminated big", big, "proto=udp dport=67 iface=silly", 0, 2, false, terminatedName},
		{"terminated little", little, "proto=udp dport=67 iface=silly", 0, 2, false, terminatedName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input := []byte("invalid capture")
			if tc.fixture != "" {
				data, err := os.ReadFile(summaryFixture(t, tc.fixture))
				if err != nil {
					t.Fatal(err)
				}
				input = data
				var order interface {
					binary.ByteOrder
					binary.AppendByteOrder
				} = binary.LittleEndian
				if tc.fixture == big {
					order = binary.BigEndian
				}
				switch tc.edit {
				case terminatedName:
					const prefix = "silly"
					label := []byte(prefix + " ethernet interface")
					if bytes.Count(input, label) != 1 {
						t.Fatal("expected a single reference interface")
					}
					input[bytes.Index(input, label)+len(prefix)] = 0
				case compatibleVersion:
					const minorOffset, compatibleMinor = 14, 2
					order.PutUint16(input[minorOffset:], compatibleMinor)
				case cutTrailer:
					input = data[:len(data)-1]
				case shortSimple:
					const simple, size, original, payload = 3, 20, 5, 0x01020304
					for _, word := range []uint32{simple, size, original, payload, size} {
						input = order.AppendUint32(input, word)
					}
				case reservedLink:
					const linkOffset, reservedBit = 20, 1 << 27
					word := binary.LittleEndian.Uint32(input[linkOffset:])
					binary.LittleEndian.PutUint32(input[linkOffset:], word|reservedBit)
				}
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "saved traffic")
			if err := os.WriteFile(path, input, 0600); err != nil {
				t.Fatal(err)
			}
			// Windows may resolve path-based file IDs lazily. Snapshot the
			// handle identity now, then let the child open the file freely.
			source, err := os.OpenInRoot(dir, filepath.Base(path))
			if err != nil {
				t.Fatal(err)
			}
			before, err := source.Stat()
			if closeErr := source.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"-read", path, "-summary", "-filter", tc.filter}
			if tc.archive {
				args = append(args, "-archive-dir", filepath.Join(dir, "explicit archive"))
			}
			cmd := exec.CommandContext(t.Context(), exe, args...)
			cmd.Dir = dir
			// Route platform-specific default archive locations into the inspected directory.
			cmd.Env = append(cmd.Environ(), "HOME="+dir, "XDG_CACHE_HOME="+dir, "LOCALAPPDATA="+dir, "USERPROFILE="+dir, "TMPDIR="+dir, "TEMP="+dir, "TMP="+dir)
			var out, diagnostic bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diagnostic
			err = cmd.Run()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || (err == nil) != (tc.code == 0) {
				t.Fatalf("expected exit %d, got %v, stderr %q", tc.code, err, diagnostic.String())
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(input, after) {
				t.Fatalf("capture changed or unavailable: %v", err)
			}
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(before, info) {
				t.Fatal("capture file replaced")
			}
			if before.Mode() != info.Mode() || !before.ModTime().Equal(info.ModTime()) {
				t.Fatalf("capture metadata changed from %v %v to %v %v", before.Mode(), before.ModTime(), info.Mode(), info.ModTime())
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
				t.Fatalf("unexpected summary directory contents %v: %v", entries, err)
			}
			if tc.code != 0 {
				if tc.edit == shortSimple && !strings.Contains(diagnostic.String(), "index record 5: short simple packet data") {
					t.Fatalf("missing simple packet diagnostic: %q", diagnostic.String())
				}
				if tc.edit == reservedLink && !strings.Contains(diagnostic.String(), "index record 1: reserved pcap link-type bits") {
					t.Fatalf("missing link-type diagnostic: %q", diagnostic.String())
				}
				if tc.edit == cutTrailer && !strings.Contains(diagnostic.String(), "index record 4: incomplete pcapng block") {
					t.Fatalf("missing final record diagnostic: %q", diagnostic.String())
				}
				if out.Len() != 0 || diagnostic.Len() == 0 {
					t.Fatalf("stdout %q stderr %q", out.String(), diagnostic.String())
				}
				return
			}
			var report capture.Summary
			if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Total.Frames != tc.frames || report.Protocols == nil || diagnostic.Len() != 0 {
				t.Fatalf("stdout %q stderr %q error %v", out.String(), diagnostic.String(), err)
			}
		})
	}
}

// TestSummaryTruncation rejects partial reports and recovers after the final byte returns.
func TestSummaryTruncation(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"be", "le"} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(summaryFixture(t, "pcapgo/tests/"+order+"/test001.pcapng"))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "input")
			restore := func() {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			restore()
			valid := func(t *testing.T) {
				t.Helper()
				var out bytes.Buffer
				var report capture.Summary
				const expected = 4
				if runSummary(path, "", &out, io.Discard) != 0 || json.Unmarshal(out.Bytes(), &report) != nil || report.Total.Frames != expected {
					t.Fatal(out.String())
				}
			}
			valid(t)
			run := chaos.Builder{Name: "partial final packet", Faults: []chaos.Fault{{
				Inject: func() {
					if err := os.Truncate(path, int64(len(data)-1)); err != nil {
						t.Fatal(err)
					}
				},
				Remediate: restore,
			}}, During: []func(*testing.T){func(t *testing.T) {
				var out, diagnostic bytes.Buffer
				if runSummary(path, "", &out, &diagnostic) != 1 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "index record 4: incomplete pcapng block") {
					t.Fatalf("partial summary %q, error %q", out.String(), diagnostic.String())
				}
			}}, After: []func(*testing.T){valid}}.Build()
			run(t)
		})
	}
}

// TestOfflineMultipleInputs prevents a summary or browser from silently omitting a requested capture.
func TestOfflineMultipleInputs(t *testing.T) {
	t.Parallel()
	exe := buildSummaryCLI(t)
	const duplicate = "specify -read only once"
	fixture := summaryFixture(t, "pcap/test_ethernet.pcap")
	missing := filepath.Join(t.TempDir(), "missing")
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"browser extra path", []string{"-read", missing, fixture}, "unexpected positional argument"},
		{"browser repeated flag", []string{"-read", fixture, "--read=" + missing}, duplicate},
		{"summary repeated flag", []string{"-summary", "-read", missing, "-read", fixture}, duplicate},
		{"empty first path", []string{"-read=", "-summary", "--read", fixture}, duplicate},
		{"same path twice", []string{"-summary", "-read", fixture, "-read", fixture}, duplicate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkSourceUsage(t, exe, tc.args, tc.want)
		})
	}
}

// TestSummaryFilterSelection prevents a second expression from silently broadening a report.
func TestSummaryFilterSelection(t *testing.T) {
	t.Parallel()
	path := summaryFixture(t, "pcap/test_ethernet.pcap")
	for _, tc := range []struct {
		name         string
		flags        []string
		code, frames int
	}{
		{"omitted", nil, 0, 10},
		{"explicit empty", []string{"-filter="}, 0, 10},
		{"combined", []string{"-filter", "proto=tcp dport=80"}, 0, 5},
		{"discarded port", []string{"-filter", "dport=80", "--filter=proto=tcp"}, 2, 0},
		{"discarded invalid term", []string{"--filter=invalid", "-filter", "proto=tcp"}, 2, 0},
		{"empty first", []string{"-filter=", "-filter=proto=tcp"}, 2, 0},
		{"empty last", []string{"-filter=proto=udp", "-filter="}, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			args := append([]string{"-read", path, "-summary"}, tc.flags...)
			code := newCommand().runWithOutput(args, &out, devNull(t))
			if code != tc.code || code != 0 && out.Len() != 0 {
				t.Fatalf("exit %d, stdout %d bytes, want exit %d", code, out.Len(), tc.code)
			}
			if code == 0 {
				var report capture.Summary
				if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Total.Frames != tc.frames {
					t.Fatalf("got %d frames, want %d: %v", report.Total.Frames, tc.frames, err)
				}
			}
		})
	}
}

var summaryExecutable = flag.String("summary-executable", "", "test the supplied tcpview executable instead of building one")

// buildSummaryCLI resolves a staged executable before tests change directories or builds a private one.
func buildSummaryCLI(t *testing.T) string {
	t.Helper()
	if *summaryExecutable != "" {
		path, err := filepath.Abs(*summaryExecutable)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	binary := filepath.Join(t.TempDir(), "tcpview.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	return binary
}

// TestSummaryTrailingMetadata rejects invalid metadata after the last packet without publishing a partial report.
func TestSummaryTrailingMetadata(t *testing.T) {
	t.Parallel()
	exe := buildSummaryCLI(t)
	const legacy, nameBlock, enhanced, secrets = 2, 4, 6, 10
	for _, tc := range []struct {
		name, endian string
		order        binary.AppendByteOrder
		kind         uint32
		flagWidths   []uint16
	}{
		{"names big", "be", binary.BigEndian, nameBlock, nil},
		{"names little", "le", binary.LittleEndian, nameBlock, nil},
		{"packet big", "be", binary.BigEndian, enhanced, []uint16{3}},
		{"packet little", "le", binary.LittleEndian, enhanced, []uint16{3}},
		{"duplicate big", "be", binary.BigEndian, enhanced, []uint16{4, 4}},
		{"duplicate little", "le", binary.LittleEndian, enhanced, []uint16{4, 4}},
		{"legacy big", "be", binary.BigEndian, legacy, []uint16{4, 4}},
		{"legacy little", "le", binary.LittleEndian, legacy, []uint16{4, 4}},
		{"opaque big", "be", binary.BigEndian, secrets, nil},
		{"opaque little", "le", binary.LittleEndian, secrets, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(summaryFixture(t, "pcapgo/tests/"+tc.endian+"/test001.pcapng"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind == enhanced || tc.kind == legacy {
				const baseSize, flags, optionSize = 36, 2, 8
				size := uint32(baseSize + optionSize*len(tc.flagWidths))
				// A zero interface word also encodes interface zero and zero drops in a legacy block.
				for _, word := range []uint32{tc.kind, size, 0, 0, 1, 4, 4, 0xabababab} {
					data = tc.order.AppendUint32(data, word)
				}
				for _, width := range tc.flagWidths {
					data = tc.order.AppendUint16(data, flags)
					data = tc.order.AppendUint16(data, width)
					data = tc.order.AppendUint32(data, 0)
				}
				data = tc.order.AppendUint32(data, size)
			} else {
				const size = 12
				data = tc.order.AppendUint32(data, tc.kind)
				data = tc.order.AppendUint32(data, size)
				data = tc.order.AppendUint32(data, size)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "trailing.pcapng")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), exe, "-read", path, "-summary")
			cmd.Dir = dir
			var out, diagnostic bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diagnostic
			err = cmd.Run()
			if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "index record 5:") {
				t.Fatalf("status %v stdout %d bytes diagnostic %q", err, out.Len(), diagnostic.String())
			}
			if tc.kind == secrets && !strings.Contains(diagnostic.String(), "index record 5: incomplete pcapng secrets header") {
				t.Fatalf("wrong opaque block diagnostic %q", diagnostic.String())
			}
			if tc.kind == legacy && !strings.Contains(diagnostic.String(), "index record 5: duplicate pcapng legacy packet option") {
				t.Fatalf("wrong legacy packet diagnostic %q", diagnostic.String())
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, data) {
				t.Fatal("source changed", err)
			}
		})
	}
}

// TestCaptureSourceArguments rejects ambiguous input before live configuration or discovery.
func TestCaptureSourceArguments(t *testing.T) {
	t.Parallel()
	exe := buildSummaryCLI(t)
	badConfig := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(badConfig, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"bare capture", []string{"trace.pcap"}, "-read"},
		{"path before flags", []string{"one.pcap", "-read", "two.pcap"}, "-read"},
		{"remote extra capture", []string{"-remote=box", "trace.pcapng"}, "-read"},
		{"two hosts", []string{"-remote=one", "--remote", "two"}, "specify -remote only once"},
		{"empty first host", []string{"-remote=", "-remote=two"}, "specify -remote only once"},
		{"two interfaces", []string{"-remote=box", "-remote-iface=eth0", "--remote-iface=eth1"}, "specify -remote-iface only once"},
		{"empty host", []string{"-remote="}, "nonempty -remote"},
		{"orphan interface", []string{"-remote-iface=eth0"}, "nonempty -remote"},
		{"orphan command", []string{"-remote-tcpdump=tcpdump"}, "nonempty -remote"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			args := append([]string{"-config", badConfig}, tc.args...)
			checkSourceUsage(t, exe, args, tc.want)
		})
	}
}

// checkSourceUsage checks that both entry points reject ambiguous inputs before producing output.
func checkSourceUsage(t *testing.T, exe string, args []string, want string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	if code := newCommand().runWithOutput(args, &out, devNull(t)); code != 2 || out.Len() != 0 {
		t.Fatalf("source selection returned %d with %d bytes", code, out.Len())
	}
	cmd := exec.CommandContext(t.Context(), exe, args...)
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	if err := cmd.Run(); err == nil || cmd.ProcessState == nil {
		t.Fatalf("expected usage error, got %v", err)
	}
	code := cmd.ProcessState.ExitCode()
	if code != 2 || out.Len() != 0 || !strings.Contains(diagnostic.String(), want) {
		t.Fatalf("exit %d, stdout %d bytes, diagnostic %q", code, out.Len(), diagnostic.String())
	}
}
