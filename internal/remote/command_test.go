package remote

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// checkedCommand requires a valid command before inspecting or replaying its arguments.
func checkedCommand(t *testing.T, opts Options, op sshOperation) preparedOptions {
	t.Helper()
	command, err := opts.prepare(op)
	if err != nil {
		t.Fatal(err)
	}
	return command
}

// TestCommandWords checks arguments after the SSH client's join and the login shell's split.
func TestCommandWords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		word string
	}{
		{"wildcard", "tcp*"},
		{"variable", "$TCPVIEW_WORD"},
		{"apostrophe", "box's"},
		{"argument prefix", "tcpdump"},
	} {
		for _, op := range []string{"list", "capture"} {
			t.Run(op+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				bin, argsFile := fakeTcpdump(t, buildPcapFile(t, 1))
				const iface = "test 0"
				opts := Options{Host: "example", Iface: iface, TcpdumpPath: "./tcpdump -n " + tc.word}.withDefaults()
				args := checkedCommand(t, opts, listDevices).buildCmd().Args[1:]
				want := []string{"-n", tc.word, "-D"}
				if op == "capture" {
					args = checkedCommand(t, opts, streamPackets).buildCmd().Args[1:]
					want = []string{"-n", tc.word, "-i", iface, "-U", "-w", "-"}
				}
				cmd := helperCmd("ssh", args...)
				cmd.Dir = filepath.Dir(bin)
				cmd.Env = append(cmd.Env, "SSH_CONNECTION=", "TCPVIEW_WORD=other")
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("command words did not survive the login shell: %v (%d output bytes)", err, len(output))
				}
				if got := readArgs(t, argsFile); !slices.Equal(got, want) {
					t.Fatalf("tcpdump arguments %q, want %q", got, want)
				}
			})
		}
	}
}

// TestCommandValidation rejects impossible requests before any child or retry can run.
func TestCommandValidation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                       string
		host, command, iface, want string
	}{
		{"blank host", " \t ", "tcpdump", "eth0", "host"},
		{"host NUL", "a\x00b", "tcpdump", "eth0", "host"},
		{"initial control", "\rname", "tcpdump", "eth0", "host"},
		{"host line break", "one\ntwo", "tcpdump", "eth0", "host"},
		{"host ends with a tab", "one\t", "tcpdump", "eth0", "host"},
		{"blank command", "h", " \t ", "eth0", "command"},
		{"command option", "h", " \t-n", "eth0", "command"},
		{"command NUL", "h", "tcpdump\x00", "eth0", "command"},
		{"interface NUL", "h", "tcpdump", "eth\x000", "interface"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := Options{Host: tc.host, Iface: tc.iface, TcpdumpPath: tc.command, cmdFactory: failFactory()}
			if tc.want != "interface" {
				if _, err := ListInterfaces(opts); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("listing accepted or launched invalid %s: %v", tc.want, err)
				}
			}
			s, err := New(opts)
			if err == nil {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
				t.Fatalf("capture accepted invalid %s", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("missing %s diagnostic: %v", tc.want, err)
			}
		})
	}
}

// TestPrefixArguments inspects the sudo command without ever running it.
func TestPrefixArguments(t *testing.T) {
	t.Parallel()
	const prefix = "sudo -n tcpdump"
	opts := Options{Host: "user@box", Iface: "eth0", TcpdumpPath: prefix}.withDefaults()
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"discovery", checkedCommand(t, opts, listDevices).buildCmd().Args},
		{"capture", checkedCommand(t, opts, streamPackets).buildCmd().Args},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if len(tc.args) < 3 || tc.args[0] != "ssh" || tc.args[1] != opts.Host || !slices.Contains(tc.args, "'"+prefix+"'") {
				t.Fatalf("expected a single quoted prefix argument: %q", tc.args)
			}
		})
	}
}

// TestCommandCopies ensures an attempt cannot alter a later launch or its checked destination.
func TestCommandCopies(t *testing.T) {
	t.Parallel()
	opts := Options{Host: "user@box", Iface: "test 0"}
	if _, err := opts.prepare(streamPackets + 1); err == nil {
		t.Fatal("unknown SSH operation accepted")
	}
	for _, tc := range []struct {
		name string
		op   sshOperation
	}{
		{"discovery", listDevices},
		{"capture", streamPackets},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			command := checkedCommand(t, opts, tc.op)
			original := command.buildCmd()
			want := slices.Clone(original.Args)
			original.Args[1] = "changed"
			if again := command.buildCmd(); again == original || !slices.Equal(again.Args, want) {
				t.Fatalf("reused SSH arguments %q, want %q", again.Args, want)
			}
		})
	}
}
