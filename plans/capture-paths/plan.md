# Capture paths during file replacement

Keep archive reads, rotation, retention and PCAPNG export responsive if a directory or segment changes type. Unix must reject a FIFO without waiting for a peer and leave substituted nonregular files intact.

- [x] Reproduce blocked directory opens and eviction of a pipe or empty directory on Linux.
- [x] Require a directory when opening a capture root. Preserve confinement, ordinary relative paths and the empty path error.
- [x] Open eviction candidates without blocking and check their type before unlinking. Preserve the writer lock and the two-file, 64 MiB close limits.
- [x] Verify recovery, load, mutation, portability and the full repository checks.

Use real files under per-test temporary directories and the existing shared chaos framework. Keep Windows directory resolution and byte locking unchanged. No open design questions.

| Category | Check |
| --- | --- |
| Unit | Reject an empty root, a file or a FIFO and accept a directory |
| Integration | Open an archive, rotate a segment and export PCAPNG on the local filesystem |
| Positive | Restore a real directory and ordinary segment and resume writing and eviction |
| Negative | Return the typed failure without removing the replacement |
| Stress | Repeat without a FIFO peer and check close bounds under load |
| Chaos | Replace the target during a retention or rotation attempt, then restore it |
| Load | Verify retained frames under continuous capture and confirm latency and drop counts |
| Mutation | Remove directory and regular-file guards and run bounded Gremlins |

## Linux checks against `5bd2a3d`

The original listing, capture read, rotation, eviction and export each blocked on a named pipe until the fixture opened a peer after five seconds. When a peer was available, eviction deleted the pipe. A separate case deleted an empty directory substituted for a segment.

Unix capture roots now require a directory during path resolution. The empty path remains invalid. Eviction uses the same confined nonblocking opener as capture reads and checks the resulting descriptor before taking a regular-file lock. The lock still checks ownership and size after waiting for closing capacity.

| Category | Result |
| --- | --- |
| Unit | Passed ten race runs for empty, relative, absolute, terminated and root paths |
| Integration | Passed rotation, listing and PCAPNG destination checks on real files |
| Positive | Passed write and reopen after restoring the directory |
| Negative | Passed typed directory and eviction errors. Both nonregular targets remained intact |
| Stress | Passed three race runs with 2,048 attempts per path for each of the Linux and portable Unix openers. Retirement limits passed |
| Chaos | Passed directory substitution with a regular file and with a FIFO, followed by recovery |
| Load | Passed both million-frame retention trials with zero losses and verified retained sequences. Rates were 104,965 and 104,961 frames/s, with model p95 of 4.12 and 3.95 ms rounded up |
| Mutation | Passed four of four selected Gremlins mutations in a 4 GiB scope and eight explicit reversions of the path and type checks |

An initial diagnostic used the portable opener without the Linux access-time option for a Linux-only access-time test. That assertion failed as expected for the substituted implementation. The native Linux access-time tests passed three race runs. Both implementations passed the Unix path suite on Linux. Staged Linux packaging and `make check` passed with 97.7% aggregate coverage. Windows amd64 built all eight test packages with and without performance tags. Darwin amd64 and arm64 built store, filter and export tests. These builds and vet do not establish native behavior.

## Archive directories containing parent traversal

Keep the OS choice of parent directory for writes, history, snapshots and size-based eviction. Preserve relative paths, the existing directory creation behavior, lock protocol and the limits on detached files. Use synthetic archives in private temporary directories for every scenario.

- [x] Put different content under equal segment names in two directories. Check what happens when a symlink is followed by `..`.
- [x] Use the same directory for enumeration, segment creation, index binding and removal. Keep working-directory aliases and regular segment checks.
- [x] Verify recovery, races, load, fault controls, portable builds and the repository gates.
- [ ] Verify the full HDD gate and the native platforms on the integrated revision.

| Category | Scenario |
| --- | --- |
| Unit | Compare path and session keys for a relative directory, parent traversal and a trailing separator. |
| Integration | Reopen synthetic JSONL and binary segments from the OS-selected directory. |
| Positive | Preserve the active segment and exact history across rotation and restart. |
| Negative | A same-named file in the other directory must never supply data, change or disappear. |
| Stress | Force rotation and retention on each write in concurrent tests. |
| Chaos | Interrupt traversal between listing and access, then restore and read the same snapshot. |
| Load | Run the sustained archive and export checks with the current throughput and latency budgets. |
| Mutation | Reverse each path check and run bounded mutation on the diff. |

