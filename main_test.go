package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/remote"
	"github.com/jtrull101/tcpview/internal/store"
)

// noopSource is a capture.Source double that never produces anything and
// closes instantly - stands in for newRemoteSource in tests so runRemote's
// wiring is exercised without spawning a real ssh subprocess.
type noopSource struct {
	packets chan store.Packet
	errs    chan error
}

func newNoopSource() *noopSource {
	return &noopSource{packets: make(chan store.Packet), errs: make(chan error)}
}
func (n *noopSource) Packets() <-chan store.Packet { return n.packets }
func (n *noopSource) Errors() <-chan error         { return n.errs }
func (n *noopSource) Close() error                 { return nil }

var _ capture.Source = (*noopSource)(nil)

// withStubs swaps every OS/network-touching seam in main.go for the
// duration of fn, restoring them afterward. Serialized via a mutex since
// these are package-level vars and tests run in parallel.
var stubMu sync.Mutex

func withStubs(t *testing.T, teaErr error, privErr error, fn func(captured *tea.Model)) {
	t.Helper()
	stubMu.Lock()
	defer stubMu.Unlock()

	origTea, origPriv, origRemote, origList, origLocalList, origArchive := runTeaProgram, checkCapturePrivilegesFn, newRemoteSource, listRemoteInterfaces, listLocalInterfaces, newArchiveFn
	defer func() {
		runTeaProgram, checkCapturePrivilegesFn, newRemoteSource, listRemoteInterfaces, listLocalInterfaces, newArchiveFn = origTea, origPriv, origRemote, origList, origLocalList, origArchive
	}()

	var captured tea.Model
	runTeaProgram = func(m tea.Model) error {
		captured = m
		return teaErr
	}
	checkCapturePrivilegesFn = func() error { return privErr }
	newRemoteSource = func(remote.Options) (capture.Source, error) { return newNoopSource(), nil }
	listRemoteInterfaces = func(remote.Options) ([]capture.Interface, error) {
		return []capture.Interface{{Name: "eth0"}, {Name: "eth1"}}, nil
	}
	listLocalInterfaces = func() ([]capture.Interface, error) {
		return []capture.Interface{{Name: "lo"}, {Name: "eth0"}}, nil
	}
	// Never let a test touch the real default archive dir (~/.cache/...) -
	// redirect to a throwaway temp dir instead.
	archiveDir := t.TempDir()
	newArchiveFn = func(opts store.ArchiveOptions) (*store.Archive, error) {
		opts.Dir = archiveDir
		return store.NewArchive(opts)
	}

	fn(&captured)
}

func devNull(t *testing.T) *os.File {
	t.Helper()
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// --- positive ---

func TestRun_LocalMode_ReachesTeaProgram(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		code := run(nil, devNull(t))
		if code != 0 {
			t.Fatalf("run() = %d, want 0", code)
		}
		if *captured == nil {
			t.Fatal("runTeaProgram was never called")
		}
	})
}

func TestRun_RemoteMode_ReachesTeaProgram(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		code := run([]string{"-remote", "fake-host", "-remote-iface", "eth0"}, devNull(t))
		if code != 0 {
			t.Fatalf("run() = %d, want 0", code)
		}
		if *captured == nil {
			t.Fatal("runTeaProgram was never called")
		}
	})
}

func TestRun_RemoteSourceErrorSkipsTea(t *testing.T) {
	t.Parallel()
	stubMu.Lock()
	defer stubMu.Unlock()
	origTea, origRemote, origList := runTeaProgram, newRemoteSource, listRemoteInterfaces
	defer func() { runTeaProgram, newRemoteSource, listRemoteInterfaces = origTea, origRemote, origList }()

	called := false
	runTeaProgram = func(tea.Model) error { called = true; return nil }
	listRemoteInterfaces = func(remote.Options) ([]capture.Interface, error) { return nil, nil }
	newRemoteSource = func(remote.Options) (capture.Source, error) {
		return nil, fmt.Errorf("ssh: connection refused")
	}

	code := run([]string{"-remote", "fake-host", "-remote-iface", "eth0"}, devNull(t))
	if code != 1 {
		t.Fatalf("run() = %d, want 1 when newRemoteSource errors", code)
	}
	if called {
		t.Fatal("runTeaProgram was called despite a remote source open error")
	}
}

