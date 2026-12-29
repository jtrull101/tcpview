package main

import (
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestLoadConfig_ParsesAllFields reads an archive location, a fractional cap and an explicit opt-out.
func TestLoadConfig_ParsesAllFields(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{"archive_dir": "/tmp/foo", "archive_cap_gib": 2.5, "no_archive": true}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig error: %v", err)
	}
	if cfg.ArchiveDir != "/tmp/foo" {
		t.Fatalf("ArchiveDir = %q, want /tmp/foo", cfg.ArchiveDir)
	}
	if cfg.ArchiveCapGiB == nil || *cfg.ArchiveCapGiB != 2.5 {
		t.Fatalf("ArchiveCapGiB = %v, want 2.5", cfg.ArchiveCapGiB)
	}
	if cfg.NoArchive == nil || !*cfg.NoArchive {
		t.Fatalf("NoArchive = %v, want true", cfg.NoArchive)
	}
}

// TestMergeArchiveConfig_ConfigFileFillsUnsetFlags applies settings when no flag is present.
func TestMergeArchiveConfig_ConfigFileFillsUnsetFlags(t *testing.T) {
	t.Parallel()
	defaults := archiveConfig{dir: "default-dir", capGiB: 1.0, disabled: false}
	cfg := Config{ArchiveDir: "config-dir", ArchiveCapGiB: new(5.0), NoArchive: new(true)}

	got := mergeArchiveConfig(defaults, map[string]bool{}, cfg)
	want := archiveConfig{dir: "config-dir", capGiB: 5.0, disabled: true}
	if got != want {
		t.Fatalf("mergeArchiveConfig() = %+v, want %+v", got, want)
	}
}

// TestMergeArchiveConfig_ExplicitFlagsOverrideConfigFile preserves explicitly supplied options.
func TestMergeArchiveConfig_ExplicitFlagsOverrideConfigFile(t *testing.T) {
	t.Parallel()
	defaults := archiveConfig{dir: "flag-dir", capGiB: 3.0, disabled: true}
	cfg := Config{ArchiveDir: "config-dir", ArchiveCapGiB: new(5.0), NoArchive: new(false)}
	explicit := map[string]bool{"archive-dir": true, "archive-cap-gib": true, "no-archive": true}

	got := mergeArchiveConfig(defaults, explicit, cfg)
	if got != defaults {
		t.Fatalf("mergeArchiveConfig() = %+v, want unchanged flag defaults %+v (all explicit)", got, defaults)
	}
}

// TestLoadConfig_MissingFileReturnsZeroValueNoError preserves defaults for absent settings.
func TestLoadConfig_MissingFileReturnsZeroValueNoError(t *testing.T) {
	t.Parallel()
	cfg, err := loadConfig(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("loadConfig error: %v", err)
	}
	if cfg != (Config{}) {
		t.Fatalf("loadConfig on a missing file = %+v, want zero value", cfg)
	}
}

// TestLoadConfig_EmptyPathReturnsZeroValueNoError checks the empty configuration path.
func TestLoadConfig_EmptyPathReturnsZeroValueNoError(t *testing.T) {
	t.Parallel()
	cfg, err := loadConfig("")
	if err != nil {
		t.Fatalf("loadConfig(\"\") error: %v", err)
	}
	if cfg != (Config{}) {
		t.Fatalf("loadConfig(\"\") = %+v, want zero value", cfg)
	}
}

// TestLoadConfig_MalformedJSONErrors rejects incomplete settings.
func TestLoadConfig_MalformedJSONErrors(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	if _, err := loadConfig(path); err == nil {
		t.Fatal("loadConfig on malformed JSON returned no error")
	}
}

// TestLoadConfig_UnreadableFileErrors rejects directories and files denied by the host.
func TestLoadConfig_UnreadableFileErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got, err := loadConfig(dir); !errors.Is(err, os.ErrInvalid) || !strings.Contains(err.Error(), "expected a regular file") || got != (Config{}) {
		t.Fatalf("directory supplied configuration %v, error %v", got, err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		path := filepath.Join(dir, "secret.json")
		if err := os.WriteFile(path, []byte("{}"), 0o000); err != nil {
			t.Fatalf("WriteFile error: %v", err)
		}
		if _, err := loadConfig(path); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("loadConfig on an unreadable file returned %v", err)
		}
	}
}

