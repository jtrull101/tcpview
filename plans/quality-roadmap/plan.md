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
- [ ] Verify physical NIC counters.
- [x] Bound remote discovery output and time. Verify a stalled OpenSSH handshake and local tcpdump discovery.
- [x] Verify authenticated SSH reconnects with tcpdump fixture replay and display stream gaps.
- [x] Measure live remote capture across an established TCP socket interruption on Linux loopback.
- [ ] Verify remote recovery across independent hosts during a network partition.
- [x] Measure sustained throughput, burst losses, memory, disk usage and p95 interaction latency on documented hardware.
- [x] Measure scheduled keyboard input through complete Linux PTY output under indexed binary capture.
- [x] Compare offline TCP and UDP display filters and exported frames with libpcap BPF on Linux.
- [x] Verify offline import, capture and display filters, time navigation and export against reference captures.
- [x] Follow filtered TCP and UDP endpoint pairs offline with directional wire totals and scoped export.
- [x] Summarize protocol mix, wire and captured lengths, truncation and timestamps for offline selections.
- [x] Validate offline bidirectional flows, dashboards, TCP flags and UDP DNS diagnostics with complete and partial traces.
- [x] Verify filtered headless JSON summaries on Linux without a TTY.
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