func TestRun_NoArchiveFlagSkipsArchiveSetup(t *testing.T) {
	t.Parallel()
	stubMu.Lock()
	defer stubMu.Unlock()
	origTea, origPriv, origArchive, origLocalList := runTeaProgram, checkCapturePrivilegesFn, newArchiveFn, listLocalInterfaces
	defer func() {
		runTeaProgram, checkCapturePrivilegesFn, newArchiveFn, listLocalInterfaces = origTea, origPriv, origArchive, origLocalList
	}()

	checkCapturePrivilegesFn = func() error { return nil }
	listLocalInterfaces = func() ([]capture.Interface, error) { return []capture.Interface{{Name: "lo"}}, nil }
	archiveCalled := false
	newArchiveFn = func(store.ArchiveOptions) (*store.Archive, error) {
		archiveCalled = true
		return nil, nil
	}
	runTeaProgram = func(tea.Model) error { return nil }

	code := run([]string{"-no-archive"}, devNull(t))
	if code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if archiveCalled {
		t.Fatal("newArchiveFn was called despite -no-archive")
	}
}

func TestRun_RemoteWithoutIfaceShowsRemotePicker(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		var opened []string
		newRemoteSource = func(opts remote.Options) (capture.Source, error) {
			opened = append(opened, opts.Host+"/"+opts.Iface)
			return newNoopSource(), nil
		}
		code := run([]string{"-remote", "fake-host"}, devNull(t))
		if code != 0 {
			t.Fatalf("run() = %d, want 0", code)
		}
		if *captured == nil {
			t.Fatal("runTeaProgram was never called")
		}
		if len(opened) != 0 {
			t.Fatalf("opened %v before the user picked anything", opened)
		}
		out := (*captured).View()
		if !strings.Contains(out, "choose an interface on fake-host") || !strings.Contains(out, "eth1") {
			t.Fatalf("View() = %q, want the remote host's interface picker", out)
		}

		// Picking one opens it on the remote host.
		next, cmd := (*captured).Update(tea.KeyMsg{Type: tea.KeyEnter})
		if cmd == nil {
			t.Fatal("enter in the remote picker returned no open cmd")
		}
		next, _ = next.Update(cmd())
		if len(opened) != 1 || opened[0] != "fake-host/eth0" {
			t.Fatalf("opened %v, want [fake-host/eth0]", opened)
		}
		if out := next.View(); !strings.Contains(out, "fake-host (eth0) [1/2") {
			t.Fatalf("View() after pick = %q, want the host-qualified label with switch position", out)
		}
	})
}

func TestRun_RemoteWithIfaceEnablesSwitching(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		code := run([]string{"-remote", "fake-host", "-remote-iface", "eth1"}, devNull(t))
		if code != 0 {
			t.Fatalf("run() = %d, want 0", code)
		}
		if out := (*captured).View(); !strings.Contains(out, "fake-host (eth1) [2/2, i to choose") {
			t.Fatalf("View() = %q, want switching positioned on eth1", out)
		}
	})
}

func TestRun_RemoteTcpdumpFlagReachesListAndCapture(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		var seen []string
		listRemoteInterfaces = func(opts remote.Options) ([]capture.Interface, error) {
			seen = append(seen, "list:"+opts.TcpdumpPath)
			return []capture.Interface{{Name: "eth0"}}, nil
		}
		newRemoteSource = func(opts remote.Options) (capture.Source, error) {
			seen = append(seen, "capture:"+opts.TcpdumpPath)
			return newNoopSource(), nil
		}
		code := run([]string{"-remote", "box", "-remote-iface", "eth0", "-remote-tcpdump", "sudo -n tcpdump"}, devNull(t))
		if code != 0 {
			t.Fatalf("run() = %d, want 0", code)
		}
		if got := strings.Join(seen, ","); got != "list:sudo -n tcpdump,capture:sudo -n tcpdump" {
			t.Fatalf("tcpdump command seen = %s, want it on both the list and the capture", got)
		}
	})
}

// --- negative ---

