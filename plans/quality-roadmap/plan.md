# Quality roadmap

Goal is reproducible evidence for each scorecard rating. Establish reliability before adding analysis features.

- [ ] Verify private exports, installer failure on missing checksums and payload retention controls.
- [x] Scope rewind to the current capture process and verify overlapping sessions and keyboard exit.
- [ ] Protect concurrent active files during retention and verify indexed historical reads.
- [x] Separate steady-state ingestion from rendering and disk writes. Count rejected evictions and failed writes.
- [ ] Measure kernel drops and remote capture gaps independently of archive losses.
- [ ] Verify bounded remote discovery, reconnect recovery and visible gaps against real SSH and tcpdump.
- [ ] Measure sustained throughput, burst losses, memory, disk usage and p95 interaction latency on documented hardware.
- [ ] Verify offline import, capture and display filters, time navigation and export against reference captures.
- [ ] Validate bidirectional flows, dashboards, TCP and DNS diagnostics with complete and partial traces.
- [ ] Evaluate process attribution, multi-source and headless workflows on each supported platform.
- [ ] Audit package boundaries, mutation coverage, platform CI, release provenance and user documentation.

Open questions include supported capture rates, reference hardware and retention defaults. Record measured limits before assigning scores.
