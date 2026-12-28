// Command tcpview is a TUI network traffic analyzer: pick an interface
// (or a remote host over SSH) and live-tail decoded packets, no tcpdump
// syntax required.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/remote"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/ui"
)

// runTeaProgram is a seam over actually launching the TUI against a real
// terminal, swapped out in tests so flag validation and model wiring are
// testable without a TTY (tea.NewProgram.Run needs a real terminal and
// would hang or misbehave under `go test`).
var runTeaProgram = func(m tea.Model) error {
	return runProgram(tea.NewProgram(m, tea.WithAltScreen()))
}

// runProgram collects terminal and capture failures from the final model.
func runProgram(program *tea.Program) error {
	final, err := program.Run()
	// Startup failures can return a nil model.
	if model, ok := final.(ui.Model); ok {
		model.Shutdown()
		return errors.Join(err, model.ShutdownError())
	}
	return err
}

// checkCapturePrivilegesFn is a seam over checkCapturePrivileges (see
// privileges.go), swapped out in tests so the rest of runLocal's wiring is
// testable regardless of the privilege level `go test` happens to run
// under.
var checkCapturePrivilegesFn = checkCapturePrivileges

// newRemoteSource is a seam over remote.New, swapped out in tests so
// runRemote's wiring is testable without actually spawning a real ssh
// subprocess and leaving its background reconnect loop running after the
// test returns.
var newRemoteSource = func(opts remote.Options) (capture.Source, error) {
	return remote.New(opts)
}

// listRemoteInterfaces is a seam over remote.ListInterfaces, swapped out
// in tests so runRemote's wiring is testable without a real ssh round
// trip.
var listRemoteInterfaces = remote.ListInterfaces

// listLocalInterfaces is a seam over capture.ListInterfaces, swapped out
// in tests so runLocal's wiring doesn't depend on the machine running
// them having libpcap (or, on Windows, Npcap) installed.
var listLocalInterfaces = capture.ListInterfaces

// newArchiveFn is a seam over store.NewArchive, swapped out in tests so
// archive wiring is testable without touching the real filesystem default
// location.
var newArchiveFn = store.NewArchive

// version is overridden at release-build time via
// `-ldflags "-X main.version=vX.Y.Z"` (see .github/workflows/release.yml).
// Left as "dev" for ordinary `go build`/`go run` invocations.
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// run routes command results to standard output and diagnostics to stderr.
func run(args []string, stderr *os.File) int {
	return runWithOutput(args, os.Stdout, stderr)
}

// singleInputFlag rejects duplicate source and filter arguments even when the first value was empty.
func singleInputFlag(fs *flag.FlagSet, name, usage string) *string {
	var value string
	var seen bool
	fs.Func(name, usage, func(input string) error {
		if seen {
			return fmt.Errorf("specify -%s only once", name)
		}
		seen = true
		value = input
		return nil
	})
	return &value
}