func TestRun_ArchiveSetupErrorSkipsTea(t *testing.T) {
	t.Parallel()
	stubMu.Lock()
	defer stubMu.Unlock()
	origTea, origPriv, origArchive, origLocalList := runTeaProgram, checkCapturePrivilegesFn, newArchiveFn, listLocalInterfaces
	defer func() {
		runTeaProgram, checkCapturePrivilegesFn, newArchiveFn, listLocalInterfaces = origTea, origPriv, origArchive, origLocalList
	}()

	checkCapturePrivilegesFn = func() error { return nil }
	listLocalInterfaces = func() ([]capture.Interface, error) { return []capture.Interface{{Name: "lo"}}, nil }
	called := false
	runTeaProgram = func(tea.Model) error { called = true; return nil }
	newArchiveFn = func(store.ArchiveOptions) (*store.Archive, error) {
		return nil, fmt.Errorf("disk full")
	}

	code := run(nil, devNull(t))
	if code != 1 {
		t.Fatalf("run() = %d, want 1 on an archive setup error", code)
	}
	if called {
		t.Fatal("runTeaProgram was called despite an archive setup error")
	}
}

func TestRun_NonPositiveArchiveCapFailsFast(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		for _, capFlag := range []string{"0", "-1"} {
			code := run([]string{"-archive-cap-gib", capFlag}, devNull(t))
			if code != 2 {
				t.Fatalf("run(-archive-cap-gib %s) = %d, want 2", capFlag, code)
			}
		}
		if *captured != nil {
			t.Fatal("runTeaProgram was called despite a non-positive archive cap")
		}
	})
}

func TestRun_UnknownFlagFailsFast(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		code := run([]string{"-does-not-exist"}, devNull(t))
		if code != 2 {
			t.Fatalf("run() = %d, want 2 for an unknown flag", code)
		}
		if *captured != nil {
			t.Fatal("runTeaProgram was called despite a flag parse error")
		}
	})
}

func TestRun_RemoteListFailureWithoutIfaceFailsFast(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		listRemoteInterfaces = func(remote.Options) ([]capture.Interface, error) {
			return nil, fmt.Errorf("tcpdump: command not found")
		}
		code := run([]string{"-remote", "fake-host"}, devNull(t))
		if code != 1 {
			t.Fatalf("run() = %d, want 1 when the remote list fails and no -remote-iface was given", code)
		}
		if *captured != nil {
			t.Fatal("runTeaProgram was called with nothing to show")
		}
	})
}

func TestRun_RemoteListFailureWithIfaceStillCaptures(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		listRemoteInterfaces = func(remote.Options) ([]capture.Interface, error) {
			return nil, fmt.Errorf("tcpdump -D: permission denied")
		}
		code := run([]string{"-remote", "fake-host", "-remote-iface", "eth0"}, devNull(t))
		if code != 0 {
			t.Fatalf("run() = %d, want 0 - a known iface doesn't need the list", code)
		}
		out := (*captured).View()
		if strings.Contains(out, "tab/shift+tab") {
			t.Fatalf("View() = %q, offers switching without an interface list", out)
		}
		if !strings.Contains(out, "interface switching unavailable: tcpdump -D: permission denied") {
			t.Fatalf("View() = %q, want it to say why switching is off", out)
		}
	})
}

func TestRun_LocalMode_PrivilegeCheckFailureSkipsTea(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, fmt.Errorf("permission denied"), func(captured *tea.Model) {
		code := run(nil, devNull(t))
		if code != 1 {
			t.Fatalf("run() = %d, want 1 on a privilege check failure", code)
		}
		if *captured != nil {
			t.Fatal("runTeaProgram was called despite a privilege check failure")
		}
	})
}

func TestRun_LocalMode_MissingNpcapFailsWithInstallHint(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		listLocalInterfaces = func() ([]capture.Interface, error) {
			return nil, fmt.Errorf("%w (couldn't load wpcap.dll)", capture.ErrNpcapMissing)
		}
		out, err := os.CreateTemp(t.TempDir(), "stderr")
		if err != nil {
			t.Fatalf("CreateTemp: %v", err)
		}
		defer out.Close()
		if code := run(nil, out); code != 1 {
			t.Fatalf("run() = %d, want 1 without Npcap", code)
		}
		if *captured != nil {
			t.Fatal("runTeaProgram was called with no way to capture")
		}
		b, _ := os.ReadFile(out.Name())
		if !strings.Contains(string(b), "https://npcap.com") {
			t.Fatalf("stderr = %q, want the Npcap install link", b)
		}
	})
}

