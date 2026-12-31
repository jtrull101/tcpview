# Full HDD acceptance command

Run the existing six-million-frame check and both thirty-million-frame checks from one Linux checkout. Require verified rotational storage. Keep private loopback, independent replay, memory and latency limits and the full 400 competing syncs. Each workload has exclusive use of the benchmark directory during its trial.

- [x] Reproduce the missing combined command and prove that an inherited comparison flag can prevent a mandatory rotational check.
- [x] Run the workloads in order even with parallel Make jobs. Stop on the first missing pass or failed command.
- [x] Verify the real HDD workload and document results and prerequisites.
- [x] Run diagnostics, strict docs, repository checks and mutations for the changed Makefile.
- [ ] Pass the repository-wide mutation gate against the remote default branch.

The three child commands remain available for diagnosis and SSD comparisons. Never combine passing pieces of separate failed attempts into one result. No open design questions.

| Category | Scenario |
| --- | --- |
| Unit | Check the generated commands, workload names, order and rotational flag |
| Integration | Run recursive Make with the existing evidence checker and the real Linux host |
| Positive | Require every workload to pass exactly once |
| Negative | Reject a missing named result and keep comparison settings out of acceptance |
| Stress | Exercise parallel invocations with isolated traces and a high Make job count |
| Chaos | Fail each trial in turn, check that later ones never start and verify recovery |
| Load | Reopen every frame of the three rotational trials with the original rate and UI gates |
| Mutation | Drop a trial, change the medium or ignore a failing result |

The original targets accepted an externally supplied `HDD_MEDIA_FLAG` in place of each validated value, even when `REQUIRE_ROTATIONAL` was invalid. The combined target was absent. The new tests failed in both cases. The individual targets still accept explicit comparisons, while the new target passes `REQUIRE_ROTATIONAL=true` to each child. Only the validated setting can supply the internal argument.

Ten race-enabled repetitions passed with eight Make jobs. Injecting a failure after each pass line stopped the sequence at the failing workload. A subsequent clean sequence ran all three once in order. The existing named-result checks rejected each missing pass. Five explicit Makefile mutations failed the intended assertions.