// runWithOutput keeps machine-readable output separate from diagnostics.
func runWithOutput(args []string, stdout io.Writer, stderr *os.File) int {
	fs := flag.NewFlagSet("tcpview", flag.ContinueOnError)
	fs.SetOutput(stderr)
	summary := fs.Bool("summary", false, "print a JSON summary of -read and exit")
	expression := singleInputFlag(fs, "filter", "one display filter for -summary")
	readPath := singleInputFlag(fs, "read", "browse one uncompressed PCAP or PCAPNG `file` read-only")
	remoteHost := singleInputFlag(fs, "remote", "capture on a remote host over SSH, e.g. user@host")
	remoteTcpdump := fs.String("remote-tcpdump", "tcpdump", `remote tcpdump command (with -remote), e.g. "sudo -n tcpdump" when the SSH user isn't root`)
	remoteIface := singleInputFlag(fs, "remote-iface", "remote interface to start capturing on (with -remote; omit to pick from the remote's interface list)")
	archiveDir := fs.String("archive-dir", defaultArchiveDir(), "directory for the on-disk rewind archive")
	archiveCapGiB := fs.Float64("archive-cap-gib", 1.0, "max total disk space (GiB) the rewind archive may use")
	hddArchive := fs.Bool("archive-hdd", false, "schedule Linux writeback and compact summaries (requires -archive-binary and -archive-buffered)")
	bufferedArchive := fs.Bool("archive-buffered", false, "allow 125,000 waiting frames and 128 MiB of pending payloads for disk stalls")
	binaryArchive := fs.Bool("archive-binary", false, "write compact binary rewind segments instead of JSONL")
	metadataOnly := fs.Bool("archive-metadata-only", false, "omit frame bytes and free-form summaries from disk history")
	noArchive := fs.Bool("no-archive", false, "disable the on-disk rewind archive (rewind is then limited to what's still in memory)")
	configPath := fs.String("config", defaultConfigPath(), "path to an optional JSON config file (archive_dir, archive_cap_gib, archive_binary, archive_buffered, archive_metadata_only, no_archive) - explicit flags always override it")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stderr, "tcpview %s\n", version)
		return 0
	}

	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })

	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "tcpview: unexpected positional argument, use -read FILE to open a capture")
		return 2
	}
	if *summary && !explicit["read"] || explicit["filter"] && !*summary {
		fmt.Fprintln(stderr, "tcpview: -summary requires -read and -filter requires -summary")
		return 2
	}
	remoteRequested := explicit["remote"] || explicit["remote-iface"] || explicit["remote-tcpdump"]
	if explicit["read"] {
		if *readPath == "" || remoteRequested {
			fmt.Fprintln(stderr, "tcpview: -read requires a file and cannot be combined with remote capture flags")
			return 2
		}
		if *summary {
			return runSummary(*readPath, *expression, stdout, stderr)
		}
		return runOffline(*readPath, stderr)
	}
	if remoteRequested && *remoteHost == "" {
		fmt.Fprintln(stderr, "tcpview: remote capture requires a nonempty -remote host")
		return 2
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "tcpview: %v\n", err)
		return 1
	}

	ac := mergeArchiveConfig(
		archiveConfig{buffered: *bufferedArchive, binary: *binaryArchive, metadataOnly: *metadataOnly, disabled: *noArchive, dir: *archiveDir, capGiB: *archiveCapGiB},
		explicit,
		cfg,
	)
	ac.hdd = *hddArchive
	if ac.hdd && (ac.disabled || !ac.binary || !ac.buffered) {
		fmt.Fprintln(stderr, "tcpview: -archive-hdd requires enabled binary and buffered archiving")
		return 2
	}
	if !ac.disabled && !ac.validCap() {
		fmt.Fprintln(stderr, "tcpview: archive cap (-archive-cap-gib, or archive_cap_gib in the config file) must be at least 1 byte and less than 8 EiB, or use -no-archive to disable it")
		return 2
	}

	if *remoteHost != "" {
		return runRemote(remote.Options{Host: *remoteHost, Iface: *remoteIface, TcpdumpPath: *remoteTcpdump}, ac, stderr)
	}
	return runLocal(ac, stderr)
}

// archiveConfig bundles the CLI-configurable rewind-archive settings so
// runLocal/runRemote share one setup path.
type archiveConfig struct {
	hdd          bool
	buffered     bool
	binary       bool
	metadataOnly bool
	disabled     bool
	dir          string
	capGiB       float64
}

const bytesPerGiB = 1 << 30

// validCap rejects nonfinite values and caps that truncate to zero or overflow signed byte counts.
func (ac archiveConfig) validCap() bool {
	const byteLimit = 1 << 63
	bytes := ac.capGiB * bytesPerGiB
	return bytes >= 1 && bytes < byteLimit
}

func defaultArchiveDir() string {
	if cache, err := os.UserCacheDir(); err == nil {
		return filepath.Join(cache, "tcpview", "archive")
	}
	return filepath.Join(os.TempDir(), "tcpview-archive")
}

// setupArchive opens the on-disk archive per ac, or returns (nil, nil, nil)
// if archiving is disabled. Callers should defer closing the returned
// Archive (if non-nil) once the TUI exits.
func setupArchive(ac archiveConfig) (*store.Archive, *store.ArchiveReader, error) {
	if ac.disabled {
		return nil, nil, nil
	}
	session := store.NewArchiveSession()
	a, err := newArchiveFn(store.ArchiveOptions{
		HDD:           ac.hdd,
		Binary:        ac.binary,
		MetadataOnly:  ac.metadataOnly,
		Session:       session,
		Dir:           ac.dir,
		MaxTotalBytes: int64(ac.capGiB * bytesPerGiB),
	})
	if err != nil {
		return nil, nil, err
	}
	return a, session.Reader(ac.dir), nil
}

