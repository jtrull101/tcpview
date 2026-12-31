# tcpview

A terminal UI network traffic analyzer. No more remembering interface names, ports, or `tcpdump` filter syntax up front: pick an interface (or a remote host over SSH) from a list, watch decoded traffic live, filter it interactively, and rewind to see what already passed.

The [user guide](docs/index.md) covers this source checkout. Released binaries may have fewer features.

## Contents

- [Features](#features)
- [A tour, in screenshots](#a-tour-in-screenshots)
  - [No `tcpdump -D` required](#no-tcpdump--d-required)
  - [Flip through interfaces without restarting](#flip-through-interfaces-without-restarting)
  - [Remote hosts get the same picker](#remote-hosts-get-the-same-picker)
  - [Filtering is live, not a restart](#filtering-is-live-not-a-restart)
  - [Rewind: the actually novel part](#rewind-the-actually-novel-part)
  - [Packet detail, down to the bytes](#packet-detail-down-to-the-bytes)
  - [Full keybinding reference, always one keypress away](#full-keybinding-reference-always-one-keypress-away)
- [Installing a release binary](#installing-a-release-binary)
  - [Verify build provenance](#verify-build-provenance)
  - [Windows](#windows)
- [Building](#building)
- [Running](#running)
  - [Browse a saved capture](#browse-a-saved-capture)
  - [Summarize a capture without a terminal](#summarize-a-capture-without-a-terminal)
  - [Remote capture](#remote-capture)
  - [Keybindings](#keybindings)
  - [Capture health](#capture-health)
  - [Rewind archive flags](#rewind-archive-flags)
  - [Config file](#config-file)
- [Development](#development)
  - [Demo GIFs](#demo-gifs)
  - [CI / releases](#ci--releases)
- [License](#license)

![tcpview live-tailing TCP traffic on eth0, interface 1 of 14](docs/demo.gif)

## Features

- **Saved captures** - browse PCAP and PCAPNG files read-only with `-read`, or add `-summary` for JSON output.
- **Traffic analysis** - press `f` to follow a conversation or `d` to summarize the current selection.
- **Live capture** on a local interface via libpcap, or on a **remote host over SSH** (`ssh <host> tcpdump -i <iface> -U -w -`, piped and decoded locally - no agent to install on the remote box, just SSH access and `tcpdump`). The SSH connection carrying the capture is filtered out of it automatically.
- **Live interface switching** - press `i` mid-capture to reopen the interface list and jump straight to any interface, or `tab` / `shift+tab` to cycle to the next / previous one, without restarting - locally or on a remote host.
- **Interactive filtering** - press `/` and type a simple expression like `proto=tcp dport=443 src=10.0.0.0/24`, applied live against whatever's currently buffered.
- **Rewind** - press `←` to scrub backward through traffic that already scrolled off, `→` to scrub forward, `L` to jump back to live. Recent traffic is served from an in-memory ring; anything older comes from a bounded on-disk archive (see below).
- **Packet detail** - press `enter` on any row for a parsed field breakdown plus a hex+ASCII dump of the raw frame.
- **Export to pcapng** - press `e` to write whatever's currently shown (post-filter) to a real pcapng file, openable in Wireshark/tcpdump/etc, with each frame labeled with the link type it was actually captured with.
- **Help** - press `?` for a full keybinding reference at any time.

## A tour, in screenshots

Everything below is a real screenshot of real traffic captured on an actual machine while writing this - nothing staged or mocked.

### No `tcpdump -D` required

Launching with no arguments lists every capturable interface by name and description - including the real-but-easy-to-forget ones like `any` (capture on everything at once) alongside physical NICs, bridges, and `nflog`/`nfqueue`. Pick one with `↑`/`↓` + `enter`; no prior knowledge of interface names needed.

![Moving through the interface picker and selecting eth0, which starts live capture](docs/demo-picker.gif)

### Flip through interfaces without restarting

That first pick isn't final. Press `i` to bring the interface list back up with the cursor on whatever you're capturing now, and `enter` to move capture straight there - handy when the box has ten interfaces and the one you want isn't adjacent. `esc` leaves the list without disturbing the running capture, and re-picking the current interface is a no-op rather than a restart.

![Pressing i on a live eth0 capture, jumping six interfaces down the list to lo, then reopening the list and leaving it with esc](docs/demo-switch.gif)

For stepping between neighbours there's still `tab` / `shift+tab`, which moves capture to the next / previous interface in the same list, wrapping at either end. Bear in mind each step is a real switch: it closes the current capture and empties the view, so reaching a distant interface by tabbing throws away every capture in between - that's what `i` avoids. The header always shows which one you're on.

Each switch starts the view fresh for the new interface and keeps your active filter; with the on-disk archive enabled, the previous interface's buffered packets are archived rather than dropped, so rewind can still reach them (filter on `iface=` to tell them apart).

### Remote hosts get the same picker

`-remote user@host` on its own runs `tcpdump -D` on the host over SSH and lists *its* interfaces in the same picker (these two were taken over a real SSH session, to `localhost`):

![Interface picker listing a remote host's interfaces over SSH](docs/screenshot-remote-picker.png)

From there it's the same UI, including `tab` / `shift+tab` to switch the remote capture between interfaces:

![Live remote capture on root@localhost (lo), interface 3 of 10](docs/screenshot-remote-live.png)

### Filtering is live, not a restart

Press `/` and type an expression - `iface`, `src`, `dst`, `sport`, `dport`, `proto` - while packets keep flowing in the background underneath it. Hit `enter` and the view narrows instantly against the *existing* buffer - no re-capture, no dropped history. Here a noisy capture is narrowed to just the outbound HTTPS traffic, `proto=tcp dport=443`:

![Typing proto=tcp dport=443 while traffic streams, then the buffer narrowing to only matching packets](docs/demo-filter.gif)

### Rewind: the actually novel part

This is the feature a plain `tcpdump`/Wireshark live-capture session can't give you: scrub backward in time with `←`/`→` to see traffic that already scrolled off-screen, without having had to pre-emptively start a recording. Recent history comes from an in-memory ring; anything older is transparently pulled from a bounded on-disk archive that rotates and prunes itself (see [Rewind archive flags](#rewind-archive-flags) below) - the UI doesn't care which, it just shows you what was happening at that point in time, filters and all:

![Scrubbing backward with the left arrow into buffered history, then jumping back to live with L](docs/demo-rewind.gif)

### Packet detail, down to the bytes

`enter` opens the packet fields and hex dump in live, rewind and file views. Scroll with ↑/↓, page with Page Up/Down, or jump to the first or last line with Home/End. Offsets stay relative to the original frame. Press Esc, Enter or `q` to return.

![Opening a captured frame to its full breakdown and hex+ASCII dump, then returning to the table](docs/demo-detail.gif)

### Full keybinding reference, always one keypress away

`?` from anywhere in the live view:

![Opening the full keybinding help with ? and closing it again](docs/demo-help.gif)

## Installing a release binary

```sh
curl -sSL https://raw.githubusercontent.com/jtrull101/tcpview/main/install.sh | sh
sudo tcpview
```

Detects your OS/arch, downloads the matching asset from the [latest release](https://github.com/jtrull101/tcpview/releases), and installs it to `/usr/local/bin/tcpview`, using `sudo` for that one copy if the directory isn't writable. `/usr/local/bin` is on `sudo`'s `secure_path`, which is why plain `sudo tcpview` works afterwards; a directory like `~/.local/bin` isn't, so `sudo` wouldn't find it there. Override with `INSTALL_DIR=/somewhere` (the script then tells you to run it by full path if `sudo` won't find it); pin a version with `VERSION=v0.1.0`. Both go before `sh` in the pipe, e.g. `curl ... | INSTALL_DIR=$HOME/.local/bin sh`. Prebuilt binaries cover linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, and windows/amd64 (see [Windows](#windows) below; the script is for Linux and macOS). The installer requires a successful `SHA256SUMS` download and exactly one matching checksum for the selected asset. Releases without a checksum file cannot be installed with this script.

### Verify build provenance

The release workflow requests GitHub build attestations for the five platform archives and `SHA256SUMS` before publication. Older releases may lack attestations. The installer checks the downloaded checksum manifest only. To verify an attested archive separately, download it, set `tag` to the expected release tag and use the [GitHub CLI](https://cli.github.com/manual/gh_attestation_verify) before extracting it.

```fish
read -P 'Expected release tag: ' tag
gh attestation verify "tcpview-$tag-linux-amd64.tar.gz" --repo jtrull101/tcpview --signer-workflow jtrull101/tcpview/.github/workflows/release.yml --source-ref "refs/tags/$tag"
```

Substitute your platform archive or `SHA256SUMS` as needed. If verification fails, leave the archive unopened until you can confirm its origin.

The Linux binaries link libpcap statically (a minimal build, see `.github/libpcap/build.sh`), so they run on any glibc distro regardless of which libpcap soname it ships. They leave out libpcap's Bluetooth, D-Bus, USB and RDMA capture backends, so those pseudo-interfaces don't appear in the picker; build from source (below) if you need them.

Releases before static linking were built against Ubuntu's legacy `libpcap.so.0.8` soname and fail to launch on distros that only ship `libpcap.so.1` (e.g. Arch). The install script detects that and prints the fix (`sudo ln -s /usr/lib/libpcap.so.1 /usr/lib/libpcap.so.0.8`).

### Windows

1. Install [Npcap](https://npcap.com/#download), the Windows packet capture driver. tcpview needs it for live capture but can't bundle it: Npcap's free license doesn't allow redistribution. Without it, tcpview exits with a message pointing here.
2. Download `tcpview-<version>-windows-amd64.zip` from the [latest release](https://github.com/jtrull101/tcpview/releases/latest), check it against the release's `SHA256SUMS` if you like (`Get-FileHash tcpview-*.zip` in PowerShell), and unzip it anywhere.
3. Run `tcpview.exe` in Windows Terminal or PowerShell.

Windows names adapters by device path (`\Device\NPF_{…}`), so the picker and header show each adapter's description instead ("Intel(R) Ethernet Connection …"). Capture runs as a normal user unless Npcap was installed with "Restrict Npcap driver's access to Administrators only", in which case run tcpview as Administrator. Remote capture (`-remote`) works with the OpenSSH client built into Windows 10 and later. The config file lives at `%AppData%\tcpview\config.json`.

## Building

```sh
go build -o tcpview .
# or: make build
```

Requires Go and `libpcap` (already installed on most Linux systems; `sudo pacman -S libpcap` on Arch).

A `Makefile` wraps the common dev commands:

```sh
make build         # go build -> ./tcpview
make run           # build + run (needs CAP_NET_RAW; see `make setcap`)
make setcap        # grant the built binary CAP_NET_RAW/CAP_NET_ADMIN once, so sudo isn't needed per-run
make test          # go test ./...
make test-race     # go test ./... -race
make cover         # race + coverage, prints the per-function/aggregate summary
make cover-check   # same, but fails if aggregate coverage drops below 90% or any package below its floor
make fuzz          # short fuzz smoke pass across every Fuzz target (FUZZTIME=10s by default)
make fmt           # gofmt -w .
make lint          # golangci-lint run ./...
make architecture  # verify package placement and dependency rules
make check         # format, vet, lint, architecture, security, race tests and coverage
make clean         # remove build/coverage artifacts
make help          # list all targets
```

## Running

Live capture needs elevated privileges on Linux (`CAP_NET_RAW`), including under WSL2. Either:

```sh
sudo tcpview       # installed with install.sh
sudo ./tcpview     # built from source
```

or grant the capability once so you don't need `sudo` every time:

```sh
sudo setcap cap_net_raw,cap_net_admin=eip "$(command -v tcpview)"
tcpview
```

### Browse a saved capture

Run `tcpview -read trace.pcapng` or `tcpview -read trace.pcap` as a normal user. File mode skips live capture, configuration and archiving. It scans the entire file before opening the table. Memory grows with packet count because each index entry holds decoded fields, an offset and a 32-byte SHA-256 digest. Frame bytes remain in the original file. Keep it unchanged while browsing. Inspection and export verify each requested frame against its digest. Reopen the file after edits to refresh indexed metadata.

Use ↑/↓ to move, Page Up/Down to jump 256 matches, Home/End for the first or last match, and ←/→ to seek ten seconds in file order. Time seeks skip untimed rows. From an untimed row they jump to the nearest timestamp in that direction. Press `/` to filter the entire file, Enter to inspect a frame, or `e` to [export the current matches](docs/offline.md#export-a-selection) to PCAPNG in the working directory. You can keep browsing during export. Untimed PCAPNG frames stay untimed after export, including truncated frames. Press `q` to quit after any pending export finishes.

Press `f` on a TCP or UDP packet to follow the same pair of IP addresses and ports in either direction on that capture interface. PCAPNG interfaces stay separate even when their names match or a new section reuses an interface number. The view shows frame counts and original wire bytes relative to the selected direction. The current filter still applies, including to exports. Reused endpoint pairs are grouped together. Press `f` again to restore the previous row, or apply a filter to leave the flow.

Press `d` to summarize all current matches by protocol, including original wire bytes, captured bytes and truncated frames. The time span uses the earliest and latest recorded timestamps. The dashboard uses the index built when the file opened. Press any key to return.

The dashboard counts observed TCP flags and decoded UDP DNS messages. SYN excludes SYN-ACK. TC counts DNS messages with the truncation bit, independently of shortened capture records. DNS errors count nonzero response codes. Malformed decodes are omitted from these counters. Missing replies can reflect a filter or a partial trace. No TCP stream reassembly or DNS timeout inference is performed.

Use an uncompressed regular file. The frame limit is 16 MiB. PCAPNG blocks have the same limit, with 32 extra bytes allowed for the fixed framing of an Enhanced Packet Block without options. File mode rejects remote flags.

### Summarize a capture without a terminal

```fish
tcpview -read trace.pcapng -summary
tcpview -read trace.pcap -summary -filter 'proto=tcp dport=443'
```

The command writes one JSON object to standard output and exits. It uses the same display filter and counters as the offline dashboard. The report includes `total`, `protocols`, `diagnostics` and `missing_timestamps`. When timestamps exist, `first` and `last` are UTC timestamps. An empty selection succeeds with zero totals and an empty protocol object. Reports exclude file paths, addresses, question names and packet contents.

Use `-filter` once with `-summary`. Combine conditions in one quoted expression. Repeated `-filter` flags return exit code 2 without a report. Invalid arguments return exit code 2. File, report and diagnostic write failures return 1. Diagnostics go to standard error. A final live archive flush or close error also returns 1. The command builds the offline index in memory and creates no archive.

### Remote capture

```sh
./tcpview -remote user@host                    # pick from the remote host's interface list
./tcpview -remote user@host -remote-iface eth0 # start straight on eth0
```

Without `-remote-iface`, tcpview runs `tcpdump -D` on the remote host over SSH and shows the same interface picker as local capture, listing the *remote* host's interfaces. If discovery stalls, tcpview stops the SSH client after 30 seconds and discards partial output. Live captures have no such deadline. For listings over 1 MiB, the picker keeps only complete entries within that limit. Either way, `i` (pick from the list) and `tab` / `shift+tab` (step to the neighbour) then switch the remote capture between those interfaces live. If listing fails (e.g. an old or restricted `tcpdump`), `-remote-iface` still works, just without switching; the live view says why.

Every remote interface (and every switch) is its own `ssh` session, so key-based auth is strongly recommended over password prompts. An SSH `ControlMaster`/`ControlPersist` config for the host makes switching near-instant by reusing one connection.

Requires SSH access to the host and `tcpdump` installed there (no root needed locally for this mode - the privilege requirement is on the remote end, where `tcpdump` runs). If you SSH in as a non-root user, pass the command to run instead, e.g. with passwordless sudo for tcpdump:

```fish
./tcpview -remote user@host -remote-tcpdump "sudo -n tcpdump"
```

Pass the program and its space-separated arguments as one local `-remote-tcpdump` value. Discovery and capture both treat wildcards, quotes and variable names literally. For shell logic or a program path containing spaces, use a wrapper script on the remote host.

The capture never includes its own SSH connection: tcpview asks the remote `tcpdump` to exclude it (from `$SSH_CONNECTION` on the remote side), so you don't see tcpview's own pcap stream, which would otherwise grow with every packet it forwards. Other SSH sessions to the host still show up as normal.

### Keybindings

| Key | Action |
|---|---|
| `↑`/`↓` or `j`/`k` | move the interface-picker cursor |
| `enter` | select an interface / apply a filter / view packet detail |
| `i` | reopen the interface list and pick one directly (local or remote) |
| `tab` / `shift+tab` | switch capture to the next / previous interface (local or remote) |
| `/` | edit the filter |
| `esc` | cancel filter editing / leave the interface list without switching |
| `r` | show the latest 250 ms of retained traffic, then step by 250 ms with the arrows until `L` returns to live |
| `←` / `→` | rewind backward / forward in time |
| `L` | jump back to live |
| `e` | export the current filtered packets to a new PCAPNG file in the background once history loads successfully |
| `?` | toggle the full keybinding help screen |
| `q` | quit (editing a filter? just types a literal `q` instead; viewing detail/help? goes back) |
| `ctrl+c` | quit from anywhere after saving buffered packets when archiving is enabled |

An export keeps the selection you had when you pressed `e`. You can keep browsing or switch interfaces. Wait for it to finish before starting another export. Quitting stops capture, drains the archive and waits for the pending export.

### Capture health

After the first frame, a background consumer updates the live ring while a separate worker archives evictions. The status line counts decoded packets received from the selected source and errors delivered by that source. These counters reset on interface switch. For local interfaces, tcpview also shows the kernel and interface drop counts reported by libpcap. The packet reader refreshes those values after a read or timeout when the UI requests a sample. Their meaning and availability depend on the capture driver. Remote capture and failed samples show **source drops unavailable**. A zero from the driver cannot establish lossless capture.

For SSH capture, **connecting** means tcpview is waiting for its first pcap header. **Reconnecting** means a previously established stream ended. Each interruption adds one **stream gap**, including clean EOF. Failed retries leave the count unchanged. The count remains visible after capture resumes. It cannot tell you how many packets were missed.

With archiving enabled, **pending** includes an in-flight batch of up to 128 frames and up to 50,000 queued frames. Together these are limited to 64 MiB of raw frame buffer capacity, excluding metadata and the live ring. **Dropped** counts evictions rejected at either limit. **Failed** counts frames affected by write errors. A failed batch flush or retention check marks the entire batch as uncertain. Either count means rewind may have gaps. Live capture continues. Switching or quitting waits for queued writes and reports losses separately for a full queue and the raw buffer limit. A frame that exceeds both limits counts once under the full queue.

### Rewind archive flags

At 100,000 frames/s with 1 KiB UDP payloads, the default 1 GiB cap held about 6 seconds of JSONL or 9 seconds of binary history in the [HDD trials](docs/performance.md#estimate-rewind-time). Use `-archive-binary` to fit more frames in the same space. Retention depends on your traffic.

Each run has a unique capture ID. Rewind covers interfaces visited in the current run only. The disk cap is shared. Retention skips open segments, so simultaneous captures can temporarily exceed the cap until segments close and another write triggers cleanup. Use separate archive directories for concurrent captures that need independent retention.

During capture, tcpview keeps an in-memory index of timestamps and byte offsets for groups of 256 archived packets. Rewind uses the earliest and latest timestamp in each group, so an out-of-order packet can still appear in the correct window. A narrow query reads from the first overlapping group through the last. If the index and file size disagree, rewind scans the entire segment. The index expires with the session.

By default tcpview saves raw frames, including traffic hidden by display filters. Use `-archive-metadata-only` to omit raw bytes and free-form summaries from new archive records. Timestamps, addresses, ports, protocol, length and interface remain on disk. Existing archives are unchanged. Live packets can still be inspected and explicitly exported. Rewind export is blocked if any visible row is metadata-only.

For high-volume capture, use `tcpview -archive-binary` to write compact `.tv1` segments. JSONL remains the default. Both formats support metadata-only retention and share the directory size cap. The reader accepts both formats without converting existing files. Earlier releases and tools that read only JSONL cannot see binary segments or account for their size. Use a separate directory if you also run an older version.

For brief disk stalls, try `tcpview -archive-binary -archive-buffered`. This increases memory use and can still drop frames during sustained contention. Press `?` to check archive loss. See [queue limits](docs/capture.md#retention).

On Linux, add `-archive-hdd` to schedule writeback and [reconstruct exact summaries](docs/adr/0003-hdd-summaries.md) from stored packet fields. Older draft binary readers show those summaries as empty.

[Binary records](docs/adr/0001-opt-in-binary-archive.md) include a version marker, length and CRC32C checksum. A damaged record triggers a rewind warning and blocks export of the incomplete window. The checksum detects accidental damage. It provides no encryption or authentication.

With archiving enabled, quitting with `q` or `Ctrl+C` saves buffered packets using the selected retention mode. A failed shutdown write returns a nonzero exit status. Use `-no-archive` to keep capture history in memory only.

```
-archive-dir string        directory for the on-disk rewind archive (default: a per-user cache dir)
-archive-cap-gib float     archive limit in GiB, at least 1 byte and below 8 EiB (default 1)
-archive-buffered          allow 125,000 waiting frames and 128 MiB of pending payloads (default false)
-archive-binary            write versioned binary segments (default false)
-archive-hdd               schedule Linux writeback and compact summaries (requires -archive-binary and -archive-buffered)
-archive-metadata-only     omit raw frames and summaries from disk history
-no-archive                disable the on-disk archive entirely (rewind then limited to what's still in memory)
```

The archive rotates files by age/size and deletes the oldest ones first once the total exceeds the configured cap - it never grows unbounded.

### Config file

Flags above can also live in an optional JSON config file, checked by default at `$XDG_CONFIG_HOME/tcpview/config.json` (or `~/.config/tcpview/config.json`; `%AppData%\tcpview\config.json` on Windows), overridable with `-config path`:

```json
{
  "archive_dir": "/var/lib/tcpview/archive",
  "archive_cap_gib": 2.0,
  "archive_binary": false,
  "archive_buffered": false,
  "archive_metadata_only": false,
  "no_archive": false
}
```

Use a regular JSON file for live capture settings. A missing file leaves the defaults in effect. A symbolic link may point to a regular file in another directory. A pipe, a directory or a file replaced between inspection and opening fails startup. Offline browsing and summaries skip these settings. An explicit flag overrides the file, which overrides the built-in default.

## Development

With uv 0.13.7, run `make docs` to check the guide or `make docs-serve` to preview it locally. List each guide page once in the navigation in `zensical.toml`. uv manages Python and the locked dependencies.

Run `make benchmark` for synthetic ring acceptance latency and archive throughput with 1 KiB frames in batches of 50,000. The archive measurement includes draining the writer. Both measurements exclude live capture, decoding, SSH and terminal rendering.

Use `make performance-rate` to run a million synthetic Ethernet frames through TCP decoding, the live ring and the rotating archive. Each TCP payload is 1 KiB. The source offers 105,000 frames/s to leave headroom for a 100,000 frames/s target including drain. The test checks for zero queue drops and write errors, and p95 below 100 ms from scheduled key input through model rendering. This excludes terminal painting and NIC capture. Run `make performance-binary` to check the same workload and thresholds with binary segments.

On Linux, `make performance-terminal` drives a private 140 × 40 pseudo-terminal with the same indexed binary workload. It alternates between the live view and help, measuring from scheduled key input until the final cursor command for each screen reaches the PTY. Both directions must meet the 100 ms p95 budget. This includes Bubble Tea rendering and terminal I/O. It excludes graphical display time and physical NIC capture.

On Linux each archive writer can close up to two evicted files in the background. Together they can retain up to 64 MiB of logical data outside the directory cap until close finishes. Larger files close synchronously. A failed background close can fail the current or next batch. Shutdown waits for outstanding closes and reports any remaining errors.

Verify lossless capture on a rotational HDD. An SSD is optional. Run `make performance-sustained` on Linux for six million numbered 1 KiB UDP payloads per history, JSONL inspection and binary inspection trial on private loopback. The terminal benchmarks report input and acknowledged archive rates separately, including shutdown. Every record must be acknowledged after flushing to the OS and checking retention. This total includes later evictions and does not guarantee survival after power loss.

Run [`make performance-hdd-check`](docs/performance.md#full-archive-on-a-linux-hdd) on Linux with 48 GiB free on the HDD. It requires three lossless captures and 100 synced PCAPNG exports in one run. Each capture includes final sync and full replay. The last capture also runs a competing writer. For just the six-million-frame trial, use `make performance-hdd-full REQUIRE_ROTATIONAL=true` with 9 GiB free.

Use `make performance-stall` to simulate 321 ms of queued input without waiting on the clock. Use `make performance` to compare writer-paced archive throughput with an unrestricted burst. Both workloads run concurrently. They use temporary directories on the workspace filesystem. The sampled Go heap includes both workloads. Use `make profile-performance` for the CPU profile of the decoded workload.

Linux live capture requests a 16 MiB kernel buffer per handle and defaults to a 25 ms read timeout. This buffer is separate from the archive queue. Run `make performance-loopback` with the namespace prerequisites below to send one million numbered 1 KiB UDP payloads through real libpcap, the indexed binary archive and the same terminal test. The test checks packet order, loss counters, throughput including shutdown and both p95 budgets. It excludes physical NIC delivery and display painting.

Run `make performance-history` to add a 128 MiB retention cap and 4 MiB segments to the loopback test. Every 75,000 packets it reads the previous sample twice, checking that both queries recover exactly one copy. It also checks the archive size and verifies that the first sample expires.

On Linux, `make test-ssh-live` uses a temporary localhost TCP listener, ephemeral OpenSSH keys and two authenticated sessions per scenario. It requires `ssh`, `sshd`, `ssh-keygen`, `tcpdump`, `unshare`, `ip` and unprivileged user namespaces. Only a private loopback network carries the synthetic UDP capture. The test separately cuts the SSH transport and withholds server replies, checks the stream gap indicator and verifies recovery. The gap count measures interrupted streams. Packet loss during an interruption remains unknown.

On Linux, `make test-loopback` verifies kernel drop reporting in a disposable user and network namespace. It requires `unshare`, `ip`, and support for unprivileged user namespaces. Only the private loopback interface receives test traffic.

See `CLAUDE.md` for the testing policy (every package needs positive/negative/load/stress/chaos tests, >90% aggregate coverage, plus a per-package floor) and architecture notes (why the archive isn't literal pcap format, why remote capture shells out to the remote's own `tcpdump` instead of needing an agent, etc).

```sh
make check   # format, vet, lint, architecture, security, race tests and coverage
```

Use golangci-lint 2.15.0 to match CI. The depguard rules in `.golangci.yml` restrict production imports by package. Storage and test support use the standard library. Filtering depends on storage. Capture and export can also use packet libraries. Remote capture uses the capture layer, and UI code uses the capture, export, filter and storage packages. The CLI wires them together. `make architecture` checks package names and placement across build tags and runs the linter against allowed and forbidden dependencies in temporary modules.

Every parser-like function (filter expressions, packet decoding, archive file parsing, remote `tcpdump -D` output, the `/proc/self/status` capability parser) also has a native Go fuzz test (`make fuzz` for a quick local smoke pass); CI runs a short fuzz pass on pushes and pull requests targeting main or master, and the project has been fuzzed for 5M+ executions locally with zero crashes found.

### Demo GIFs

The GIFs above are recorded from a real capture session, not mocked, by `make record-demos` (`scripts/record-demos.sh`). tmux supplies a fixed-size PTY, [asciinema](https://asciinema.org) records what tcpview draws into it, `tmux send-keys` plays the keystrokes, and [agg](https://github.com/asciinema/agg) renders the asciicast to a GIF. Re-record one scene with `make record-demos SCENES=switch`.

It needs `tmux`, `asciinema`, `agg`, and a `./tcpview-demo` binary holding `CAP_NET_RAW`/`CAP_NET_ADMIN`:

```sh
go build -o tcpview-demo .
sudo setcap cap_net_raw,cap_net_admin=eip ./tcpview-demo
make record-demos
```

Two things worth knowing before re-recording. Capture runs on a real interface (`IFACE`, default `eth0`), so **whatever is on the wire during a take ends up in the GIF** - the script drives predictable HTTPS so the table is never empty, but it cannot suppress anything else the machine is doing. And `KEEP_CAST=1` keeps the `.cast` files, which are plain text: that is the practical way to audit what a recording actually captured before committing it, and to re-render at a different size without capturing again.

### Linux mutation testing

Run `make mutation-bounded` with a user systemd session and cgroup v2 memory controls. Each stage has a 4 GiB limit and no swap. Go builds and mutation files use `/var/tmp`. Verify that directory is disk-backed first. Each stage owns a private directory under `/tmp`. Each test executable uses a separate subdirectory that is removed when it exits. Memory-backed files count toward the limit. If the kernel stops the entire worker scope, the parent outside that scope removes the remaining fixtures. Killing the parent too can still interrupt cleanup. The same thresholds and `MUTATION_BASE` apply as for `make mutation`. Run `make performance-hdd-check` separately to verify durability and speed on the HDD. Both checks must pass.

Both targets run up to two source overlay tests at once. Each builds a separate executable. Each Go invocation in a mutation stage schedules up to two packages at a time to bound compiler memory and concurrent disk traffic. Gremlins uses two workers. The normal test and race suites keep their usual concurrency.

### CI / releases

- `.github/workflows/ci.yml` checks pushes and pull requests targeting main or master. It runs the documentation build, Go build, `gofmt` check, `go vet`, `golangci-lint`, race-enabled tests, coverage gates (`scripts/coverage-gate.sh`: 90% aggregate, 85% per `internal/` package, 75% for the root package), `govulncheck`, and a fuzz smoke pass on Linux; race-enabled tests on macOS; tests on Windows (without real capture, since CI runners can't have Npcap); and the release's static-libpcap Linux build, so a break there shows up before a tag does.
- `.github/workflows/release.yml` runs on any `vX.Y.Z` tag push: builds native binaries for linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, and windows/amd64, and publishes them as a GitHub Release with a `SHA256SUMS` file.
- Renovate uses the [public shared policy](https://github.com/jtrull101/renovate-config/blob/main/renovate-policy.json) for Go modules and GitHub Actions. Routine updates wait seven days. Minor and patch updates merge after checks pass. Major updates require dashboard approval. This repository also enables updates for the indirect Go module `golang.org/x/net`.

## License

MIT - see [LICENSE](LICENSE).
