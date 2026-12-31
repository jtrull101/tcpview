package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

// Config is the optional JSON config file's shape - every field is
// optional, and only ever supplies a default: an explicit CLI flag always
// wins over whatever's in the config file (see mergeArchiveConfig).
type Config struct {
	ArchiveDir          string   `json:"archive_dir,omitempty"`
	ArchiveCapGiB       *float64 `json:"archive_cap_gib,omitempty"`
	ArchiveBuffered     bool     `json:"archive_buffered,omitempty"`
	ArchiveBinary       bool     `json:"archive_binary,omitempty"`
	ArchiveMetadataOnly bool     `json:"archive_metadata_only,omitempty"`
	NoArchive           *bool    `json:"no_archive,omitempty"`
}

// defaultConfigPath uses the current OS to select the optional settings file.
func defaultConfigPath() string {
	return defaultConfigPathFor(runtime.GOOS, configDirectories{
		xdg: os.Getenv("XDG_CONFIG_HOME"), user: os.UserConfigDir, home: os.UserHomeDir,
	})
}

// configDirectories provides one invocation's environment without changing process-wide settings.
type configDirectories struct {
	xdg        string
	user, home func() (string, error)
}

// defaultConfigPathFor prefers XDG, then Windows roaming settings, then the home directory.
func defaultConfigPathFor(goos string, dirs configDirectories) string {
	if dirs.xdg != "" {
		return filepath.Join(dirs.xdg, "tcpview", "config.json")
	}
	if goos == "windows" {
		if dir, err := dirs.user(); err == nil {
			return filepath.Join(dir, "tcpview", "config.json")
		}
	}
	home, err := dirs.home()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "tcpview", "config.json")
}

// loadConfig treats only an initially absent file or an empty path as unspecified settings.
func loadConfig(path string) (Config, error) {
	if path == "" {
		return Config{}, nil
	}
	// Config links may point outside their parent, unlike packet input paths.
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("config: resolve %s: %w", path, err)
	}
	info, err := capture.InspectInput(target)
	if err != nil {
		return Config{}, fmt.Errorf("config: inspect %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return Config{}, fmt.Errorf("config: expected a regular file at %s: %w", path, os.ErrInvalid)
	}
	data, err := readConfigFile(target, info)
	if err != nil {
		return Config{}, fmt.Errorf("config: read %s: %w", path, err)
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, fmt.Errorf("config: parse %s: %w", path, err)
	}
	return c, nil
}

// readConfigFile verifies the opened file before consuming any settings. The Unix open is nonblocking.
func readConfigFile(path string, expected os.FileInfo) (data []byte, err error) {
	f, err := store.OpenCaptureFile(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	actual, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !actual.Mode().IsRegular() || !os.SameFile(expected, actual) {
		return nil, fmt.Errorf("file changed before open: %w", os.ErrInvalid)
	}
	return io.ReadAll(f)
}

// mergeArchiveConfig resolves the final archiveConfig from three layers,
// highest precedence first: explicit CLI flags (tracked via explicitFlags,
// as populated by flag.FlagSet.Visit - it only visits flags the user
// actually passed), then the config file, then flagDefaults (whatever the
// flags resolved to otherwise, i.e. their built-in defaults).
//
// Pure and side-effect-free on purpose, so precedence logic is testable
// without actually parsing flags or touching a real config file.
func mergeArchiveConfig(flagDefaults archiveConfig, explicitFlags map[string]bool, cfg Config) archiveConfig {
	ac := flagDefaults

	if !explicitFlags["archive-dir"] && cfg.ArchiveDir != "" {
		ac.dir = cfg.ArchiveDir
	}
	if !explicitFlags["archive-cap-gib"] && cfg.ArchiveCapGiB != nil {
		ac.capGiB = *cfg.ArchiveCapGiB
	}
	if !explicitFlags["archive-buffered"] {
		ac.buffered = cfg.ArchiveBuffered
	}
	if !explicitFlags["archive-binary"] {
		ac.binary = cfg.ArchiveBinary
	}
	if !explicitFlags["archive-metadata-only"] {
		ac.metadataOnly = cfg.ArchiveMetadataOnly
	}
	if !explicitFlags["no-archive"] && cfg.NoArchive != nil {
		ac.disabled = *cfg.NoArchive
	}

	return ac
}