// runRemote captures on opts.Host; opts.Iface, if set, is the interface
// to start on.
func runRemote(opts remote.Options, ac archiveConfig, stderr *os.File) int {
	host, iface := opts.Host, opts.Iface
	open := func(name string) (capture.Source, error) {
		o := opts
		o.Iface = name
		return newRemoteSource(o)
	}

	// The remote's interface list feeds the picker (no -remote-iface) or
	// tab switching (with one). Only the former can't do without it.
	ifaces, listErr := listRemoteInterfaces(opts)

	var m ui.Model
	if iface == "" {
		if listErr != nil {
			fmt.Fprintf(stderr, "tcpview: %v\n(pass -remote-iface to capture on a known interface without listing them)\n", listErr)
			return 1
		}
		m = ui.NewModel(ifaces, open)
		m.SetRemoteHost(host)
	} else {
		src, err := open(iface)
		if err != nil {
			fmt.Fprintf(stderr, "tcpview: %v\n", err)
			return 1
		}
		m = ui.NewModelWithSource(fmt.Sprintf("%s (%s)", host, iface), src)
		m.SetRemoteHost(host)
		if listErr == nil {
			m.SetInterfaces(ifaces, open, iface)
		} else {
			m.SetStatus(fmt.Sprintf("interface switching unavailable: %v", listErr))
		}
	}

	return runLive(m, ac, stderr)
}

// runLocal starts the interface picker after checking capture access.
func runLocal(ac archiveConfig, stderr *os.File) int {
	if err := checkCapturePrivilegesFn(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	ifaces, err := listLocalInterfaces()
	if err != nil {
		fmt.Fprintf(stderr, "tcpview: %v\n", err)
		return 1
	}

	open := func(name string) (capture.Source, error) {
		return capture.NewLive(capture.Options{Iface: name, Promiscuous: true})
	}

	return runLive(ui.NewModel(ifaces, open), ac, stderr)
}

// runLive applies the same retention and queue policy to local and SSH capture.
func runLive(m ui.Model, ac archiveConfig, stderr *os.File) int {
	if a, r, err := setupArchive(ac); err != nil {
		fmt.Fprintf(stderr, "tcpview: archive: %v\n", err)
		return 1
	} else if a != nil {
		defer func() {
			if err := a.Close(); err != nil {
				fmt.Fprintf(stderr, "tcpview: archive: %v\n", err)
			}
		}()
		m.EnableArchive(a, r)
		if ac.buffered {
			m.EnableArchiveBuffering()
		}
	}

	if err := runTeaProgram(m); err != nil {
		fmt.Fprintf(stderr, "tcpview: %v\n", err)
		return 1
	}
	return 0
}

// runOffline keeps the input open only for the lifetime of the browser.
func runOffline(path string, stderr *os.File) int {
	file, err := capture.OpenOffline(path)
	if err == nil {
		model := ui.NewOfflineModel(fmt.Sprintf("%q", filepath.Base(path)), file)
		err = errors.Join(runTeaProgram(model), file.Close())
	}
	if err != nil {
		fmt.Fprintf(stderr, "tcpview: %v\n", err)
		return 1
	}
	return 0
}

// runSummary validates the filter before opening a read-only file and writes exactly one report.
func runSummary(path, expression string, stdout, stderr io.Writer) int {
	query, err := filter.ParseExpression(expression)
	if err != nil {
		fmt.Fprintf(stderr, "tcpview: invalid filter: %v\n", err)
		return 2
	}
	file, err := capture.OpenOffline(path)
	if err == nil {
		var matches []int
		for i := range file.Len() {
			if query.MatchesView(file.View(i)) {
				matches = append(matches, i)
			}
		}
		err = errors.Join(json.NewEncoder(stdout).Encode(file.Summary(matches)), file.Close())
	}
	if err != nil {
		fmt.Fprintf(stderr, "tcpview: summary: %v\n", err)
		return 1
	}
	return 0
}
