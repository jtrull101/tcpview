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
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/filter"
	"github.com/jtrull101/tcpview/internal/remote"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/ui"
)

// command owns the terminal, capture and storage operations used by one invocation.
type command struct {
	runTerminal          func(tea.Model) error
	checkPrivileges      func() error
	newRemoteSource      func(remote.Options) (capture.Source, error)
	listRemoteInterfaces func(remote.Options) ([]capture.Interface, error)
	listLocalInterfaces  func() ([]capture.Interface, error)
	newArchive           func(store.ArchiveOptions) (*store.Archive, error)
	closeArchive         func(*store.Archive) error
}

// newCommand connects the CLI to the native terminal, interfaces and archive.
func newCommand() command {
	return command{
		runTerminal: func(m tea.Model) error {
			return runProgram(tea.NewProgram(m, tea.WithAltScreen()))
		},
		checkPrivileges: checkCapturePrivileges,
		newRemoteSource: func(opts remote.Options) (capture.Source, error) {
			return remote.New(opts)
		},
		listRemoteInterfaces: remote.ListInterfaces,
		listLocalInterfaces:  capture.ListInterfaces,
		newArchive:           store.NewArchive,
		closeArchive:         (*store.Archive).Close,
	}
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

// version is overridden at release-build time via
// `-ldflags "-X main.version=vX.Y.Z"` (see .github/workflows/release.yml).
// Left as "dev" for ordinary `go build`/`go run` invocations.
var version = "dev"

// main passes the command exit status to the operating system.
func main() {
	os.Exit(newCommand().run(os.Args[1:], os.Stderr))
}

// run routes command results to standard output and diagnostics to stderr.
func (cli command) run(args []string, stderr io.Writer) int {
	return cli.runWithOutput(args, os.Stdout, stderr)
}

// completeWriter converts a silent partial write into an error for encoders and diagnostics.
type completeWriter struct {
	out io.Writer
}

// Write preserves the underlying error, including an error after a full byte count.
func (w completeWriter) Write(buf []byte) (int, error) {
	n, err := w.out.Write(buf)
	if err == nil && n != len(buf) {
		return n, io.ErrShortWrite
	}
	return n, err
}

// diagnostic returns the requested exit status only when the entire message reached stderr.
func diagnostic(stderr io.Writer, status int, message string) int {
	if _, err := fmt.Fprintln(completeWriter{stderr}, message); err != nil {
		return 1
	}
	return status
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
func (cli command) runWithOutput(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tcpview", flag.ContinueOnError)
	var usage strings.Builder
	fs.SetOutput(&usage)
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
		return diagnostic(stderr, 2, strings.TrimSuffix(usage.String(), "\n"))
	}
	if *showVersion {
		return diagnostic(stderr, 0, "tcpview "+version)
	}

	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })

	if fs.NArg() != 0 {
		return diagnostic(stderr, 2, "tcpview: unexpected positional argument, use -read FILE to open a capture")
	}
	if *summary && !explicit["read"] || explicit["filter"] && !*summary {
		return diagnostic(stderr, 2, "tcpview: -summary requires -read and -filter requires -summary")
	}
	remoteRequested := explicit["remote"] || explicit["remote-iface"] || explicit["remote-tcpdump"]
	if explicit["read"] {
		if *readPath == "" || remoteRequested {
			return diagnostic(stderr, 2, "tcpview: -read requires a file and cannot be combined with remote capture flags")
		}
		if *summary {
			return runSummary(*readPath, *expression, stdout, stderr)
		}
		return cli.runOffline(*readPath, stderr)
	}
	if remoteRequested && *remoteHost == "" {
		return diagnostic(stderr, 2, "tcpview: remote capture requires a nonempty -remote host")
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return diagnostic(stderr, 1, fmt.Sprintf("tcpview: %v", err))
	}

	ac := mergeArchiveConfig(
		archiveConfig{buffered: *bufferedArchive, binary: *binaryArchive, metadataOnly: *metadataOnly, disabled: *noArchive, dir: *archiveDir, capGiB: *archiveCapGiB},
		explicit,
		cfg,
	)
	ac.hdd = *hddArchive
	if ac.hdd && (ac.disabled || !ac.binary || !ac.buffered) {
		return diagnostic(stderr, 2, "tcpview: -archive-hdd requires enabled binary and buffered archiving")
	}
	if !ac.disabled && !ac.validCap() {
		return diagnostic(stderr, 2, "tcpview: archive cap (-archive-cap-gib, or archive_cap_gib in the config file) must be at least 1 byte and less than 8 EiB, or use -no-archive to disable it")
	}

	if *remoteHost != "" {
		return cli.runRemote(remote.Options{Host: *remoteHost, Iface: *remoteIface, TcpdumpPath: *remoteTcpdump}, ac, stderr)
	}
	return cli.runLocal(ac, stderr)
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
func (cli command) setupArchive(ac archiveConfig) (*store.Archive, *store.ArchiveReader, error) {
	if ac.disabled {
		return nil, nil, nil
	}
	session := store.NewArchiveSession()
	a, err := cli.newArchive(store.ArchiveOptions{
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
func (cli command) runRemote(opts remote.Options, ac archiveConfig, stderr io.Writer) int {
	host, iface := opts.Host, opts.Iface
	open := func(name string) (capture.Source, error) {
		o := opts
		o.Iface = name
		return cli.newRemoteSource(o)
	}

	// The remote's interface list feeds the picker (no -remote-iface) or
	// tab switching (with one). Only the former can't do without it.
	ifaces, listErr := cli.listRemoteInterfaces(opts)

	var m ui.Model
	if iface == "" {
		if listErr != nil {
			return diagnostic(stderr, 1, fmt.Sprintf("tcpview: %v\n(pass -remote-iface to capture on a known interface without listing them)", listErr))
		}
		m = ui.NewModel(ifaces, open)
		m.SetRemoteHost(host)
	} else {
		src, err := open(iface)
		if err != nil {
			return diagnostic(stderr, 1, fmt.Sprintf("tcpview: %v", err))
		}
		m = ui.NewModelWithSource(fmt.Sprintf("%s (%s)", host, iface), src)
		m.SetRemoteHost(host)
		if listErr == nil {
			m.SetInterfaces(ifaces, open, iface)
		} else {
			m.SetStatus(fmt.Sprintf("interface switching unavailable: %v", listErr))
		}
	}

	return cli.runLive(m, ac, stderr)
}

// runLocal starts the interface picker after checking capture access.
func (cli command) runLocal(ac archiveConfig, stderr io.Writer) int {
	if err := cli.checkPrivileges(); err != nil {
		return diagnostic(stderr, 1, err.Error())
	}

	ifaces, err := cli.listLocalInterfaces()
	if err != nil {
		return diagnostic(stderr, 1, fmt.Sprintf("tcpview: %v", err))
	}

	open := func(name string) (capture.Source, error) {
		return capture.NewLive(capture.Options{Iface: name, Promiscuous: true})
	}

	return cli.runLive(ui.NewModel(ifaces, open), ac, stderr)
}

// runLive applies the same retention policy to local and SSH capture and reports final close errors.
func (cli command) runLive(m ui.Model, ac archiveConfig, stderr io.Writer) (status int) {
	if a, r, err := cli.setupArchive(ac); err != nil {
		// An explicitly selected remote interface may already be streaming.
		m.Shutdown()
		return diagnostic(stderr, 1, fmt.Sprintf("tcpview: archive: %v", errors.Join(err, m.ShutdownError())))
	} else if a != nil {
		defer func() {
			if err := cli.closeArchive(a); err != nil {
				status = diagnostic(stderr, 1, fmt.Sprintf("tcpview: archive: %v", err))
			}
		}()
		m.EnableArchive(a, r)
		if ac.buffered {
			m.EnableArchiveBuffering()
		}
	}

	if err := cli.runTerminal(m); err != nil {
		return diagnostic(stderr, 1, fmt.Sprintf("tcpview: %v", err))
	}
	return 0
}

// runOffline keeps the input open only for the lifetime of the browser.
func (cli command) runOffline(path string, stderr io.Writer) int {
	file, err := capture.OpenOffline(path)
	if err == nil {
		model := ui.NewOfflineModel(fmt.Sprintf("%q", filepath.Base(path)), file)
		err = errors.Join(cli.runTerminal(model), file.Close())
	}
	if err != nil {
		return diagnostic(stderr, 1, fmt.Sprintf("tcpview: %v", err))
	}
	return 0
}

// runSummary validates the filter before opening a read-only file and writes exactly one report.
func runSummary(path, expression string, stdout, stderr io.Writer) int {
	query, err := filter.ParseExpression(expression)
	if err != nil {
		return diagnostic(stderr, 2, fmt.Sprintf("tcpview: invalid filter: %v", err))
	}
	file, err := capture.OpenOffline(path)
	if err == nil {
		var matches []int
		for i := range file.Len() {
			if query.MatchesView(file.View(i)) {
				matches = append(matches, i)
			}
		}
		err = errors.Join(json.NewEncoder(completeWriter{stdout}).Encode(file.Summary(matches)), file.Close())
	}
	if err != nil {
		return diagnostic(stderr, 1, fmt.Sprintf("tcpview: summary: %v", err))
	}
	return 0
}