// TestMergeArchiveConfig_ZeroConfigLeavesDefaultsUnchanged keeps defaults for unspecified fields.
func TestMergeArchiveConfig_ZeroConfigLeavesDefaultsUnchanged(t *testing.T) {
	t.Parallel()
	defaults := archiveConfig{dir: "d", capGiB: 1.0, disabled: false}
	got := mergeArchiveConfig(defaults, map[string]bool{}, Config{})
	if got != defaults {
		t.Fatalf("mergeArchiveConfig() = %+v, want unchanged %+v for a zero-value Config", got, defaults)
	}
}

// TestLoadConfig_Load_ManyParsesFast exercises repeated opens and parses on disk.
func TestLoadConfig_Load_ManyParsesFast(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"archive_dir":"/x","archive_cap_gib":1}`), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	for i := 0; i < 50_000; i++ {
		if _, err := loadConfig(path); err != nil {
			t.Fatalf("iteration %d: loadConfig error: %v", i, err)
		}
	}
}

// TestMergeArchiveConfig_Stress_ExhaustiveExplicitCombinations checks all combinations of directory, cap and opt-out flags.
func TestMergeArchiveConfig_Stress_ExhaustiveExplicitCombinations(t *testing.T) {
	t.Parallel()
	defaults := archiveConfig{dir: "flag", capGiB: 1.0, disabled: false}
	cfg := Config{ArchiveDir: "cfg", ArchiveCapGiB: new(9.0), NoArchive: new(true)}

	flags := []string{"archive-dir", "archive-cap-gib", "no-archive"}
	for mask := 0; mask < 1<<len(flags); mask++ {
		explicit := map[string]bool{}
		for i, name := range flags {
			if mask&(1<<i) != 0 {
				explicit[name] = true
			}
		}
		got := mergeArchiveConfig(defaults, explicit, cfg)

		wantDir := cfg.ArchiveDir
		if explicit["archive-dir"] {
			wantDir = defaults.dir
		}
		wantCap := *cfg.ArchiveCapGiB
		if explicit["archive-cap-gib"] {
			wantCap = defaults.capGiB
		}
		wantDisabled := *cfg.NoArchive
		if explicit["no-archive"] {
			wantDisabled = defaults.disabled
		}

		if got.dir != wantDir || got.capGiB != wantCap || got.disabled != wantDisabled {
			t.Fatalf("mask=%03b: mergeArchiveConfig() = %+v, want dir=%q cap=%v disabled=%v", mask, got, wantDir, wantCap, wantDisabled)
		}
	}
}

// TestLoadConfig_Chaos_RandomBytesNeverPanic exercises malformed settings with a reproducible byte sequence.
func TestLoadConfig_Chaos_RandomBytesNeverPanic(t *testing.T) {
	t.Parallel()
	rng := rand.NewChaCha8([32]byte{3})
	for i := 0; i < 300; i++ {
		const sizeLimit = 200
		data := make([]byte, rng.Uint64()%sizeLimit)
		if n, err := rng.Read(data); err != nil || n != len(data) {
			t.Fatalf("test data %d of %d bytes: %v", n, len(data), err)
		}
		path := filepath.Join(t.TempDir(), "chaos.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatalf("WriteFile error: %v", err)
		}
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("loadConfig panicked on iteration %d: %v", i, rec)
				}
			}()
			_, _ = loadConfig(path)
		}()
	}
}

// TestMergeArchiveConfig_Chaos_NilNoArchivePointerNeverPanics covers an omitted archive toggle.
func TestMergeArchiveConfig_Chaos_NilNoArchivePointerNeverPanics(t *testing.T) {
	t.Parallel()
	defaults := archiveConfig{dir: "d", capGiB: 1.0}
	cfg := Config{ArchiveDir: "c", ArchiveCapGiB: new(2.0), NoArchive: nil}
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				t.Fatalf("mergeArchiveConfig panicked with a nil NoArchive: %v", rec)
			}
		}()
		_ = mergeArchiveConfig(defaults, map[string]bool{}, cfg)
	}()
}

// TestDefaultConfigPathFor_WindowsUsesAppData verifies roaming and home fallback without changing the environment.
func TestDefaultConfigPathFor_WindowsUsesAppData(t *testing.T) {
	t.Parallel()
	const roaming = `C:\Users\me\AppData\Roaming`
	home := t.TempDir()
	dirs := configDirectories{
		user: func() (string, error) { return roaming, nil },
		home: func() (string, error) { return home, nil },
	}
	if got := defaultConfigPathFor("windows", dirs); got != filepath.Join(roaming, "tcpview", "config.json") {
		t.Fatalf("unexpected roaming config %q", got)
	}
	dirs.user = func() (string, error) { return "", os.ErrNotExist }
	if got := defaultConfigPathFor("windows", dirs); got != filepath.Join(home, ".config", "tcpview", "config.json") {
		t.Fatalf("unexpected home fallback %q", got)
	}
}

// TestDefaultConfigPathFor_XDGWinsEverywhere checks the explicit root on each supported platform.
func TestDefaultConfigPathFor_XDGWinsEverywhere(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, goos := range []string{"linux", "darwin", "windows"} {
		if got := defaultConfigPathFor(goos, configDirectories{xdg: dir}); got != filepath.Join(dir, "tcpview", "config.json") {
			t.Errorf("defaultConfigPathFor(%s) = %q, want it under $XDG_CONFIG_HOME", goos, got)
		}
	}
}

// TestDefaultConfigPathFor_UnixUsesDotConfig also covers a missing home on any host.
func TestDefaultConfigPathFor_UnixUsesDotConfig(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for _, goos := range []string{"linux", "darwin"} {
		dirs := configDirectories{home: func() (string, error) { return home, nil }}
		if got := defaultConfigPathFor(goos, dirs); got != filepath.Join(home, ".config", "tcpview", "config.json") {
			t.Errorf("defaultConfigPathFor(%s) = %q, want ~/.config/tcpview/config.json", goos, got)
		}
		dirs.home = func() (string, error) { return "", os.ErrNotExist }
		if got := defaultConfigPathFor(goos, dirs); got != "" {
			t.Errorf("unexpected default %q without a home", got)
		}
	}
}

// TestConfigIdentity rejects replacement files with the original size and modification time.
func TestConfigIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		replace bool
		want    error
	}{
		{"replaced", true, os.ErrInvalid},
		{"removed", false, os.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "selected.json")
			backup := filepath.Join(dir, "original.json")
			const original = `{"archive_dir":"safe"}`
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			info, err := capture.InspectInput(path)
			if err != nil {
				t.Fatal(err)
			}
			move := func(from, to string) {
				t.Helper()
				if err := os.Rename(from, to); err != nil {
					t.Fatal(err)
				}
			}
			test := chaos.Builder{
				Name: "config replacement",
				Faults: []chaos.Fault{{
					Inject: func() {
						move(path, backup)
						if tc.replace {
							if err := os.WriteFile(path, []byte(`{"archive_dir":"fake"}`), 0600); err != nil {
								t.Fatal(err)
							}
							if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
								t.Fatal(err)
							}
						}
					},
					Remediate: func() {
						if tc.replace {
							move(path, filepath.Join(dir, "other.json"))
						}
						move(backup, path)
					},
				}},
				During: []func(*testing.T){func(t *testing.T) {
					data, err := readConfigFile(path, info)
					if !errors.Is(err, tc.want) || data != nil {
						t.Fatalf("substitute supplied %q, error %v", data, err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					data, err := readConfigFile(path, info)
					if err != nil || string(data) != original {
						t.Fatalf("restored %q, error %v", data, err)
					}
				}},
			}
			test.Build()(t)
		})
	}
}

// TestConfigEnvironment gives the executable its own default location and a malformed settings file.
// A zero cap prevents capture if the executable accidentally misses the file.
func TestConfigEnvironment(t *testing.T) {
	t.Parallel()
	executable := buildSummaryCLI(t)
	for _, tc := range []struct {
		name     string
		explicit bool
	}{
		{"native default", false},
		{"XDG override", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			app := filepath.Join(home, "roaming")
			root, xdg := filepath.Join(home, ".config"), ""
			if runtime.GOOS == "windows" {
				root = app
			}
			if tc.explicit {
				xdg = filepath.Join(home, "xdg")
				root = xdg
			}
			dir := filepath.Join(root, "tcpview")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), executable, "-archive-cap-gib", "0")
			cmd.Dir = home
			cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+xdg, "HOME="+home, "USERPROFILE="+home, "AppData="+app)
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(output), "config: parse "+path) {
				t.Fatalf("unexpected default path: %v %s", err, output)
			}
		})
	}
}

// TestConfigFileSeparator prevents path normalization from silently selecting a file.
func TestConfigFileSeparator(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"archive_dir":"wrong"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadConfig(path + string(os.PathSeparator)); err == nil || got != (Config{}) {
		t.Fatalf("trailing separator read %v, error %v", got, err)
	}
}