One [full HDD run](../../docs/performance.md#full-archive-on-a-linux-hdd) at `40e3003` with the combined command passed on Linux. The WDC WD6003FZBX was rotational for all three trials. Peak pending counts were 56,746, 47,131 and 63,441. Replay matched all 66 million frames. All 1,754 live disk reads passed. The competing writer completed 369 syncs by the end of input verification and all 400 by 293.89 seconds. The slowest rate was 101,851 frames/s through final sync. Both terminal directions stayed below 49 ms at p95.

All eight categories passed for the command. Bounded mutation against `40e3003` ran the explicit fault tests. Gremlins found no changed production Go code. Strict documentation and `make check` passed at 97.7% aggregate coverage. Ten consecutive uncached suites passed all eight packages with 32 workers.

The wider mutation run against `cc189b0` killed 1,123 of 1,124 selected mutants before this Makefile change. The surviving array length mutation in PCAPNG option validation needs a decision. Keep the 100% gate.

## Separate mutation fixtures from HDD acceptance

On the busy workspace drive, 100 file sync calls alone took 17.15 seconds without tcpview. The export gate allows ten seconds for all 100 exports, including generation and sync. A coverage run can therefore fail before any mutation runs. Keep the existing export test in every suite. With approval, use the normal temporary directory for test fixtures during mutation and require an additional uncached pass on the verified workspace HDD.

- [x] Reproduce the mixed scratch placement and missing HDD export gate with workspace tests.
- [x] Keep Go build scratch in `/var/tmp`, use the system temporary directory for tests and retain each 4 GiB no-swap scope.
- [x] Require the existing 100 synced exports between the rotational trial and the two soaks. Preserve the ten-second limit, fail-fast ordering, replay and throughput checks.
- [ ] Verify both gates on the same revision and document the result.

| Category | Scenario |
| --- | --- |
| Unit | Compare the expanded mutation commands and exact uncached export invocation |
| Integration | Exercise Make, the pass checker, systemd limits and a real workspace on Linux |
| Positive | Require all four named trials in order |
| Negative | Reject missing export evidence, redirected test fixtures and cached exports |
| Stress | Run parallel workspace checks with eight Make jobs and per-run traces |
| Chaos | Inject an error after each named pass, stop immediately and verify clean recovery |
| Load | Time 100 serial exports of 1,000 frames and replay 66 million frames on the HDD |
| Mutation | Check explicit Makefile faults and both 100% production mutation thresholds |

No open design questions. A standalone workspace export run can diagnose latency on any drive. Only the combined run proves the medium and all four workloads together.

At `aca1fc8`, the new checks saw the old `TMPDIR` override, no export command, an incomplete sequence and a missing export pass that did not stop the combined run. With the updated recipes, ten race-enabled repetitions passed. The shared chaos scenario failed each child in turn after a pass line, checked the exact prefix and reran all four in order after recovery. All workspace mutations passed under the memory limit, including omitted exports, cached runs and redirected fixtures.

### Verify the actual test directory

The first attempt set only `GOTMPDIR=/var/tmp`. Both explicit suites passed, but coverage took 42.54 seconds for the 100 exports. In Go 1.27, `testing.T.TempDir` honors `GOTMPDIR` in preference to the system directory. A recipe-only check missed this.

- [x] Check the compiler executable and a real test directory under the nested coverage command.
- [x] Keep build and mutation scratch on disk, including the Gremlins worker directory. Clear both temporary overrides only when executing tests.
- [ ] Recheck the original budget, memory and full mutation scores.

The new directory probe failed before the fix because the compiler and test used the same directory. Its ten race-enabled repetitions now confirm that the test executable lives under the build directory and the test fixture under the Linux system temporary directory. The explicit controls also catch losing either clearance or running a compiler driver with the fixture settings.

With application code at `aca1fc8`, all 19 generated mutations since `a1a9633` were killed. The remaining 1,517 sites were outside the changes. Both explicit fault suites and the strict guide build passed. On rotational ext4 `/dev/sda4`, the standalone export command passed in 8.06 seconds. This diagnostic does not count toward the four-step qualification. Keep the full comparison to `origin/main` and the combined run open.

## Linux disk measurements at `4fa4903`

Both captures used the standard targets on rotational ext4 on the Linux project partition. Each ran under 4 GiB with swap disabled, using synthetic high-entropy datagrams over private loopback. No other tcpview tests ran concurrently. The 100 synced exports ran separately because the first capture stopped the combined target before its export step and both longer soaks.

| Result | Full retention | With 20 concurrent exports |
| --- | ---: | ---: |
| Received | 6,000,000 | 6,000,000 |
| Acknowledged | 5,279,943 | 5,798,357 |
| Frames/s through shutdown | 81,735 | 90,705 |
| Queue drops | 720,057 | 201,643 |
| First missing sequence on replay | 4,128,184 | 4,354,790 |
| Incomplete snapshots | 60 of 285 | 11 of 285 |
| Failed history reads | 52 of 158 | 14 of 158 |
| Final sync, seconds | 4.761 | 3.582 |
| Total shutdown, seconds | 6.339 | 6.150 |
| Whole disk read / write, MB/s through sync | 17.83 / 109.91 | 2.49 / 113.44 |

Neither run recorded payload-limit drops, write failures, or kernel or device drops at the last sample. Both hit 125,128 pending frames. The incomplete snapshots prevented a valid p95. The live rewind checks for 79 queries in each trial had completion p95 below 2.98 ms. All 20 concurrent exports reopened, totaling 524,186 frames with export feedback p95 of 17.111 ms. The standalone 100 synced exports of 1,000 frames each took 2.40 seconds. Those passes do not qualify either live capture.

A temporary observer used directory events at segment creation to sample the test scope's dirty and writeback byte counts. The largest sampled sums were 776.09 MB and 796.92 MB respectively. At the last observed rotation they were 592.55 MB and 361.90 MB. Samples exclude later changes and the final sync. These are scope measurements and can include export files. The whole-disk write rates include unrelated work. Both rates were below the measured 114.49 MB/s required just for this archive at target rate. This does not establish a drive maximum.

## Compare live capture to sequential payload writes

The Linux project partition has about 473 GiB free after restarting, up from 268 GiB on the last cold-detail run. Extent placement and other disk work can change throughput. Keep all four normal HDD steps and the separate live export check. Repeat on the same revision as the reader changes. Do not run other tcpview builds during the disk measurements.

- [x] Measure the unmodified commands, including final file and directory sync, independent history, p95 response and replay.
- [x] If capture misses, measure a private sequential file containing just the high-entropy 1 KiB payloads. Verify the actual disk, file size and every original payload after sync. In a separate control, signal one synced 16 MiB write every 75,000 frames, including frame zero.
- [x] Compare workload bytes, write stalls and elapsed time. Use these experiments only for diagnosis. Keep the original capture requirements.

The control omits headers, metadata, packet capture, indexing, UI and archive rotation. It can write as fast as possible with no paced input. Its elapsed time includes returning all competing syncs and the payload file and directory barriers. It cannot qualify tcpview or set a bound on other drives.

### Linux capture results at `55c1a36`

The project HDD had 676 GiB free at the start of the combined run. `make -j8 performance-hdd-check` stopped at its first six-million-frame capture. The standalone 100 file exports took 5.25 seconds. The separate live export workload confirmed 18 of 20 files. A request at snapshot 159 encountered an export still in progress. Neither trial produced a valid snapshot p95.

| Linux rotational ext4 | Full retention | Concurrent exports |
| --- | ---: | ---: |
| Received | 6,000,000 | 6,000,000 |
| Acknowledged | 3,646,149 | 5,720,177 |
| Queue drops | 2,353,851 | 279,823 |
| Frames/s including shutdown | 54,089 | 86,780 |
| Time in final barriers, seconds | 5.539 | 7.929 |
| Shutdown, seconds | 10.125 | 8.595 |
| First absent sequence on reopen | 1,354,344 | 3,115,799 |
| Incomplete snapshots out of 285 | 168 | 16 |
| Failed disk reads out of 158 | 118 | 21 |
| Whole disk writes through sync, MB/s | 81.67 | 109.08 |

Both runs reached 125,128 pending records with 133,386,448 bytes of payload buffers. Queue capacity accounted for every drop. Neither run reported a write failure, a payload-limit rejection or a nonzero device or kernel drop count at the last sample. The incomplete history invalidates the latency result even though live rewind completed quickly. Both 30-million-frame capture steps remain open on this revision.

### Payload-only controls on the same Linux HDD

Neither control sustained the required rate. Both replayed every byte after synchronization. These are unpaced diagnostics under the 4 GiB, zero-swap limit. They omit every frame header and archive field. The second job queued one 16 MiB write and sync per 75,000 input frames starting at frame zero. Both ran in private directories on the project filesystem.

| Sequential 1 MiB writes | Payloads only | With additional writer |
| --- | ---: | ---: |
| Verified 1 KiB payloads | 6,000,000 | 30,000,000 |
| Bytes in second file | 0 | 6,710,886,400 |
| Seconds issuing primary writes | 55.645 | 307.806 |
| Seconds waiting for the second writer after primary writes | 0 | 56.458 |
| Final file and directory sync, seconds | 7.635 | 0.059 |
| Total seconds / target | 63.281 / 60 | 364.323 / 300 |
| Payload MB/s | 97.091 | 84.321 |
| Combined MB/s / minimum for these controls | 97.091 / 102.40 | 102.741 / 124.77 |
| Whole disk write MB/s through sync | 98.84 | 106.28 |
| Primary write p95, ms | 16.397 | 16.439 |
| Longest primary write, seconds | 2.088 | 14.351 |

Only 173 of 400 competing syncs had completed when the main writer finished. All 400 finished before replay. An extent sample at the start of replay found 717 extents for the 30.72 GB payload file and 212 for the other file. Their ranges began about 1.3 TiB apart within this partition. These placements and whole-disk rates are observations from this run. They do not isolate a cause or predict other disks. The current archive needs 114.49 MB/s before competition, or 136.86 MB/s with these extra writes. Both acceptance requirements stand.

## Qualify an independent rotational USB drive

Run the ordinary capture and export commands on `beb6574` in a fresh directory on a Linux-mounted exFAT HDD. Point only the test process's temporary directory there through `WORKSPACE_EXEC`. Keep compilation and logs on the Linux host. Require the kernel's rotational flag on the actual archive filesystem and the original private loopback, deadlines, queue size, 4 GiB no-swap limit, syncs and replay. The drive is connected over USB 3 at a negotiated 5 Gbit/s. The bus rate does not measure sustained disk throughput.

- [x] Verify the selected USB disk, exFAT status and free space. A read-only check reported clean, with a pre-existing dirty flag. The owner confirmed the volume was disposable. Do not format or repair it.
- [x] Run the combined gate and preserve a nonzero exit if any step fails. Time 100 synced exports separately when an earlier failure prevents that step.
- [x] Check exports during capture on the same revision. Report rates through final sync, p95 and replay independently.
- [x] Verify cleanup of the private folder, unmount and recheck filesystem consistency.

### Lossless input with a slow final sync at `beb6574`

The USB disk reported queue depth one and write-through caching. The archive directory and test exports used a private mount restricted to a new folder. The USB drive had 715 GiB free. No other tcpview workload ran during either capture.

| Linux on a rotational exFAT USB HDD | Capture | Capture with exports |
| --- | ---: | ---: |
| Frames received, acknowledged and verified on reopen | 6,000,000 | 6,000,000 |
| Dropped / failed / pending at shutdown | 0 / 0 / 0 | 0 / 0 / 0 |
| Peak queued and in-flight frames | 45,759 | 87,498 |
| Peak payload bytes | 48,779,094 | 93,272,868 |
| Archive bytes in 51 segments | 6,869,332,525 | 6,869,334,522 |
| Snapshot / live p95 in ms, 285 pairs | 48.879 / 16.149 | 32.609 / 15.788 |
| Live rewind p95 in ms, 79 queries | 6.124 | 11.156 |
| Correct independent disk reads | 158 / 158 | 156 / 158 |
| Input and interaction seconds | 57.353 | 57.245 |
| Shutdown seconds including sync | 27.844 | 36.419 |
| Final file and directory sync seconds | 25.084 | 34.039 |
| Seconds through sync, 60 allowed | 85.197 | 93.664 |
| Whole disk writes through sync, MB/s | 80.64 | 79.51 |
| Frames/s through sync | 70,425 | 64,059 |

Both failed the throughput target. No kernel or interface drops appeared at the last sample. The combined command stopped after the first workload. Neither 30-million-frame qualification ran. All 100 separate synced exports of 1,000 frames passed in 1.15 seconds.

All 20 concurrent exports reopened with 524,223 matching frames. Export feedback p95 was 16.754 ms. Both disk misses concerned sequence 5,775,000. Its two snapshots covered only 5,768,880 and 5,773,232 acknowledged packets. Live rewind could preview the queued packet and the final archive contained it. Neither substitutes for a correct disk read at the time of the query.

The folder was empty at cleanup, the private volume unmounted and a second read-only consistency check reported clean. The pre-existing dirty flag was still set.

- [x] Compare a sequential stream of synthetic 1 KiB payloads with no archive overhead. Verify every generated byte after file and directory sync.
- [x] Check cold detail completion on separate three-million-frame PCAP and PCAPNG files after cache advice.

In a second private directory on the same USB HDD, an unpaced control wrote one sequential file with 6,144,000,000 bytes of high-entropy payloads. It omitted the capture path, headers, UI, rotations and metadata. Primary 1 MiB writes took 22.296 seconds (p95 9.246 ms, maximum 35.945 ms). File and directory sync took a further 48.173 seconds. Every byte passed replay, but 70.469 seconds through sync gives only 87.187 MB/s. Sustaining 100,000 such payloads a second requires 102.4 MB/s before the first byte of record framing. Fast buffered returns do not establish durable throughput.

The two cold detail tests on `beb6574` both passed. Each read 20 distant frames out of three million after cache advice and checked the selected payload. The p95 and maximum were 13.133 and 25.652 ms for PCAP and 15.052 and 31.345 ms for PCAPNG. The original file digests matched. This predates the asynchronous detail changes in the integrated browser branch. The control directory was removed, the USB drive unmounted and read-only verification again reported a clean filesystem with the original dirty flag.

## Full retention after archive ownership and metadata validation

At `ff7b92c`, run the existing workloads on the Linux workspace HDD. The archive writer now verifies directory and file identity, validates metadata-only flags and preserves the two-file background retirement limit. Keep the 4 GiB no-swap budget and all original deadlines.

- [ ] Verify six million frames and both history reads per sample under load.
- [x] Require 100 synced exports.
- [ ] Require full retention of both thirty-million-frame workloads, including 400 competing syncs.
- [x] Measure the six-million-frame capture with simultaneous PCAPNG exports separately.
- [x] Measure cold read-only PCAP and PCAPNG detail on the same physical disk.

The workload uses synthetic private loopback traffic. No physical adapter, USB or dual-boot volume is part of this run.

The WDC WD6003FZBX Linux workspace had 1.4 TiB free. `make -j8 performance-hdd-check` stopped at the first workload. Both long runs remain unqualified. Separately, the same workspace completed 100 synced exports of 1,000 frames in 1.93 s. No other tcpview build or workload ran during these measurements.

| Six million received | Full retention | With live exports |
| --- | ---: | ---: |
| Acknowledged | 6,000,000 | 5,425,513 |
| Frames/s through sync | 100,625 | 76,198 |
| Queue drops | 0 | 574,487 |
| Peak pending | 111,672 | 125,128 |
| Failed disk reads out of 158 | 1 | 42 |
| Incomplete snapshots out of 285 | 0 | 40 |
| Final file and directory sync, seconds | 0.958 | 9.075 |
| All disk writes through sync, MB/s | 117.27 | 95.55 |

All six million records reopened from 51 segments in the first trial. Snapshot, live and completed rewind p95 were 33.02, 16.66 and 2.38 ms. Query 64 needed sequence 4,800,000. At its first snapshot, 4,794,532 records had been acknowledged. Another 14,080 completed during the read. The second snapshot succeeded. The missing first read still fails acceptance.

With live exports, 17 of 20 files and confirmations completed. The first absent sequence on reopen was 3,980,814. Incomplete snapshots invalidate the p95 score. All drops were at queue capacity. Neither run showed a nonzero final kernel or interface drop count, a payload rejection or a write failure.

The two separate cold-detail trials each checked 20 distant frames in a three-million-record file after cache advice. PCAPNG detail p95 was 141.17 ms and classic PCAP was 103.63 ms. Both missed 100 ms. During a deliberately blocked detail read the terminal still responded to movement, queued input and cancellation within 17.31 ms p95. The disk was 99.94% busy over the full command including fixture generation and verification.

- [x] Trace individual write, range submission, lock and retention stalls before changing the writer. Keep diagnostic builds separate from acceptance.
- [ ] Recheck sustained lossless capture, competing writes, live export completion and cold detail latency on an unmodified build.

### Distinguish long stalls from average throughput

A separate build added timing probes around the existing operations at `ff7b92c`. It made no scheduling changes. Over six million arrivals, 450 batches took at least 15 ms and totaled 36.02 s. The slowest flushes occurred in the first MiB after rotation. At 105,000 offered frames/s the 125,128 slots can hold about 1.19 seconds of arrivals when the queue starts empty.

| Phase over 15 ms | Count | Total seconds | Longest seconds |
| --- | ---: | ---: | ---: |
| Buffered flush | 311 | 15.83 | 3.543 |
| Linux range submission | 118 | 19.74 | 2.132 |

No individual lock, identity check, append or retention step hit 15 ms. The highest dirty plus writeback sample at a segment boundary was 811 MB. The writer acknowledged 5,088,678 frames and the queue dropped 911,322. Whole-drive writes through final sync averaged 90.03 MB/s. Moving the range call off the writer alone would leave the long flushes. An earlier [single-request experiment](../../docs/performance.md#full-retention-under-writeback-stalls) also failed.

The next control used one sequential file, 1 MiB writes and six million high-entropy 1 KiB payloads without archive overhead. The writes took 29.92 seconds. File and directory sync took 12.74 seconds. Every byte matched after reopening. Throughput including sync was 144.04 MB/s while the longest write took 2.087 seconds. This faster control ran separately under changing drive traffic. Neither its average nor the traced capture is an acceptance result.

### Five-minute retention on the same revision

The unmodified `performance-soak-hdd-full` ran separately with `REQUIRE_ROTATIONAL=true`. It received all 30 million packets and acknowledged 29,847,130 at 102,699/s including 3.55 s of final barriers. The disk averaged 118.33 MB/s of writes. The first failed read at sequence 27,675,000 preceded any drops. It saw 99,294 pending and 27,649,964 acknowledged. Replay first found a gap at sequence 27,776,116.

The queue dropped 152,870 frames at its slot limit. Twelve of 798 disk reads and 13 of 1,428 snapshots were incomplete. Final kernel and interface drops, write errors and payload rejections were zero. The 253 segments totaled 34,171,647,694 bytes. Throughput alone cannot qualify this result. The separate competing-writer check remains open.

### Full retention with competing writes at `07cb232`

The standalone `make REQUIRE_ROTATIONAL=true performance-soak-hdd-shared-full` trial used the Linux ext4 project HDD under 4 GiB without swap. The machine remained busy. No other tcpview build ran during this trial. The workload received all 30 million frames. Its last libpcap sample reported zero kernel and interface drops.

| Check | Result |
| --- | ---: |
| Acknowledged through shutdown | 28,135,697 at 93,607/s |
| Queue drops, all at the slot limit | 1,864,303 |
| Peak pending frames and payload bytes | 125,128 and 133,386,448 |
| Longest consecutive loss | 169,819 frames |
| Failed writes | 0 |
| Incomplete recent snapshots | 131 of 1,428 |
| Failed disk reads | 145 of 798 |
| Other file syncs by end of input and deadline | 230 then 296 of 400 |
| Final file and directory sync | 527 ms |
| Device write rate through shutdown, all jobs | 124.43 MB/s |

The first disk miss requested sequence 1,275,000 with 82,160 still pending and zero drops. That snapshot covered 1,273,086 records. Reopening verified 2,644,166 consecutive frames before finding sequence 2,750,015. The 239 segments occupied 32,212,244,586 bytes. The competing file reached 4,982,833,152 bytes. A 297th block was present, but only 296 syncs completed within the deadline. The incomplete views invalidate the snapshot p95.

Over 300 seconds, 30 million 1 KiB payloads plus 400 writes of 16 MiB need 124.77 MB/s before headers or filesystem overhead. At 1,144.89 bytes per recorded frame, the workload needs 136.86 MB/s. The device sample includes other jobs and shutdown, and cannot establish a hardware ceiling. This failed result cannot qualify a capture even if another run on the drive passes.

### Direct binary assembly at `89a48e4`

On the Linux workspace HDD, `make -j8 performance-hdd-check` stopped at the first six-million-frame run. The writer now encodes directly in free space in the segment buffer when a record fits. Queue capacity, writeback thresholds and sync requirements stayed unchanged. The capture ran under 4 GiB without swap, with no competing tcpview job.

| Check | Result |
| --- | ---: |
| Frames received | 6,000,000 |
| Final kernel and interface drops | 0 |
| Acknowledged through shutdown | 5,625,007 at 86,931/s |
| Queue drops, all at the slot limit | 374,993 |
| Longest run of drops | 142,791 |
| Peak pending frames and payload bytes | 125,128 and 133,386,448 |
| Failed writes | 0 |
| Incomplete snapshots | 29 of 285 |
| Failed history reads | 24 of 158 |
| Input and interactions | 57.283 s |
| Shutdown including 4.611 s of final syncs | 7.424 s |
| Device read and write rates through sync, all jobs | 0.09 and 103.44 MB/s |

The first failed query needed sequence 4,350,000. The archive snapshot covered 4,326,880 records. Independent replay found sequence 4,587,375 where it expected 4,444,584. The 48 segments occupied 6,440,006,485 bytes. No snapshot p95 qualifies with incomplete samples. The ordered command did not reach its export or five-minute stages.

A separate unpaced single-file control wrote six million high-entropy 1 KiB payloads in 1 MiB chunks in the same memory budget. Every byte matched on reread. Writes took 35.058 s plus 5.984 s for file and directory sync, giving 149.70 MB/s. The p95 write took 13.17 ms, but three individual writes took over 4.15 s each. The control omitted capture, record framing, indexing, rotation and historical reads. It does not measure how fast those operations can run together.

A second instrumented capture sampled process I/O, disk counters and cgroup memory at rotation and after any batch lasting 125 ms or more. Of 258 batches above 15 ms, 179 spent at least 15 ms on a writeback request (26.83 s total, 490 ms maximum). Another 69 flushes crossed 15 ms (6.83 s total). No individual lock, identity or retention check reached 15 ms.

| Flush duration | Position in file | Dirty plus writeback at preceding rotation | Pending at return |
| --- | ---: | ---: | ---: |
| 2.083 s | 125.5 MiB | 727 MiB | 125,128 |
| 1.664 s | 0.4 MiB | 775 MiB | 125,128 |

All six million frames reached the pipeline, but this diagnostic lost 438,869 queue entries. It missed 22 of 158 disk reads and 32 of 285 snapshots. The first missing point query needed sequence 5,100,000 and saw 5,077,243 acknowledged before any queue drop. Replay expected 5,202,115 and got 5,359,206. The drive averaged 97.79 MB/s of writes through shutdown including other jobs. The two stalls confirm that a long flush can occur well past the start of a segment. The sample at the preceding rotation cannot identify the exact dirty balance at the start of the write.

Two separate unmodified commands passed on the same HDD under 4 GiB with swap disabled. `make performance-export-load` completed all 100 synced exports of 1,000 frames in 8.11 s. `make performance-offline-hdd` verified 20 distant details per format after cache advice on three-million-frame files. PCAPNG detail p95 was 45.61 ms with a 49.44 ms maximum. PCAP detail p95 was 91.23 ms with a 114.87 ms maximum. With a read blocked, movement, queued input and cancellation stayed below 17.29 ms p95. Earlier cold runs on this device exceeded 100 ms.

The unmodified `performance-hdd-export` trial with `REQUIRE_ROTATIONAL=true` completed 13 of 20 exports and confirmations. All six million packets arrived. The queue rejected 1,359,423 at its slot limit, including one run of 394,428. The writer acknowledged 4,640,577 at 70,266/s. Payload limit rejections, failed writes and final kernel and interface drops were zero. Of 285 snapshots, 94 were incomplete. Of 158 reads, 79 failed. The first failed request needed sequence 150,000 when 140,323 records were acknowledged and none had been dropped. Replay expected 564,459 and got 628,805.

Final file and directory sync took 7.779 s. Whole-drive throughput through shutdown was 8.96 MB/s read and 87.13 MB/s written, including exports and other jobs. This is below the 102.4 MB/s needed for payloads alone. The workload remains unqualified.

## Recheck HDD acceptance and diagnose late delivery

- [x] Run the ordered gate and preserve its first failure.
- [x] Check the full five-minute stream and live exports separately on the Linux workspace HDD.
- [x] Separate the cost of syncing a staged export from writing and publishing it. Compare rotation sizes under the original memory limit.
- [ ] Qualify the unmodified combined workload, including the shared 30 million frames, and live exports.

### Linux workspace at `908078d`

The ordered `make -j8 performance-hdd-check` stopped during its first capture. All 6,000,000 frames reached tcpview with zero kernel and device drops. The archive acknowledged 5,318,039 at 77,772/s through sync. The queue rejected 681,961 at its slot limit, with 241,560 consecutive rejections. No payload-limit rejection or failed write was reported. Pending frames peaked at 125,128 with 133,386,448 payload bytes.

| Check | Result |
| --- | --- |
| Snapshots | Failed with 44 incomplete out of 285. No qualifying p95. |
| Disk history | Failed 38 of 158 reads. At sequence 4,275,000 the snapshot covered 4,242,039 records. |
| Input and interactions | 57.335 s |
| Shutdown | 11.045 s including 6.008 s to sync files and directory |
| Device activity through sync | 2.17 MB/s read and 94.04 MB/s written across all jobs |
| Independent replay | Failed. Received sequence 4,499,179 in place of 4,366,911. |

A diagnostic scan of disk usage in the separate test-log directory overlapped the end of capture and the start of replay. The first failed history query recorded 132,268 drops at 00:27:47 UTC, before that scan began around 00:28 UTC. No other build ran alongside the test. The result cannot quantify what the drive would have delivered in isolation. The command did not reach the 100 synced exports or either 30-million-frame workload.

### Linux workspace at `91ef214`

The ordered `make -j8 performance-hdd-check` passed the first trial on the same rotational ext4 WDC disk. The 4 GiB no-swap scope retained all 6,000,000 high-entropy 1 KiB frames. No other tcpview workload ran at the same time.

| Check | Result |
| --- | --- |
| Delivery and archive rate | 102,281 frames/s through shutdown. Zero kernel, interface or queue drops, failed writes or pending records. |
| Input and shutdown | 57.477 s and 1.185 s, including 1.140 s for final file and directory sync |
| All traffic through sync | 0.08 MB/s read and 118.07 MB/s written |
| Peak queue | 62,179 frames and 66,282,814 payload bytes |
| Terminal p95 | 48.67 ms for recent snapshots and 16.11 ms for live, 285 transitions each |
| Live rewind | 79 complete queries, 2.80 ms p95 |
| Independent replay | Every frame verified. 6,869,333,663 bytes across 51 binary segments. |

The second step exported all 100 views of 1,000 packets with a file sync before publication. It failed at 17.668 s against 10 s. The ordered command stopped at that failure. Measurements taken separately cannot pass that gate.

The separate `performance-soak-hdd-full` run received all 30 million frames. At 103,108 acknowledgments/s through sync, the rate passed but the count, interactions and recovery failed. Capture and interactions took 285.976 s. Shutdown took 2.075 s including 1.943 s for final file and directory sync.

| Check | Result |
| --- | --- |
| Acknowledged | 29,700,361 |
| Queue rejections | 299,639 at the slot limit, including a run of 133,672. No payload rejections or write failures. |
| Peak pending | 125,128 frames and 133,386,448 payload bytes |
| Last sampled kernel and interface drops | Both zero |
| Incomplete snapshots | 20 of 1,428. No qualifying p95. |
| Failed history reads | 33 of 798. The first needed sequence 8,175,000 with 124,935 pending and zero drops before the read. |
| Device activity through sync | 0.98 MB/s read and 118.57 MB/s written across all jobs |
| Independent replay | 8,249,200 consecutive records. Found 8,249,472 next. |
| Retained archive | 34,003,612,846 bytes in 252 segments |

At this record size, 105,000 arrivals/s require about 120.21 MB/s while input is active. A separate timing build measured the 100 exports, without other tcpview work at the same time. The repeated workload spent 1.808 s in sync calls with 34.15 ms p95 and 50.51 ms maximum. Other steps took 66 ms in aggregate. This was a different load interval. It does not identify the cause of the earlier missed deadline.

With `REQUIRE_ROTATIONAL=true performance-hdd-export`, all six million records reopened without loss and all 20 exports completed. They contained 523,464 frames in total. The p95 response was 16.81 ms for export feedback, 32.26 ms for recent snapshots and 15.85 ms for live. All 79 live rewind requests completed. Peak pending reached 70,700 frames. The rate failed at 96,575 frames/s. The 57.333 s of input and interactions left 2.667 s of the 60 s budget. Shutdown took 4.794 s including 3.583 s of sync. Through sync the drive averaged 0.22 MB/s read and 121.11 MB/s written.

#### Effect of a larger rotation threshold

Two private timing builds around `91ef214` kept the live-export workload and the 4 GiB scope. Both recorded batch phases lasting at least 15 ms and sampled cgroup memory at rotation and after stalls of 125 ms. The larger segment build ran first.

| Segment | Slow flushes | Slow range requests | Longest request | Highest sampled dirty plus writeback | Peak pending |
| --- | --- | --- | --- | --- | --- |
| 513 MiB | 24 in 1.435 s | 266 in 30.285 s | 567 ms | 512 MB | 110,355 |
| 129 MiB | 9 in 0.472 s | 216 in 21.989 s | 419 ms | 221 MB | 60,442 |

With the larger threshold, response 231 timed out waiting for a complete recent view. The writer counted all six million frames without queue loss. That trial did not establish complete exports or recovery. The instrumented default verified all six million frames and all 20 exports. Its p95 times were 32.35 ms for snapshots, 15.68 ms for live and 16.67 ms for export feedback. Shutdown took 2.448 s including 2.393 s of sync. The measured rate was 100,425/s. Host load varied. Neither diagnostic establishes repeatability or replaces the unmodified gate. Keep the current 129 MiB threshold.

## Recheck durability after the dense timestamp and browser changes

Use the Linux workspace HDD with the original 4 GiB scope and swap disabled. Run the four ordered steps once, retaining the first failure and all preceding results. Run any steps the failure prevented separately to identify the remaining limits. Check live exports separately in either case. Report whole-drive numbers during capture through shutdown separately from the following replay.

- [x] Verify the backing device and run the ordered test on a clean checkout.
- [x] Account for every frame through sync and reopen in both 30 million frame trials, including all 400 competing syncs in the shared trial.
- [x] Check 100 synced exports and 20 exports concurrent with the six million frame input.
- [ ] Qualify the entire workload on an unmodified build.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare normalized times to the standard writer including fractional seconds, offsets and invalid inputs. |
| Integration | Exercise private loopback, libpcap, the terminal, rotating binary files, file and directory sync and independent reopen. |
| Positive | Match every sequence number and raw frame digest, and verify requested history reads. |
| Negative | Check reported rejection and delivery counts, truncation, duplicate frames and failed operations against the actual files. |
| Stress | Preserve the existing queue and memory ceilings over 30 million frames. |
| Chaos | Run concurrent syncs under the same memory limit, retaining the original deadlines for recovery and shutdown. |
| Load | Require 100,000 frames/s through sync with 1 KiB payloads, zero loss and p95 terminal response below 100 ms. |
| Mutation | Run the existing timing, file and evidence checks with all changed production lines in the bounded gate. |

### Linux workspace at `6afa68a`

The ordered run stopped at its first step. The six-million-frame test received every input. It rejected 127,148 at the queue's slot limit, including 121,608 in one stretch. The writer reported no failed writes or payload-limit rejections. It acknowledged 5,872,852 frames at 91,212/s through sync. Nine snapshots were incomplete and live rewind query 70 returned no matching frame. Disk replay found sequence 1,988,634 after the first 1,983,229 consecutive records. The 50 segments held 6,723,762,470 bytes.

The standalone export load passed all 100 synced exports of 1,000 frames in 3.29 seconds. That result and the later tests cannot qualify the failed ordered run.

The standalone 30-million-frame workload without the competing test writer stored 34,346,666,451 bytes across 254 segments. Every payload and the ordered digest matched on reopen. It failed two historical lookups of sequence 2,175,000, one stride behind live capture. The two snapshots covered 2,165,277 and 2,174,493 acknowledgments. The latter was 508 records short because numbering starts at zero. After that read the writer had reached 2,187,293. All 399 live rewinds completed at 6.91 ms p95, including a preview for query 29.

| Check | Six million | Thirty million | Thirty million shared | Six million with exports |
| --- | ---: | ---: | ---: | ---: |
| Received | 6,000,000 | 30,000,000 | 30,000,000 | 6,000,000 |
| Acknowledged/s through sync | 91,212 | 103,730 | 87,268 | 99,713 |
| Queue rejections | 127,148 | 0 | 3,651,469 | 0 |
| Peak pending | 125,128 | 89,918 | 125,128 | 52,147 |
| Input and interactions (s) | 57.857 | 286.034 | 300.000 | 57.327 |
| Shutdown including sync (s) | 6.530 | 3.179 | 1.927 | 2.846 |
| Final sync (s) | 5.332 | 2.134 | 1.864 | 2.808 |
| All jobs on disk, read / write MB/s | 1.60 / 104.88 | 1.04 / 119.20 | 0.35 / 117.34 | 0.09 / 124.27 |
| Snapshot / live p95 (ms) | 9 of 285 incomplete | 49.77 / 17.20 | 257 of 1,428 incomplete | 33.78 / 17.04 |
| Failed historical reads | 13 of 158 | 2 of 798 | 291 of 798 | 0 of 158 |
| Full replay | Failed | Passed | Failed | Passed |

With the competing writer, 30 million inputs arrived and 26,348,531 were acknowledged. All 3,651,469 rejections occurred at the slot limit, including a run of 217,368. The first failed historical read occurred before any rejection. The snapshot covered 3,870,872 records and the requested sequence was 3,900,000. The first 3,996,768 records matched on reopen. Sequence 3,997,665 appeared next.

When input verification finished after 285.722 seconds, 261 competing syncs had completed. At 300 seconds the count was 303 of 400. The final competing file held 304 chunks of 16 MiB. File length alone would overstate timely completion. Returned write calls took 61.218 seconds in aggregate and returned sync calls took 227.930 seconds. The archive held 30,166,142,282 bytes.

The shared run needs at least 124.77 MB/s to write 30.72 GB of high-entropy payloads and 6.71 GB of competing data in 300 seconds, even if all headers and archive metadata were free. The current record size raises that to about 136.86 MB/s. The 117.34 MB/s measured here includes all jobs through final sync. That is a measurement of this interval on this volume. Other intervals on the same disk have been faster. A larger queue alone cannot close a sustained bandwidth deficit by the same deadline.

With live exports enabled, all six million packets matched on reopen and all 20 export files passed independent verification of their 522,998 packets. Feedback took 17.35 ms p95. All 79 live queries completed at 2.92 ms p95. The 51 segments occupied 6,869,334,902 bytes. The 60.173 seconds through sync missed the unchanged 60-second budget by 173 ms. None of the four trials reported a kernel or interface drop at the final sample. These runs do not establish reliable lossless capture on a busy HDD.

### Recheck after grouping index updates at `be5dee9`

On the rotational Linux workspace the six-million-frame capture passed the 60-second limit including final file and directory sync. All 6,000,000 live records matched the complete replay. Snapshot and live p95 were 37.66 and 16.00 ms. All 79 rewind queries completed at 2.56 ms p95 and both reads per sample passed. Input and interactions took 57.333 seconds, shutdown took 2.177 seconds and the final sync accounted for 2.124 seconds. Peak pending was 43,750 frames. The 51 files occupied 6,869,334,778 bytes. Throughput was 100,824 frames/s with the whole drive writing 116.48 MB/s. The separate 100 synced exports of 1,000 frames each passed in 2.47 seconds.

The ordered target then stopped at the dedicated 30-million-frame test. All 30 million arrived. The archive rejected 2,392,156 when the queue filled, including a run of 312,936. The longest allowed queue held 125,000 waiting and 128 in flight. At the first historical miss, the snapshot covered 6,064,477 records and requested sequence 6,075,000. No drops had occurred yet. Reopening reproduced the first gap after 6,189,349 records. The next sequence was 6,373,410. The 234 files occupied 31,607,912,449 bytes. Final libpcap counters reported no kernel or device drops. In all, 27,607,844 records were acknowledged at 93,683/s, with 144 of 1,428 snapshots incomplete and 161 of 798 historical reads missing. The drive read 0.60 and wrote 108.13 MB/s through sync. Final sync took 7.038 seconds.

The separate shared test lost input before it could measure sustained performance. libpcap reported 955 kernel drops and zero device drops. The pipeline received 145,757 records with zero archive drops and zero write errors. Only two of 400 competing syncs finished. Verification ended after 2.06 seconds and worker collection after 2.76 seconds. The PTY waited for snapshot 11 until the 310-second deadline and the original input error was missing. See [the terminal trial](../terminal-rate/plan.md#interrupted-live-input).

The live export test received all six million frames with zero reported kernel and device drops. It acknowledged 4,267,646 and rejected 1,732,354 when the queue filled. The drive wrote 99.07 MB/s and read 1.55 MB/s through sync. Input and interactions took 57.284 seconds and shutdown took 11.181 seconds, including the 10.499-second sync. There were 123 incomplete snapshots of 285 and 107 failed reads of 158. Only ten of the required twenty exports were present and confirmed. A new request at snapshot 187 found another export still running.

The six-million-frame pass does not qualify this drive for sustained lossless use. These tests exercised synthetic traffic on Linux private loopback with a 4 GiB limit and no swap. The device rates include other processes on the busy workspace drive.

### Temporary lossless encoding experiment

At `be5dee9` the full archive occupied 1,145 bytes per frame. The dedicated five-minute test wrote 108.13 MB/s through sync. Even at that rate the archive needs to stay below 1,082 bytes per frame to reach 100,000/s before other writes. Compare a private experimental encoding with the same high-entropy synthetic records. Existing readers need their current record boundaries and checksum behavior. No format change is approved for publication.

- [x] Prove a size target of at most 1,080 bytes per frame on a fixed 4,096-record fixture. Keep the raw bytes and existing timestamps, metadata, summaries and checksums.
- [x] In a temporary build only, store changed bytes of a bounded prefix relative to a complete earlier record. Make every live and historical index group independently readable.
- [x] Require both full and sliced replay before measuring the HDD. Record all failures and the cost of compatibility and recovery. Decide whether any sustained gain justifies a new user choice.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare complete records and exact encoded sizes, including uncommon timestamps. |
| Integration | Reopen several segments with both live and cold indexes. |
| Positive | Read a full snapshot, a frozen shorter one and single records. |
| Negative | Refuse lost anchors, length changes and corrupted records. |
| Stress | Cross batch, rotation and historical group boundaries. |
| Chaos | Damage one full record and one dependent record. Verify recovery at the next full record. |
| Load | Use private loopback, final sync and a complete digest comparison on the workspace HDD. |
| Mutation | Break mask restoration and group boundaries before considering adoption. |

### Private comparison at `7bf34f4`

The initial fixture mistakenly shared a session between simultaneous writers in different directories. The ownership check rejected their snapshots. Giving each case its own session left only the expected size failure in the control. Each of four cases wrote 4,096 frames with 1,024 high-entropy payload bytes and 42 header bytes. The comparison covered both session and historical readers, with a 260 KiB rotation threshold or a 129 MiB single segment.

| Encoding | Stored bytes per frame |
| --- | ---: |
| Existing HDD binary | 1,138.89 |
| Changed bytes within a 104-byte prefix | 1,067.59–1,070.94 |
| Align prefixes across differing timestamp lengths | 1,061.70–1,064.74 |

Both experiments kept complete anchor records and validated the reconstructed bodies with the original CRC32C. The ordinary prefix experiment went through one six-million-frame Linux HDD test. Incomplete snapshots and lost frames prevent qualification.

| Measurement | Result |
| --- | --- |
| Received / acknowledged | 6,000,000 / 4,572,396 |
| Queue losses / write errors | 1,427,604 / 0 |
| Last reported kernel / interface drops | 0 / 0 |
| Archive size | 4,907,709,675 bytes, 1,073.33 per acknowledged frame |
| All disk activity through sync | 72.29 MB/s written, 9.19 MB/s read |
| Final file and directory sync | 24.299 s |
| Throughput through sync | 55,513 frames/s |
| Snapshots and range reads | 122 of 285 incomplete, 101 of 158 reads failed |
| Reopen | Sequence 1,623,236 where 1,617,724 was due |

| Coverage | Result |
| --- | --- |
| Unit, integration, positive | Passed fixture size, exact restored packets, frozen partial and full reads and single-frame queries over both segment sizes. |
| Negative | Passed incomplete and noncanonical mask, missing patch and oversized expansion checks. |
| Stress | Passed across nine batch sizes including one record and 1,024 records, rotation and historical group boundaries. |
| Chaos | Detected damage to the anchor and all three dependent records and to one further packet. Recovered at the next anchor. |
| Load | Failed on the system HDD. A complete replay and snapshot p95 are unavailable. |
| Mutation | All four temporary source edits to reconstruction, group and rotation alignment and the size limit caused their required failures under the 4 GiB no-swap guard. |

Discard both encodings. A damaged anchor would affect other records and earlier readers could not open the new layout. Even with no overhead, this run's total disk bandwidth was below the 102.4 MB/s needed for payloads alone. No format, checksum, queue or deadline changed in the product.

### HDD verification before the next live-index experiments

All results below use `5d6a015`, the Linux rotational ext4 workspace, a private loopback namespace and temporary synthetic data. The 4 GiB capture scopes had no swap. No build or mutation job was started during the timed workloads. Host contention and disk placement varied.

`make -j8 performance-hdd-check` stopped at the first capture. The remaining commands ran independently. The 100 individually synced exports of 1,000 frames passed in 2.02 s. The ordered target remains failed.

| Test | Six million | Thirty million | Thirty million plus competing syncs |
| --- | ---: | ---: | ---: |
| Received | 6,000,000 | 30,000,000 | 30,000,000 |
| Acknowledged | 5,497,719 | 28,010,995 | 23,571,699 |
| Lost when queue filled | 502,281 | 1,989,005 | 6,428,301 |
| Longest consecutive losses | 259,159 | 335,956 | 401,105 |
| Through final sync, frames/s | 78,765 | 94,450 | 76,679 |
| Final sync, s | 7.891 | 7.704 | 7.340 |
| All disk writes through sync, MB/s | 92.09 | 108.88 | 102.53 |
| Disk reads missed | 25 / 158 | 158 / 798 | 418 / 798 |
| Incomplete snapshots | 29 / 285 | 124 / 1,428 | 399 / 1,428 |
| Live rewind completion p95, ms | 4.64 | 6.53 | 6.61 |
| Sequence due at the first replay gap | 5,077,419 | 5,597,135 | 2,154,739 |
| Bytes retained | 6,294,276,859 | 32,069,476,637 | 26,986,973,748 |

The final samples showed zero kernel and interface drops and no archive write errors. Each queue reached 125,128 frames. Incomplete snapshots provide no qualifying UI p95. On the shared drive 201 syncs finished by the end of input and 234 of 400 by the deadline. The in-flight operation did not count. The competing file reached 3,942,645,760 of 6,710,886,400 bytes. The drive wrote less than the 124.77 MB/s minimum for payloads and the competing file alone. These whole-device counters include other work and do not establish a hardware speed limit.

The separate six-million-frame capture with concurrent exports preserved every record. The replay matched all 6,000,000 frames in 51 binary segments totaling 6,869,332,113 bytes. All 20 exports contained their expected 528,744 frames in total. Feedback took 16.91 ms p95, recent snapshots 34.56 ms and returns to live 16.36 ms. All 79 live rewinds completed with a p95 of 2.63 ms. Whole-drive writes were 121.46 MB/s. Input and interactions took 57.311 seconds. Shutdown took 4.239 seconds, including 3.331 seconds for the final sync. The 61.550-second result missed the deadline by 1.550 seconds at 97,481 frames/s. No drop, write failure or pending frame remained. All test directories were removed at exit.

## Distinguish missing retained data from inconsistent totals

The shared run reported 26,986,973,748 bytes from the archive and the same number from the directory, followed by a nil error. Both totals were below the required 30,720,000,000 bytes. The message hid the cause of failure.

- [x] Reproduce that diagnostic with a small deterministic test. Check lower and upper limits separately from disagreements and I/O failures.
- [x] Keep both existing size calculations, equality, the inclusive bounds and failure behavior. Include the measured value and required range when a limit fails.
- [x] Exercise both archive formats, a real rotation and directory errors. Verify the six targeted mutations and the guide.
- [ ] Pass the repository checks and the named HDD workloads.

| Coverage | Scenario |
| --- | --- |
| Unit | Independent minimum, maximum, mismatched totals and lookup error. |
| Integration | Check actual rotated binary and JSONL files against the writer and the directory listing. |
| Positive | Accept both exact endpoints and valid sizes in between. |
| Negative | Identify one byte below or above the allowed range and the actual shared trial values. |
| Stress | Check large totals and all 30 million expected frame payloads without narrowing the counts. |
| Chaos | Inject a size query failure, preserve its cause and resolve it on the restored input. |
| Load | Run the real size check with the existing capture and export tests. Keep disk acceptance independent of diagnostic coverage. |
| Mutation | Replace the bounds, make them exclusive, discard a size discrepancy or an underlying error. |

The original check failed four message assertions and lost the wrapped permission error for both binary and JSONL files. The corrected check passed all exact-boundary, large-value and mismatch cases. Real eight-segment fixtures tested an injected lookup error and restoration in both formats. Ten focused 32-worker race runs, the performance-tagged suite and six independent mutations under the 4 GiB guard passed. The change affects test diagnostics only.

| Coverage | Result |
| --- | --- |
| Unit, positive, negative, stress | Passed the bounds, disagreement and large total cases. |
| Integration, chaos | Passed the rotation, failure and restored lookup checks. |
| Mutation | Passed all six targeted faults. The full comparison remains open. |
| Load | Failed retention on the solo and shared 30-million-frame captures. The capture with exports missed the rate target. |

The strict guide build passed. The uncached 32-worker `make check` at `5d6a015` with these test changes stopped in the race suite. The live index took 11.692 seconds and the four 30,000-section PCAPNG runs took 10.069 to 10.687 seconds. Each limit remains ten seconds. The HDD diagnostic had no effect on those paths.

## Verify full retention after the PCAPNG allocation change

- [ ] Run the ordered HDD check on the rotational ext4 workspace with synthetic private loopback traffic, 4 GiB of memory and no swap. Keep all syncs and every existing deadline.
- [ ] Diagnose any failure and measure unrun workloads separately. Verify real-time history reads and full payload replay.
- [ ] Check the six-million-frame capture with 20 concurrent exports, including export feedback and independently reopened files.

The prior trials set the comparison. Report kernel and archive drops separately. Require 100,000 frames/s through final sync, complete replay and p95 below 100 ms. Do not count an incomplete sample as a passing interaction.

### Linux checkpoint at `f7621c3`

- [x] Record the first failure of the ordered run and the separate export and solo measurements.

| Frames received | Queue drops | Archived through shutdown | Whole drive writes | Incomplete snapshots |
| ---: | ---: | ---: | ---: | ---: |
| 6,000,000 | 2,583,369 | 49,904/s | 99.82 MB/s | 173 of 285 |
| 30,000,000 | 4,019,751 | 87,763/s | 108.47 MB/s | 305 of 1,428 |

Both runs received every frame and reported zero write errors. The queue filled in both runs. Neither supplied a valid snapshot p95. The short run reported zero sampled kernel and device drops and failed replay. The solo run completed final sync before the Windows handoff stopped replay. The separate 100 synced exports passed in 8.86 seconds. Shared capture and the 20 live exports remain pending.

### Busy Linux drive at `44c92fb`

The ordered check stopped on its first capture. All six million inputs arrived with zero sampled kernel or device drops. The full queue rejected 4,573,966 frames. No write call reported failure. Whole-device writes averaged 67.51 MB/s through sync including other jobs. Even the high-entropy payloads alone require 102.4 MB/s. The test acknowledged 1,426,034 at 13,587/s through shutdown. Final sync took 27.57 s. Reopening first found a gap at sequence 132,339. Incomplete snapshots (249 of 285) preclude a valid UI p95. No later workload counts as a pass from this run.

Go's post-test cache maintenance delayed the report. The test itself took 107.64 seconds. The reported rate excludes the later cleanup.