func TestRun_TeaProgramErrorPropagates(t *testing.T) {
	t.Parallel()
	withStubs(t, fmt.Errorf("terminal error"), nil, func(captured *tea.Model) {
		code := run(nil, devNull(t))
		if code != 1 {
			t.Fatalf("run() = %d, want 1 when the tea program itself errors", code)
		}
	})
}

// --- chaos ---

func TestRun_RepeatedInvocationsDoNotLeakOrPanic(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(_ *tea.Model) {
		for i := 0; i < 50; i++ {
			args := [][]string{
				nil,
				{"-remote", "h", "-remote-iface", "eth0"},
				{"-remote", "h"},
				{"-bogus"},
			}[i%4]
			func() {
				defer func() {
					if rec := recover(); rec != nil {
						t.Fatalf("run panicked on iteration %d (%v): %v", i, args, rec)
					}
				}()
				_ = run(args, devNull(t))
			}()
		}
	})
}

func TestRun_BadConfigFileFailsFast(t *testing.T) {
	t.Parallel()
	stubMu.Lock()
	defer stubMu.Unlock()
	origTea, origPriv := runTeaProgram, checkCapturePrivilegesFn
	defer func() { runTeaProgram, checkCapturePrivilegesFn = origTea, origPriv }()

	checkCapturePrivilegesFn = func() error { return nil }
	called := false
	runTeaProgram = func(tea.Model) error { called = true; return nil }

	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	code := run([]string{"-config", path}, devNull(t))
	if code != 1 {
		t.Fatalf("run() = %d, want 1 for a malformed config file", code)
	}
	if called {
		t.Fatal("runTeaProgram was called despite a malformed config file")
	}
}

func TestRun_ConfigFileSuppliesArchiveCapWhenFlagNotSet(t *testing.T) {
	t.Parallel()
	withStubs(t, nil, nil, func(captured *tea.Model) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		if err := os.WriteFile(path, []byte(`{"archive_cap_gib": 3.5}`), 0o644); err != nil {
			t.Fatalf("WriteFile error: %v", err)
		}

		code := run([]string{"-config", path}, devNull(t))
		if code != 0 {
			t.Fatalf("run() = %d, want 0", code)
		}
		if *captured == nil {
			t.Fatal("runTeaProgram was never called")
		}
	})
}

func TestRun_VersionFlagPrintsAndExitsWithoutTea(t *testing.T) {
	t.Parallel()
	stubMu.Lock()
	defer stubMu.Unlock()
	origTea := runTeaProgram
	defer func() { runTeaProgram = origTea }()

	called := false
	runTeaProgram = func(tea.Model) error { called = true; return nil }

	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatalf("CreateTemp error: %v", err)
	}
	defer f.Close()

	code := run([]string{"-version"}, f)
	if code != 0 {
		t.Fatalf("run(-version) = %d, want 0", code)
	}
	if called {
		t.Fatal("runTeaProgram was called despite -version")
	}

	out, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("ReadFile error: %v", err)
	}
	if !strings.Contains(string(out), "tcpview") {
		t.Fatalf("output = %q, want it to mention tcpview", out)
	}
}

// TestArchiveSessionIsolation checks coincident sessions cannot read or append each other's frames.
func TestArchiveSessionIsolation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const sessions = 3
	var archives [sessions]*store.Archive
	var readers [sessions]*store.ArchiveReader
	withStubs(t, nil, nil, func(_ *tea.Model) {
		newArchiveFn = store.NewArchive
		for i := range sessions {
			a, r, err := setupArchive(archiveConfig{dir: dir, capGiB: 1})
			if err != nil {
				t.Fatal(err)
			}
			archives[i], readers[i] = a, r
			t.Cleanup(func() {
				if err := a.Close(); err != nil {
					t.Error(err)
				}
			})
		}
	})
	base := time.Unix(1700000000, 0)
	const count = 32
	var group sync.WaitGroup
	for i, a := range archives {
		group.Go(func() {
			for j := range count {
				p := store.Packet{Time: base.Add(time.Duration(j) * time.Millisecond), Iface: "eth0", Length: i + 1}
				if err := a.Write(p); err != nil {
					t.Errorf("session %d: %v", i, err)
					return
				}
			}
		})
	}
	group.Wait()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != sessions {
		t.Errorf("got %d files for %d sessions: %v", len(entries), sessions, err)
	}
	for i, r := range readers {
		got, err := r.Range(base, base.Add(time.Minute))
		if err != nil || len(got) != count {
			t.Fatalf("session %d read %d of %d frames: %v", i, len(got), count, err)
		}
		for _, p := range got {
			if p.Length != i+1 {
				t.Fatal("unrelated session exposed")
			}
		}
	}
}

