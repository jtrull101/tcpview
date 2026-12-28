# Quality roadmap

Goal is reproducible evidence for each scorecard rating. Establish reliability before adding analysis features.

- [x] Verify private exports and installer failure on missing checksums.
- [x] Preserve the raw archive default and verify opt-in metadata-only history.
- [x] Scope rewind to the current capture process and verify overlapping sessions and keyboard exit.
- [x] Verify indexed current-session time windows on Linux with JSONL, binary, timestamp jumps and concurrent rotation.
- [x] Recover session-qualified JSONL and binary records after restart and clock jumps on Linux.
- [x] Verify reconstructed historical groups on Linux after rotation with concurrent queries.
- [x] Verify indexed historical reads during live Linux loopback capture, rotation and eviction.
- [ ] Verify retention under live load on Windows and macOS.
- [x] Separate steady-state ingestion from rendering and disk writes. Count rejected evictions and failed writes.
- [x] Display local libpcap kernel and interface drops separately from archive losses.
- [x] Verify Linux kernel drop reporting on isolated loopback.
- [x] Verify one million numbered 1 KiB UDP datagrams through Linux loopback, libpcap, indexed binary archive and PTY.
- [x] Verify one remote stream gap per interrupted live loopback SSH session.
- [x] Verify physical NIC counters.
- [x] Bound remote discovery output and time. Verify a stalled OpenSSH handshake and local tcpdump discovery.
- [x] Verify authenticated SSH reconnects with tcpdump fixture replay and display stream gaps.
- [x] Measure live remote capture across an established TCP socket interruption on Linux loopback.
- [x] Verify remote recovery across independent virtual hosts during a network partition. See [the two-guest trials](../ssh-interruption/plan.md#separate-linux-guests-at-fad5e15).
- [ ] Verify remote recovery across independent physical hosts during a network partition.
- [x] Measure sustained throughput, burst losses, memory, disk usage and p95 interaction latency on documented hardware.
- [x] Measure scheduled keyboard input through complete Linux PTY output under indexed binary capture.
- [x] Compare offline TCP and UDP display filters and exported frames with libpcap BPF on Linux.
- [x] Verify offline import, capture and display filters, time navigation and export against reference captures.
- [x] Follow filtered TCP and UDP endpoint pairs offline with directional wire totals and scoped export.
- [x] Summarize protocol mix, wire and captured lengths, truncation and timestamps for offline selections.
- [x] Validate offline bidirectional flows, dashboards, TCP flags and UDP DNS diagnostics with complete and partial traces.
- [x] Verify filtered headless JSON summaries on Linux without a TTY.
- [x] Evaluate Linux offline source selection and headless reporting. The CLI accepts one file, rejects repeated sources and provides protocol totals without process attribution. PCAPNG flows preserve interface identity across export even with reused interface numbers. See [source checks](../headless-summary/plan.md#source-selection-in-native-and-staged-checks).
- [ ] Evaluate process attribution, multi-source and headless workflows on each supported platform.
- [x] Enforce internal package placement and dependency direction in make check and Linux CI.
- [x] Validate the release asset set locally and configure build provenance for future releases.
- [ ] Verify signed provenance for the next authorized release.
- [ ] Audit package boundaries, mutation coverage, platform CI, release provenance and user documentation.

Require lossless capture at 100,000 frames/s with 1 KiB payloads and p95 UI response below 100 ms on a rotational HDD. SSD results are supplemental. Retention defaults remain open. Record measured limits before assigning scores.

## Cross-platform retention evidence

[Run 50553471395](https://github.com/jtrull101/tcpview/actions/runs/50553471395) at 510c6a0 verified binary rotation and retention on generated TCP frames with 1 KiB payloads. Each platform acknowledged all 1,000,000 records with no drops, failures or pending writes.

| Runner | Frames/s including drain | Model p95, ms |
|---|---:|---:|
| Linux | 104,997 | 2.931 |
| Windows | 104,957 | 3.090 |
| macOS | 104,985 | 3.723 |

Latency runs from scheduled input through model rendering, rounded up. The test uses a synthetic source and temporary storage. Live adapter, terminal and sustained HDD results require separate evidence.

## Counter-only Linux hardware check

- [x] Require an explicitly named hardware-backed adapter and reject loopback, virtual and aggregate capture selectors.
- [x] Compare one real libpcap sample to CaptureDrops without reading packets or changing interface settings. Verify the probe in an isolated namespace first.
- [x] Run on an authorized physical NIC. Record separately from proof of nonzero driver losses.

At afc6964 the active PCI adapter eno1 reported 271,350 cumulative receive drops through both sysfs and netlink at one observation. No packet handle was opened on that adapter. The host process has no effective capture capabilities. Aggregate OS counters cannot validate a per-handle libpcap statistic.

The counter-only check requires an explicit hardware-backed device. It never starts a packet reader or elevates permissions. Private loopback matched zero drops with the reject-all filter. A separate 4,096-datagram burst matched 8,161 kernel drops and zero interface drops. Missing, aggregate, loopback and path selectors failed. Three temporary mutations to the kernel, interface and availability values all triggered the expected comparison failure. Three race-enabled repetitions passed concurrent requests, failed statistics and recovery, and repeated source closure.

On 28 December 2026, the capture package at `3e5d8af` passed one authorized physical check on the active PCI adapter `eno1`. A temporary systemd service ran only `TestPhysicalNICStats` as the current user with `CAP_NET_RAW` and no new privileges. The non-promiscuous handle used a one-byte snapshot and a reject-all filter. It made no packet reads. The test matched libpcap at zero kernel and zero interface drops and the service exited successfully. A nonzero driver sample and sustained live adapter throughput remain unverified.

The Windows amd64 release-style executable and all eight test binaries with and without the performance tag cross-compiled at afc6964. The macOS Intel and arm64 store, export and filter tests cross-compiled. Windows and scoped macOS vet checks passed. These are build checks only. Linux summary, export, discovery, authenticated SSH replay, TCP interruption, silent replies and private link failure tests passed. Independent hosts and native Windows and macOS execution remain separate gates.
