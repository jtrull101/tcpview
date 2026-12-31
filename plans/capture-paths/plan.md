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

## Retain only in the writer's directory

The review of `c817c64` found that checking the directory type alone allows a writer to adopt a different archive at the same path. A moved active segment may still accept appends through its old descriptor. A standalone history reader must continue treating an absent directory as empty.

- [x] Reproduce the problem before the first write, between batches, during rotation and before eviction. Include a same-size segment replacement.
- [x] Record the identity of the directory selected at initialization. Validate it and the active segment before appending, before acknowledging a scan and against the directory handles used for creation or eviction.
- [x] Check both encodings, restored session indexes, symlink traversal, concurrent owners and bounded retirements.
- [x] Run focused and package race checks, mutation, repository checks and the retention workload.
- [x] Compile the store tests and run vet for Windows amd64 and macOS amd64 and arm64.
- [ ] Check full HDD trials and native CI.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare the active descriptor and the directory entry without following a replacement symlink. |
| Integration | Rotate, read and retire real JSONL and binary segments through the same archive writer. |
| Positive | Restore the original directory and resume writing. Verify both independent reads and indexed queries. |
| Negative | Refuse missing or different parents and stale active names. Preserve every byte in the replacement. |
| Stress | Keep rejecting batches beyond one rotation and respect two pending closes and 64 MiB. |
| Chaos | Move a directory or segment, insert a same-name replacement and restore it. Verify counts before and after recovery. |
| Load | Measure retention scans, sustained capture with replay and synchronized exports. |
| Mutation | Remove identity checks and bypass directory-relative operations. Require full coverage and efficacy. |

A failed batch is never acknowledged. A storage change that occurs during a flush can leave bytes in the original file. The writer cannot undo a completed filesystem write. Keep the private archive directory stable until capture has stopped.

### Directory replacement results against 870f61d

The initial 12 cases all failed before the correction. A writer that had acknowledged one record accepted six more after the directory moved. The original descriptor was still open. Three cases also removed another writer's closed segment. Moving the parent or active file during writeback produced a successful reply with the new data detached. A first correction still acknowledged two batches when the path moved during a stalled retirement. It also failed to hold an open directory when the same writer resumed after closing.

The writer now keeps one directory handle to prevent its identity being reused, releases it at close and reopens the verified parent on reuse. It checks the active handle before appending, after listing and after an eviction can block. Rotation and removal use verified directory handles. The final removal checks the locked segment relative to the same handle. This still assumes control over the private archive directory. An arbitrary simultaneous change to an entry between its last check and removal is outside the cooperating writer lock.

| Coverage | Result |
| --- | --- |
| Unit | Passed directory and file identity, same-size replacement, symbolic alias and close-error cases. |
| Integration | Both formats passed first-write, active, rotation, recovery and root-relative removal on Linux. |
| Positive | Recovery restored historical, independent and indexed reads. An independent reader still returns empty history for a missing folder. |
| Negative | The new directory and original bytes remained intact. No detached batch was acknowledged. |
| Stress | All focused race tests passed ten times at 32 workers. Admission still required room for the file count and byte reservation. |
| Chaos | Moving paths before append, at writeback and during a blocked eviction now fails the batch. Each scenario restored service on the same writer. |
| Load | On this busy host the 32-file writer scan measured 86.0 µs before and 103.3 µs in the first candidate. At 273 files the measurements were 515.9 and 542.3 µs. The separate scan benchmark also varied with load. |
| Mutation | All 20 focused overlays and both full explicit suites passed. Bounded Gremlins killed all 22 selected faults. None of the 1,666 skipped sites was on a changed line. |

Two existing traversal overlays now hit a typed identity failure before the competing file can be changed. The mutation tests require that specific failure. The original file and directory content assertions remain in place.

The Linux repository check passed at 97.9% aggregate statement coverage. Both million-frame TCP retention profiles passed on tmpfs. Fixed and high-entropy payloads reached 104,949 and 104,968 frames/s through drain. Their model p95 values were 4.027 and 4.035 ms rounded up. Both reported zero drops, failures or pending packets and checked the retained sequences. HDD acceptance through final sync remains a distinct requirement.

## Limit configuration reads to regular files

A private named pipe supplied valid settings to the configuration loader. Without a peer the same open can block before capture starts. Inspect the target, open without waiting for a writer and compare the descriptor with the original file before reading. Preserve missing-file defaults, regular-file symlinks and path semantics through parent links. Remove the file-inclusion exemption.

- [x] Prove a FIFO can currently supply settings. Cover unreadable paths, directories and malformed JSON.
- [x] Exercise native home and XDG selection with independent command environments. Remove process-wide test mutations and skips.
- [x] Verify the selected regular file on its open handle before reading. Report changes and close errors.
- [x] Run repeated parses, concurrent replacement and recovery, live and offline command selection, cross-builds, lint and bounded mutation.

| Coverage | Scenario |
| --- | --- |
| Unit | Distinguish a missing file from a failed read or a replaced file. |
| Integration | Open real settings files, symbolic links and pipes. |
| Positive | Read optional mappings and retain explicit flag precedence. |
| Negative | Reject an opened substitute, unreadable targets, malformed settings and nonregular files. |
| Stress | Keep random bytes and all override combinations. |
| Chaos | Replace a regular target, verify rejection, then restore the original and accept it. |
| Load | Keep all 50,000 reads of a real configuration. |
| Mutation | Bypass the regular-file check or identity match and require the tests to reject both. |

Before the change, a named pipe supplied `no_archive` and a same-size replacement with the original modification time supplied a new archive directory. A directory reached the read call. The new checks rejected all three. Ten race-enabled runs with 32 workers passed for configuration paths and capture inspection. After switching fixture opens to confined paths, ten more pipe and replacement cases passed. All 50,000 settings reads completed in 2.61 s under the race detector.

| Coverage | Linux result |
| --- | --- |
| Unit and positive | Passed XDG, roaming and home fallbacks, empty paths, ordinary files and explicit overrides. |
| Integration | Passed the native CLI, static build, summary, terminal and read-only PCAP and PCAPNG workloads. |
| Negative | Passed missing files, malformed JSON, missing permissions, directories, pipes and separator cases. |
| Stress | Passed all override combinations and 300 reproducible byte sequences per run. |
| Chaos | Rejected replacement and removal, then read the restored original. |
| Load | Passed the 50,000-read workload. |
| Mutation | Caught six targeted changes, both full explicit suites and all seven generated changes against `5612892`. None of the 1,751 skipped sites touched changed lines. |

The strict guide and `make check` passed with 98.1% aggregate coverage. A separate lint audit with both test exemptions removed reported zero config findings. Windows amd64 vet, application and affected test builds passed. Windows and macOS native runs and the wider HDD gates remain open.