// TestArchiveCapRange checks representable byte limits after config and flag resolution.
func TestArchiveCapRange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		config string
		flags  []string
		code   int
	}{
		{"NaN fails", "{}", []string{"-archive-cap-gib", "NaN"}, 2},
		{"infinity fails", "{}", []string{"-archive-cap-gib", "+Inf"}, 2},
		{"sub-byte fails", "{}", []string{"-archive-cap-gib", "1e-12"}, 2},
		{"one byte succeeds", "{}", []string{"-archive-cap-gib", "9.31322574615478515625e-10"}, 0},
		{"signed overflow fails", "{}", []string{"-archive-cap-gib", "8589934592"}, 2},
		{"zero config fails", `{"archive_cap_gib":0}`, nil, 2},
		{"negative config fails", `{"archive_cap_gib":-1}`, nil, 2},
		{"explicit flag wins", `{"archive_cap_gib":-1}`, []string{"-archive-cap-gib", "0.25"}, 0},
		{"disabled ignores cap", `{"archive_cap_gib":0}`, []string{"-no-archive"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			withStubs(t, nil, nil, func(captured *tea.Model) {
				code := run(append([]string{"-config", path}, tc.flags...), devNull(t))
				if code != tc.code || (*captured != nil) != (tc.code == 0) {
					t.Fatalf("exit %d, capture opened %t, want exit %d", code, *captured != nil, tc.code)
				}
			})
		})
	}
}

// TestArchiveCapBytes verifies that the resolved size reaches the filesystem writer in bytes.
func TestArchiveCapBytes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		gib   float64
		bytes int64
	}{
		{"one byte", 1.0 / (1 << 30), 1},
		{"quarter GiB", 0.25, 268435456},
		{"largest float below 8 EiB", 8589934591.999999, 9223372036854774784},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ac := archiveConfig{dir: t.TempDir(), capGiB: tc.gib}
			if !ac.validCap() {
				t.Fatal("valid cap rejected")
			}
			withStubs(t, nil, nil, func(_ *tea.Model) {
				newArchiveFn = func(opts store.ArchiveOptions) (*store.Archive, error) {
					if opts.MaxTotalBytes != tc.bytes {
						t.Errorf("got %d bytes, want %d", opts.MaxTotalBytes, tc.bytes)
					}
					return store.NewArchive(opts)
				}
				a, _, err := setupArchive(ac)
				if err != nil {
					t.Fatal(err)
				}
				if err := a.Close(); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

// TestArchiveRetentionModes verifies that the resolved CLI and config settings reach actual disk writes.
func TestArchiveRetentionModes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, config  string
		flags         []string
		raw, disabled bool
		binary        bool
	}{
		{"default", "{}", nil, true, false, false},
		{"config", `{"archive_metadata_only":true}`, nil, false, false, false},
		{"remote flag", `{"archive_metadata_only":false}`, []string{"-remote", "test", "-archive-metadata-only"}, false, false, false},
		{"explicit false", `{"archive_metadata_only":true}`, []string{"-archive-metadata-only=false"}, true, false, false},
		{"disabled", `{"archive_metadata_only":true}`, []string{"-no-archive"}, false, true, false},
		{"local buffered", "{}", []string{"-archive-buffered"}, true, false, false},
		{"binary config", `{"archive_binary":true}`, nil, true, false, true},
		{"binary remote", "{}", []string{"-remote", "test", "-archive-binary", "-archive-metadata-only"}, false, false, true},
		{"binary disabled", `{"archive_binary":true}`, []string{"-archive-binary=false"}, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			withStubs(t, nil, nil, func(_ *tea.Model) {
				opened := false
				newArchiveFn = func(opts store.ArchiveOptions) (*store.Archive, error) {
					opened = true
					a, err := store.NewArchive(opts)
					if err != nil {
						return nil, err
					}
					p := store.Packet{Time: time.Unix(1700000000, 0), Raw: []byte("sensitive"), Summary: "sensitive", Length: 9}
					if err := a.Write(p); err != nil {
						t.Fatal(err)
					}
					matches, err := filepath.Glob(filepath.Join(dir, "*.tv1"))
					if err != nil || (len(matches) == 1) != tc.binary {
						t.Errorf("unexpected binary archive %v: %v", matches, err)
					}
					got, err := opts.Session.Reader(dir).Range(p.Time, p.Time)
					if err != nil || len(got) != 1 {
						t.Fatalf("read %d frames: %v", len(got), err)
					}
					if (len(got[0].Raw) > 0) != tc.raw || (got[0].Summary == p.Summary) != tc.raw || got[0].Length != p.Length {
						t.Errorf("unexpected retention for %s", tc.name)
					}
					return a, nil
				}
				code := run(append([]string{"-config", path, "-archive-dir", dir}, tc.flags...), devNull(t))
				if code != 0 || opened == tc.disabled {
					t.Errorf("exit %d archive opened %t", code, opened)
				}
			})
		})
	}
}

