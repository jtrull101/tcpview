# Historical reads under retention pressure

Capture directory snapshots between writer batches. Decode outside the writer lock. Verify retained packets against numbered UDP traffic in a private Linux namespace while the PTY responds to keys.

- [x] Check committed snapshot boundaries, old sessions, truncation, rotation and eviction.
- [x] Run simultaneous historical reads and live libpcap capture with 1 KiB datagrams, bounded storage and terminal interaction.
- [x] Check mutation, tagged lint and standard gates.

Unit and integration tests compare all-session and live windows. Positive and negative cases cover retained and expired frames. Stress and chaos exercise eviction and truncation. Load must retain the existing million-frame throughput, loss and p95 gates. Cross-platform checks require platform runners.

The writer-aware directory reader captures the file list under the archive lock. On a simulated stale directory listing both readers initially returned success despite the committed length exceeding readable data. A stale size now bypasses cached groups so the short read surfaces. This coordinates one writer only.

Each Linux trial sent one million sequenced 1 KiB UDP datagrams. The reader checked 13 historical samples twice each, 75,000 frames behind delivery, against a 128 MiB cap and 4 MiB segments. The first sample expired by shutdown. All three runs passed with zero sequence gaps, sampled kernel or device drops, archive drops, failures or pending writes.

| Run | Frames/s including drain | Help p95 ms | Live p95 ms |
| --- | ---: | ---: | ---: |
| 1 | 102545 | 17.60 | 19.11 |
| 2 | 102580 | 17.27 | 18.28 |
| 3 | 102372 | 17.61 | 18.54 |

The loopback baseline delivered 102,680 frames/s and the synthetic TCP baseline delivered 103,431 frames/s. The storage tests cross-compiled for Windows amd64 and macOS arm64. Native execution remains outstanding.

TestCommittedRetention also verified 32 batches of 512 frames per format with a 4 MiB cap in the Linux race suite. The injected corruption and repair suite exercised the committed reader. All four changed-code mutants were killed against 641436c. Tagged lint and make check passed with 95.8% aggregate coverage.

## Portable retention load

- [x] Schedule one million decoded 1 KiB TCP payloads under the existing drain and model latency budgets.
- [x] Reopen a 32 MiB binary archive with 4 MiB segments and verify a contiguous retained suffix using unique packet times and original bytes.
- [ ] Exercise the target on Linux, macOS and Windows.

Unit and integration reuse the archive reader and pipeline tests. Positive and negative checks require the newest frames and eviction of old frames. Stress and load force repeated rotations at the target rate. Existing truncation and repair tests cover chaos. No production mutation applies to the benchmark. This isolates the platform storage path from capture driver availability.

Linux passed at 104,729 frames/s including drain, 4.14 ms model p95 and zero dropped, failed or pending frames. A fresh reader recovered 25,635 matching packets from sequence 974365 through 999999 in 31,677,538 bytes. The separate PTY run reached 103,040 frames/s with help and live p95 below 18 ms. Tagged lint, actionlint and make check passed. The Windows test cross-compiled. Native macOS and Windows evidence requires the hosted jobs.