No change to capture permissions or retention policy is planned.

At `1d3b195` a Unix directory spelled `alias/../archive` named a different directory after lexical cleanup. For each format the temporary test returned a different packet, wrote 32 files to the other directory and removed its original same-named segment. The intended segment survived retention. Four path-only checks failed with a parent component before, after and between separators.

Pass the unmodified directory to the OS. Join only generated or enumerated basenames. Use the same path for active segment bookkeeping, session ownership, scans and retention. Windows now uses the shared capture-file opener for locks and snapshot metadata so those paths no longer go through a second lexical cleanup. An initial check for two consecutive dots was too broad. A directory named `captures..old` exposed the extra `./` in the index key. Check full components instead.

| Category | Result |
| --- | --- |
| Unit | Passed. Seven scan paths, including the working directory, a name with two dots and parent traversals with or without a trailing separator. |
| Integration | Passed on Linux. Real JSONL and binary segments under a symlink followed by a parent component. |
| Positive | Passed. The session and historical readers returned the newest segment. Direct reopen and indexed reads agreed. |
| Negative | Passed. The other directory kept its single byte-identical segment. |
| Stress | Passed. 32 forced rotations per format with a one-byte cap. All 20 focused tests passed ten times with 32 workers and the race detector. |
| Chaos | Passed. The frozen session reported the missing parent and returned its packet once the parent came back. |
| Load | Passed both million-frame TCP controls on tmpfs with zero loss. Fixed and high-entropy inputs achieved 104,991 and 104,987 frames/s with p95 of 4.165 and 4.146 ms. Rotational qualification remains separate. |
| Mutation | Passed all five targeted controls and both generated faults in 4 GiB scopes without swap. |

Linux `make check` passed with 98.0% aggregate coverage. Both lint profiles, strict docs, read-only terminal trials, summaries, exports, shutdown and the pipeline passed. Windows amd64 built the CLI and all eight test packages for each of the default and performance profiles. Darwin amd64 and arm64 built the three portable test packages. Vet passed for these profiles. Native tests and the Windows store policy check are still pending. The Linux source scan and Windows binary scan reported zero reachable vulnerabilities. The scanners also identified 11 and two module-level advisories respectively outside the imported packages.

### Rotational results at 477af66

The integrated HDD command stopped at the first six-million-frame gate. A separate six-million-frame run with exports also failed. Each used the Linux project partition on rotational ext4, private loopback traffic, a 4 GiB memory limit and no swap.

| Check | Capture | Capture with exports |
| --- | ---: | ---: |
| Received | 6,000,000 | 6,000,000 |
| Acknowledged | 5,200,224 | 5,569,601 |
| Records/s including shutdown | 81,585 | 83,327 |
| Full-queue losses | 799,776 | 430,399 |
| Incomplete snapshots out of 285 | 62 | 25 |
| Failed independent history probes out of 158 | 68 | 20 |
| First gap at sequence | 1,207,263 | 3,626,098 |
| Shutdown including final barriers, s | 5.933 | 9.591 |
| Final file and directory sync, s | 3.666 | 8.961 |
| Whole drive including other writers, MB/s | 94.15 | 103.66 |

Both queues peaked at 125,128 pending records with 133,386,448 payload bytes. Neither reported a payload limit loss or a write failure. The last libpcap samples reported zero kernel and interface drops. Neither run supplied a complete recent-snapshot percentile. The export case produced 17 files and 17 confirmations for 20 requests.

The independent 100 synced exports of 1,000 frames each passed in 5.34 s against 10 s. The integrated gate did not reach either five-minute workload. The input payloads alone require 102.40 MB/s. The export trial retained 6,376,574,051 archive bytes in 48 files for 5,569,601 acknowledged records. That density requires about 114.49 MB/s at 100,000/s before filesystem overhead and exports. Whole-drive measurements describe these intervals only.