// TestOfflineCLI checks that file mode needs no capture privileges, config, or archive.
func TestOfflineCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "capture.pcapng")
	if _, err := export.WritePcapNG(path, []store.Packet{{Time: time.Unix(1700000000, 0), Raw: []byte("frame")}}); err != nil {
		t.Fatal(err)
	}
	withStubs(t, nil, fmt.Errorf("no privileges"), func(captured *tea.Model) {
		newArchiveFn = func(store.ArchiveOptions) (*store.Archive, error) { t.Fatal("opened archive"); return nil, nil }
		if code := run([]string{"-read", path, "-config", path, "-archive-buffered"}, devNull(t)); code != 0 || *captured == nil {
			t.Fatalf("offline mode exit %d", code)
		}
		if view := (*captured).View(); !strings.Contains(view, "offline") || !strings.Contains(view, "1 of 1") {
			t.Fatal(view)
		}
		for _, tc := range []struct {
			args []string
			want int
		}{
			{[]string{"-read", dir}, 1}, {[]string{"-read", path, "-remote", "host"}, 2}, {[]string{"-read", ""}, 2},
			{[]string{"-read", path, "-remote-iface", "eth0"}, 2}, {[]string{"-read", path, "-remote-tcpdump", "tcpdump"}, 2},
		} {
			if code := run(tc.args, devNull(t)); code != tc.want {
				t.Errorf("args %v got %d want %d", tc.args, code, tc.want)
			}
		}
	})
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files: %v %v", entries, err)
	}
}

// TestArchiveBuffered checks the queue selected by live startup without opening a real device.
func TestArchiveBuffered(t *testing.T) {
	t.Parallel()
	const enabled = `{"archive_buffered":true}`
	for _, tc := range []struct {
		name, config string
		flags        []string
		buffered     bool
		code         int
	}{
		{"default", "{}", nil, false, 0},
		{"flag", "{}", []string{"-archive-buffered"}, true, 0},
		{"config", enabled, nil, true, 0},
		{"explicit false", enabled, []string{"-archive-buffered=false"}, false, 0},
		{"explicit true", `{"archive_buffered":false}`, []string{"-archive-buffered", "-archive-binary"}, true, 0},
		{"disabled", enabled, []string{"-no-archive"}, false, 0},
		{"bad config", `{"archive_buffered":"yes"}`, nil, false, 1},
		{"bad flag", "{}", []string{"-archive-buffered=maybe"}, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			withStubs(t, nil, nil, func(captured *tea.Model) {
				args := append([]string{"-config", path, "-remote", "test", "-remote-iface", "eth0"}, tc.flags...)
				if code := run(args, devNull(t)); code != tc.code {
					t.Fatalf("buffered exit %d want %d", code, tc.code)
				}
				if tc.code != 0 {
					if *captured != nil {
						t.Fatal("started with invalid queue")
					}
					return
				}
				help, _ := (*captured).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
				if strings.Contains(help.View(), "Buffered archive queue") != tc.buffered {
					t.Fatalf("buffered queue want %t: %s", tc.buffered, help.View())
				}
			})
		})
	}
}
