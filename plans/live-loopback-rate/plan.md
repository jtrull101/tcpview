# Live loopback rate

Drive the existing Linux PTY workload through a private network namespace with only loopback. Use real libpcap and UDP datagrams carrying 1 KiB, with sequence identifiers for loss and reordering. UDP preserves frame boundaries. Retain the separate TCP decode benchmark. The test uses plaintext synthetic data only on private loopback.

- [x] Confirm isolated libpcap overflow and recovery.
- [x] Measure default live capture through the indexed binary archive and PTY.
- [x] Reproduce missed budgets before changing capture behavior.
- [x] Check ordinary and invalid settings, sequence checks, kernel loss, pressure recovery, full load, mutation and standard gates.

Require one million packets in ten seconds including drain, no missing frames, source errors or archive losses and p95 below 100 ms for both keyboard transitions. This excludes physical device delivery and display painting.

The original defaults missed 294 packets starting at sequence 20,316 while the last counter sample still showed zero. Keep the independent sequence check. Linux now requests a separate 16 MiB kernel buffer for burst headroom and a 25 ms default read timeout for partial blocks. Explicit timeouts and other platforms retain their previous behavior.

Three runs on this host delivered 103,177, 103,089 and 102,496 frames/s including shutdown. Worst p95 across 47 transitions per view per run was 18.18 ms for help and 17.07 ms for live. Each run verified one million consecutive datagrams, zero sampled kernel or device drops and zero archive losses. The overflow fixture separately reported 8,161 kernel drops and recovered on a fresh handle.

## Default JSONL archive

- [x] Pass archive settings through the PTY harness and preserve explicit binary trials.
- [x] Verify actual JSONL segments and the default directory cap after live capture.
- [x] Run the default and binary targets separately with unchanged throughput, loss and latency thresholds.

Unit coverage uses existing terminal and storage tests. Integration and positive checks use libpcap, PTY and disk. Negative, stress and chaos coverage reuse sequence, overflow and interruption tests. Load covers one million UDP payloads under default rotation. No production mutation applies to benchmark code.

Measured on an AMD Ryzen 7 3800X with 16 logical CPUs, 62 GiB usable RAM, Linux 7.3.6-arch1-1, ext4 and Go 1.27.5. The first trial checked the archive counter and file pattern. Trials two and three also checked each file type and compared the sum of filesystem lengths with the archive counter.

| JSONL trial | Frames/s with shutdown | Help p95 ms | Live p95 ms | Bytes in 32 files |
| --- | ---: | ---: | ---: | ---: |
| 1 | 102347 | 16.15 | 15.97 | 1053667348 |
| 2 | 102109 | 16.26 | 16.44 | 1053667312 |
| 3 | 102825 | 17.82 | 16.80 | 1053666732 |

Latency is rounded up to hundredths of a millisecond. All trials delivered one million ordered frames, 47 responses per view and zero reported losses. Separate binary runs passed at 102,308 frames/s on loopback, 102,798 with historical reads and 102,703 with synthetic TCP. The deliberate overflow check observed 8,161 kernel drops and recovered. Physical device delivery and display painting remain outside these measurements.
