# Export from live capture or rewind

Measure the cost of pressing `e` on a completed ten-second archive snapshot with one million TCP frames carrying 1 KiB each. Require feedback and a return to live capture within the existing 100 ms UI budget. Time the key separately from reading history and writing the file.

- [x] Reproduce the delay through a real terminal and verify whether the model blocks on publication.
- [x] Share the pending export command with offline browsing. Keep each request bound to the original complete selection. Preserve the metadata, gap and preview guards.
- [x] Keep shutdown and source changes safe, including a direct terminal exit. Stop intake on quit before awaiting file completion.
- [x] Verify status, errors, full output, concurrent input, bounded memory and the original capture workload. Document observed limits.
- [ ] Verify the full mutation gate and hosted platform tests.

| Category | Scenario |
| --- | --- |
| Unit | Pending state, completion identity, export guards and shutdown order |
| Integration | Real archive, PTY, exclusive publication and independent packet reader |
| Positive | Filtered live frames and complete rewind survive navigation to another view |
| Negative | Reject previews and incomplete or redacted history. Prevent duplicate requests and partial files |
| Stress | One million selected records and repeated keys during publication |
| Chaos | Stall the export, continue capture, close the source and retain late write failures |
| Load | Check terminal response while writing and verify one million packets. Recheck high-rate HDD ingestion separately |
| Mutation | Bounded changed-line mutation and explicit faults in lifecycle and selection |

Use the current archive and queue settings. The response budget covers feedback. Total export duration depends on the storage device. No open questions.

## Linux results

At `0b28c7e` the filtered selection test found the file already published before the key handler returned. Both quit paths failed the pending-write check. On the WDC WD6003FZBX the first terminal response to `e` took 6.08 seconds for one million packets.

The live command holds the fixed selection and destination across ring eviction, filter changes and interface switches. Only a loading preview has reusable storage. The existing completeness check rejects that preview. Closing the terminal directly and delivering the command share a single write. On a keyboard quit the live source and archive drain first. Finishing the write preserves an earlier source error.

Ten race-enabled repetitions passed. Holding the writer at entry did not prevent 4,001 records reaching the archive. A missing destination retained the prior error and the late write failure. A terminal deadline after capture stopped exposed a second issue in the PTY harness. It treated a closed source as a finished export. Both success and failure cases failed before the harness adopted the CLI's unconditional shutdown. All ten repetitions then passed.

The [rewind export trial](../../docs/performance.md#export-from-rewind) required rotational storage and ran in 4 GiB without swap. Both trials verified all one million exported frames and the additional live frame. The second also required the full quit screen while writing. It measured 16.34 ms for export, 17.40 ms to return to live capture and 16.26 ms for quit. Help and live p95 were below 18 ms.

The first mutation run exposed two Makefile faults aimed at the wrong recipe after adding a second memory limit. The rewind trial now shares the existing 4 GiB scope with the compact workload. Five race-enabled repetitions caught changes to memory, swap and media checks.

Both read-only browser trials passed on the shared command path. Feedback took 16.00 ms for PCAP and 14.96 ms for PCAPNG. Navigation stayed below 18 ms at p95. The independent reader verified six million packets after exit. Source digests and input directories were unchanged.

The original `make -j8 performance-hdd-check` passed with the same HDD and memory limits. A local cache directory lookup overlapped part of the dedicated 30-million-frame run. Only the shared trial includes a controlled competing writer.

| Trial | Frames/s through sync | Snapshot p95 | Live p95 | Peak pending | Live reads | Replayed |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Short | 102,759 | 32.61 ms | 16.00 ms | 43,684 | 158/158 | 6,000,000 |
| Dedicated | 104,763 | 49.80 ms | 16.89 ms | 62,482 | 798/798 | 30,000,000 |
| Shared | 102,362 | 48.90 ms | 15.72 ms | 71,655 | 798/798 | 30,000,000 |

The shared trial finished all 400 competing syncs by 292.51 seconds. Libpcap reported zero kernel and interface drops. The archive reported zero dropped, failed and pending frames at shutdown. These tests use a private loopback device.

## Exports during full retention

The additional trial keeps the six-million-frame requirement, all history reads and the usual 285 recent and live key pairs. It also exports 20 of the completed 250 ms snapshots and includes the exported files and their directory in the final sync. Verify each output count against the screen, each packet against the reopened archive and all archive records against the live digest. The UI budget still applies to all three actions.

- [x] Measure concurrent export and capture in a temporary test on the unchanged HDD writer.
- [x] Attribute final sync time to archive and export files. Compare an earlier write barrier if export files delay shutdown.
- [x] Verify throughput, UI response, late write errors and recovery before retaining a change.

The first run matched 523,203 exported packets and all six million archived frames. Export feedback p95 was 16.75 ms. Snapshot and live p95 were 32.34 and 15.67 ms. Final sync took 2.91 seconds, bringing elapsed time to 60.36 seconds. Throughput failed at 99,407 frames/s. All other checks passed. Preserve the 60-second limit.

The instrumented comparison also failed at 98,567 frames/s. It took 385 ms to sync exports and 1.74 seconds to sync the archive. The terminal and capture drain consumed 1.40 seconds before the barriers. All 523,112 exported packets matched.

A temporary change synced each staging file after flushing the PCAPNG stream and before publication. It kept the final barriers on both directories and every file. It verified 524,795 exported packets, all six million archive records and all history reads. The final export sync fell to 57 ms. Total throughput was 101,060 frames/s with 16.67 ms export p95. Individual export syncs took 414 ms to 1.03 seconds in the background.

| Category | Additional scenario |
| --- | --- |
| Unit | Require the data barrier after flushing and before publishing |
| Integration | Stage and reopen real files, including empty and untimed captures |
| Positive | Reopen every successful export and match its records to the archive |
| Negative | Reject a failed barrier without touching a competing destination |
| Stress | Hold publication while repeated keys arrive. Exercise concurrent publishers |
| Chaos | Inject a late write failure and recover on the same destination |
| Load | Export 20 snapshots through the PTY while capturing six million UDP frames on the HDD |
| Mutation | Remove the barrier, move it early or discard its error |

The comparison with a 256 KiB output buffer also passed at 100,543 frames/s. Neither throughput nor feedback improved in that trial. Keep the existing buffer size.

The first unit checks observed zero syncs for both timed and untimed PCAPNG streams. The corrected writer waits for file data before exclusive publication. A failed barrier cleans up the private stage. The existing target remains intact if another process claims it. The directory entry still has no power-loss guarantee. Ten race-enabled repetitions passed, including injected failure and successful retry.

The new [integrated command](../../docs/performance.md#export-during-sustained-capture) verified all 20 captures, 522,891 exported packets, 158 live history reads and six million original frames. It sustained 100,043 frames/s with export feedback p95 of 16.70 ms. A diagnostic repeat verified 525,841 exported packets at 100,186 frames/s. At shutdown the scope still had 258 MiB dirty or under writeback. Compare earlier writeback near rotation in the separate terminal rate trials.

The first default lint check identified benchmark helpers only exercised in tagged tests. A new default test drives 20 exports using both pending and complete status messages, then checks the published files against a real archive. The control tests reject incorrect counts, bodies, wire lengths, timestamps and overlapping selections. Ten race-enabled repetitions and both default and performance lint passed.

After adding the file sync, the terminal verified one million packets from rewind and three million each from PCAP and PCAPNG. Rewind export, live return and quit took 16.28, 16.38 and 17.22 ms. Offline export feedback took 16.18 ms for PCAP and 12.32 ms for PCAPNG. Navigation p95 stayed below 18 ms.

| Coverage | Result |
| --- | --- |
| Unit, positive, negative | Passed. Pending identity, preview rejection, selection changes, late errors and no overwrite |
| Integration | Passed on Linux with dynamic and static libpcap. Windows and macOS execution awaits hosted CI |
| Stress, chaos | Passed. Concurrent input, stalled publication, injected file sync failure, shutdown and retry |
| Load | Passed. All seven million exported packets verified in the large selection trials, plus the concurrent capture trial above |
| Mutation | Passed for this change. All 13 selected mutants were killed in a 4 GiB scope. Full branch coverage remains blocked on the PCAPNG option tracker |

`make check` passed with 97.7% aggregate and 99.3% UI coverage. The race detector ran in `make check` and the focused tests. Ten additional uncached `make test` runs at 32 workers passed across eight packages. The Windows CLI and both Windows test profiles cross-compiled. Both Darwin architectures passed cross-compilation and vet for store, filter and export. The documentation build passed with a Material end-of-life notice. The vulnerability scan reported no affected calls and 11 advisories in required modules.

## Writer and export contention at 4a67329

The rotational HDD first passed both cold detail trials, all six terminal browsing trials, two read-only export trials and the rewind filter, memory and export checks. The independent readers matched all seven million exported frames. PCAP and PCAPNG export feedback took 17.05 ms and 66.46 ms. Navigation during each export stayed below 17.20 ms p95. Rewind export and return to live took 16.25 and 16.84 ms.

The six-million-frame live trial timed out waiting for export feedback at pair 75. The queue rejected 317,214 frames in total and 196,311 consecutively at worst. Peak pending was 125,128 frames and 133,386,448 payload bytes. Libpcap reported zero kernel or interface drops. The early terminal exit prevented replay. Over a 67.75 s interval covering most of the trial, the whole drive wrote 105.22 MiB/s. That includes other processes. At 100,000 frames/s, the archive alone needs about 109.2 MiB/s on this input.

- [x] Measure archive batches and export requests independently under the same workload. Account separately for competing writes and incomplete history.
- [x] Reproduce any missed feedback with a held publication. Keep the single outstanding export, the original selection and the full packet checks.
- [ ] Verify six million archived frames, 20 exports, 285 pairs of complete terminal updates, all live reads and both final syncs. Preserve the 60 s deadline, 100 ms response limit, 128 MiB queue and 4 GiB process limit.
- [ ] Verify the full and rolling HDD trials separately. Record observed conditions and failures.

| Category | Check |
| --- | --- |
| Unit | Distinguish a requested export from a prior result and an unavailable selection |
| Integration | Observe the terminal, original archive and exclusive PCAPNG publication together |
| Positive | Verify each completed export in order against the reopened archive |
| Negative | Reject wrong counts, stale replies, duplicate publication and incomplete history |
| Stress | Preserve bounded storage and feedback while repeated keys arrive |
| Chaos | Hold one write, change selection, then release or fail the write and check recovery |
| Load | Retain the full HDD, rewind and offline response deadlines |
| Mutation | Exercise request identity, terminal response recognition and export counts |

### Refused export requests

A temporary timing probe reproduced the missing response. Syncing a staged export took 4.54 seconds. The next scheduled export arrived after 2.8 seconds while the previous one was still running. The terminal kept showing the old count. A later archive flush blocked for 2.08 seconds. That run rejected 722,889 packets with zero reported kernel and interface drops.

The original tests reproduced two problems. Pressing `e` during a write gave no feedback, and a previous export with the requested count could be credited as a fresh one. Report the skipped key alongside the original filename or its outcome. Keep that notice through any completion before redraw, then clear it on the next key. Keep only one write outstanding.

The benchmark rejects a complete refusal frame immediately and records the error for the final result. It still requires all 20 exports. Holding the first command until the next request originally stopped the run at pair 19, after 419,749 pipeline frames. The amended trial completed 285 pairs, drained and reopened all six million packets, and failed as required. It identified refusals at pairs 19 and 243. It reached 91,425/s through sync with 18 exports.

The new terminal tests caught a silent refusal and a previous count matching the requested count. Both completion outcomes, a real terminal shutdown with the first job still queued and 2,048 more keys during a pending offline selection passed. The shared chaos test held publication while capture continued. Three existing partial-history fault injections needed updated source locations. One further injected fault accepted the home cursor as the end of a refusal. The new partial-frame fixture caught it. All ten focused fault injections then passed within the 4 GiB scope.

### Temporary HDD comparisons

The two sequences below used the same drive, queues, input schedule, data verification and final file and directory syncs. The export variant requested Linux range writeback immediately before each staged file sync. The segment variant requested only a remaining partial range at rotation. Each change ran separately in a temporary build. The last column counts published files, which can be fewer than expected when snapshots are incomplete or writes overlap.

| Order | Build | Acknowledged | Frames/s through sync | Dirty or writing at close | Exports |
| ---: | --- | ---: | ---: | ---: | ---: |
| 1 | Control | 6,000,000 | 99,164 | 360 MiB | 19 |
| 2 | Export writeback | 6,000,000 | 100,933 | 209 MiB | 20 |
| 3 | Segment tail | 6,000,000 | 101,692 | 146 MiB | 20 |
| 4 | Segment tail | 6,000,000 | 96,528 | 394 MiB | 18 |
| 5 | Export writeback | 5,402,796 | 76,843 | 560 MiB | 15 |
| 6 | Control | 5,172,955 | 83,552 | 366 MiB | 13 |

Only trials two and three passed. Trial five recorded 11.16 MB/s of reads and 94.95 MB/s of writes across the drive. A six-second interval included approximately 43 MB/s of reads and 44 MB/s of writes. Neither policy passed twice. Keep both out of the shipping code.

### HDD file allocation

On the same rotational ext4 workspace, compare the existing writer with Linux keep-size allocation for each new segment and for each private export. Inspect extents only after the timed sync and verification. Counts include one unwritten extent in the segment reservation run.

| Temporary build | Frames/s | Queue drops | Archive extents / files | Export extents / files | Drive writes through sync, MB/s |
| --- | ---: | ---: | ---: | ---: | ---: |
| Existing | 96,346 | 0 | 301 / 51 | 39 / 20 | 119.82 |
| Reserve segments | 70,846 | 1,427,408 | 245 / 39 | 30 / 13 | 89.70 |
| Reserve export bytes | 90,505 | 313,660 | 380 / 49 | 17 / 16 | 112.33 |

The first run verified all six million archived packets and 486,693 exported packets. The archive and exports occupied 7.40 GB, requiring at least 123.4 MB/s over the 60-second budget. The drive delivered less across all writers. Terminal p95 was 65.55 ms for snapshots, 17.02 ms for returning to live and 17.61 ms for exports. Both reservation variants also failed. Export reservation reduced fragmentation in the exported files but still left 513 MiB dirty or in writeback at the last segment. These were different allocations and concurrent workloads. Keep all reservation changes out.

### Queued terminal redraws

A complete race suite then exposed a stale redraw before the refusal. The terminal test accepted the previous count. Five deterministic cases reproduced accepting an older pending or completed job, an incomplete filename, another destination and a stale frame before a new filename. Confirm a request only after a complete screen with its row count, destination and a new name. Match the displayed name to the file on disk. Bound the full reply, even when directory names contain the cursor delimiter. Leave the separate incomplete-history detector unchanged.

At 140 columns the absolute workspace path clipped the filename, causing the real PTY test to reach its 20-second deadline. Use the shorter of the relative and absolute paths to the same private directory. Keep the refusal and the active filename on separate lines. A failed write leaves no blank confirmation.

Twenty race-enabled repetitions passed with the real workspace path. Twenty more passed the focused live, offline, terminal, marker and stalled-publication cases. All 17 targeted mutation checks passed in the 4 GiB scope, including stale replies, incomplete or unbounded frames and mismatched filenames. The bounded mutation run against `4a67329` killed the single generated mutant. Repository-wide mutation, live HDD acceptance and native CI remain open.

The corrected terminal trial verified every one of 6,000,000 frames and all 20 named exports containing 524,810 packets. Archive and libpcap loss counts were zero. Peak pending was 84,406. The 285 snapshot and live pairs measured 34.01 and 17.12 ms p95. Export feedback p95 was 17.04 ms. The complete run failed at 99,065 frames/s. Input and interaction took 57.23 s and final file and directory sync took 3.30 s, leaving total time at 60.57 s. Device writes through sync averaged 123.63 MB/s across all workloads. The guide, export, pipeline and shutdown checks passed. The concurrent [index deadline](../indexed-load/plan.md#index-pressure-during-export-qualification) and HDD throughput remain open.

## Preserve export feedback during interface changes

An export belongs to the selection at the keypress. Changing capture sources must leave that job, its destination and its outcome visible until the next request.

- [x] Reproduce a lost export reply and a lost interface error on `a1a9633`.
- [x] Keep interface progress independent of pending writes, confirmations and failures. Show both outcomes in the picker and in the live view.
- [x] Check either reply order, recovery and retry.
- [ ] Verify stress, load, mutation and native CI.

| Coverage | Scenario |
| --- | --- |
| Unit | Deliver a result at four points around a source change and check each redrawn view |
| Integration | Write a real PCAPNG file with a one-packet selection and retry on an empty source |
| Positive | Keep the exact destination visible while opening a new interface and afterwards |
| Negative | Deny the new interface, remove the destination or fail both operations together |
| Stress | Cycle interfaces and replace the ring while exporting |
| Chaos | Delay publication through ingestion and shutdown, then verify late errors and recovery |
| Load | Repeatedly open the picker and export live selections under the existing time limits |
| Mutation | Lose interface progress, the destination or a concurrent failure and require a test failure |

All 16 combinations failed on the original UI. The four reply points cover the previous interface, the picker, opening and the completed switch. Each also checks a later source error and a new export. Twenty focused race runs and four injected faults passed, along with the interface load and stress tests, stalled publication, shutdown, pipeline, model size and export checks. Both bounded source mutation stages passed. Gremlins could not collect baseline coverage because 100 consecutive durable exports took 16.19 seconds on the busy HDD against the ten-second limit. The gate remains open.

### Bound writes to the private PCAPNG file

A 26,240-frame live-sized selection reached the file in 7,047 writes. In an untimed selection every Simple Packet Block went directly to the file, for 1,001 writes across 1,000 frames. Flushing the section before each such block is required to preserve order.

- [x] Compare the complete stream and count writes for tiny, timed, untimed and multi-section selections.
- [x] Coalesce writes for selections of at least 256 frames in one 64 KiB file buffer. Keep the small writer and drain every buffer before the existing file sync and exclusive publication.
- [x] Check failed full writes, partial tails and final section flushes, with recovery on a fresh destination.
- [ ] Verify real HDD load, bounded mutation, the guide, the complete suite and native CI.

| Category | Scenario |
| --- | --- |
| Unit | Compare byte order and write counts with direct section output |
| Integration | Check the complete private file at sync, then reopen successful exports |
| Positive | Verify ordinary, untimed and mixed sections with a partial tail |
| Negative | Reject an error from either buffer and retain the destination on conflict |
| Stress | Cross the 255 and 256 frame boundary and encode a complete 26,240-frame view |
| Chaos | Fail a full batch, a final partial batch or a section flush and verify recovery |
| Load | Publish 100 synced views and export 20 live snapshots during six million input frames |
| Mutation | Detect early publication, discarded writes, merged buffers and threshold changes |

The direct writer failed five write-count checks. The buffered writer produced identical bytes with one write for 1,000 timed or untimed frames, five for the mixed sections and 441 for the live view. In twelve alternating pairs on Linux tmpfs, 100 untimed exports took a median 99.05 ms with direct output and 25.61 ms with batching. The live-sized median changed from 32.08 to 29.00 ms. The small timed load showed no clear gain. A second prototype that let timed sections share the file buffer added branches without a consistent advantage.

The original fault probe missed an ignored error from the final timed section. The new single-frame control caught it. All seven publication and buffer controls, ten focused race runs, the export, pipeline and shutdown suites and uncached `make check docs` passed. Aggregate coverage was 97.9%.

In the Linux HDD trial using the temporary version of this buffer, 100 synced exports took 4.57 s. The separate live workload failed. All six million frames arrived, but the archive queue lost 690,274 and 17 of 20 exports completed. The whole drive averaged 99.98 MB/s written through final sync. The supplied payloads alone require 102.4 MB/s. No snapshot p95 is valid because 46 of 285 snapshots were incomplete.

An independent prototype allowed one outstanding Linux writeback request per segment and waited before rotation. It lost 856,865 frames. A single flush took 2.28 s, longer than the queue can absorb. Keep that writer out of the branch.

## Export confirmation parsing under contention

At `7a12b6e` seven consecutive 32-worker race suites passed. In the eighth, `TestSnapshotExportTrial` verified all 20 files but measured 147.96 ms p95 for a key written to a string builder and a complete reply in memory. Keep the wall clock and the 100 ms limit. Add a backlog of stale replies to exercise the same recognizers under sustained load.

- [x] Time the recognizers in a temporary build. Of 18 intervals over ten milliseconds during a 320-fixture concurrent run with the full suite, eight were in cursor matching and nine were in filename matching. The longest cursor check took 90.37 ms.
- [x] Reproduce with queued complete redraws. Compare the two recognizers to the original expressions across valid, malformed and truncated replies.
- [x] Remove measured overhead from the test reader. Preserve the scheduled key time, all observed replies, the final cursor, identity checks and every deadline.
- [x] Check interrupted reads, compare the benchmark and exercise focused race and mutation tests.
- [ ] Verify consecutive full suites, full mutation, the real terminal and HDD acceptance.

| Category | Scenario |
| --- | --- |
| Unit | Recognize numbered cursor commands and export names with exact boundaries |
| Integration | Parse complete PTY output and independently read the confirmed files |
| Positive | Accept fresh pending and published names after stale replies |
| Negative | Reject partial responses, invalid digits, extra suffixes and incomplete cursor commands |
| Stress | Process thousands of queued redraws under the race detector |
| Chaos | Interrupt the last cursor command and verify recovery without crediting a partial response |
| Load | Time 20 requests against the original strict budget, then run the live HDD trial |
| Mutation | Break cursor and name validation, timing and stale frame rejection independently |

The separate instrumented HDD trial verified all six million records and 522,639 exported frames at 100,259/s, with p95 snapshot, live and export times of 33.61, 17.02 and 16.69 ms. It measured drive activity and listed extents of the synthetic files after sync. The unmodified build previously lost 128,934 frames during a concurrent export run. The instrumented run cannot qualify the branch.

The new test queues 2,048 stale redraws before each of 20 fresh confirmations. With 32 workers and all packages under race detection, p95 fell from 1.584 s to 39.36 ms. The original trial with independently reopened files took 35.75 µs p95. All 3,341 boundary inputs agreed with the original expressions. They remain in tests as independent reference parsers.

| Per reply on Linux | Original | Byte parser |
| --- | ---: | ---: |
| Ordinary build | 1,517 ns, 282 B | 545 ns, 136 B |
| Race build | 36,736 ns, 28,293 B | 3,526 ns, 188 B |

Ten focused race runs verified all export files and the original deadline. The worst backlog p95 was 7.51 ms. The interrupted reader rejected the partial cursor and recovered on a complete response. All 17 explicit fault controls passed, including malformed timestamps in filenames, stale replies, incomplete screens and an added 100 ms delay. No clocks or response thresholds changed.

## Processing pending redraws at high concurrency

On `e6ba48d` the first four 32-worker runs passed. The fifth failed `TestSnapshotExportBacklog` at 154.72 ms p95. The actual 20-file confirmation trial in the same run took 34.57 µs p95. The backlog trial still needs to accept the first fresh response after every stale reply in the original 100 ms budget.

- [x] Profile queued responses under the race detector, with repeated and differing old names. Locate work performed once per redraw.
- [x] Reproduce the issue in a focused test, then improve the reader while keeping frame boundaries, refusals, timing and file validation intact.
- [x] Verify fragmented responses, failure recovery, mutation controls and focused race runs.
- [x] Verify all eight packages in ten consecutive 32-worker race runs.
- [ ] Verify the real terminal with simultaneous capture, sync and reopening every exported file.

| Coverage | Scenario |
| --- | --- |
| Unit | Complete and incomplete cursor commands and exact filename comparisons |
| Integration | Real file output and terminal command feedback in the same request |
| Positive | Each fresh reply follows only stale redraws, even if earlier names or display text change |
| Negative | Refusal, older filenames, partial responses, invalid delimiters and errors |
| Stress | Thousands of redraws and buffer boundaries under concurrent race tests |
| Chaos | Interrupt a partial frame, resume and preserve all prior confirmations |
| Load | Twenty 2,048-reply backlogs under the same p95 bound, plus the concurrent HDD export |
| Mutation | Alter reply boundaries, duplicate handling, confirmation identity, timing and refusal checks |

A race profile recorded 2,052 allocations per key after 2,048 stale replies. The reader copied each filename into a string before checking whether it belonged to an earlier command. The cursor check searched for a two-byte prefix on every redraw. An additional test found that a complete reply could fail with a full reader buffer even below the 64 KiB screen limit. That failure reproduced on a small buffer, a split cursor and a screen exactly at the limit.

The reader now compares borrowed names first and copies only a fresh match. It checks the last escape byte, opening bracket, row digits and terminator. A partial reader buffer continues into the same bounded screen. After rejecting a complete screen it consumes byte-identical copies already in the buffer, stopping before the first difference or partial copy. A different filename, refusal, cursor or next view remains available for full parsing.

| Race benchmark, median of four | Original | Revised |
| --- | ---: | ---: |
| 2,048 repeated replies, then a fresh name | 2.511 ms | 0.199 ms |
| 2,048 alternating replies, then a fresh name | 2.586 ms | 2.520 ms |
| Allocations per backlog in both cases | 2,052 | 4 |

The original full-suite delay also included scheduling and competing work. The isolated comparison does not establish how much of that delay came from the reader. Ten focused, 32-worker race runs passed, with the slowest backlog p95 at 1.43 ms rounded up. All 20 files were reopened per trial. Tests checked the first differing byte, a frame one byte over the limit, a truncated cursor, the next command and the restored reader after interruption. Six additional explicit mutations were caught. The bounded comparison from `683be61` also killed all nine selected production mutations in the archive reader. Gremlins does not generate mutations for Go test files. Uncached `make check` reported 97.9% aggregate coverage at the gate. Strict guide, read-only browsing, terminal, summary, pipeline, export and shutdown tests passed.

## Full checks at `e7e77cb`

The uncached 32-worker suite passed ten consecutive runs with test files in the normal Linux test directory. Each included the 100 synced exports, 65,536 live indexed records and a 50,000-row rewind. Rewind includes rendering. Backlog includes reading and recognizing the confirmation. Timings below round up to the displayed precision. Other programs consumed 0.63 to 3.60 logical CPUs on average during individual runs. Host load varies.

| Run | Live index, s | Rewind p95, ms | Export backlog p95, ms | Export test, s | Packages |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 6.449 | 9.48 | 4.61 | 2.17 | 8/8 |
| 2 | 7.161 | 12.69 | 19.29 | 2.66 | 8/8 |
| 3 | 7.386 | 22.91 | 7.21 | 2.25 | 8/8 |
| 4 | 7.202 | 35.86 | 1.01 | 1.98 | 8/8 |
| 5 | 7.131 | 24.54 | 13.78 | 2.01 | 8/8 |
| 6 | 7.211 | 30.35 | 0.82 | 2.06 | 8/8 |
| 7 | 9.151 | 49.23 | 12.59 | 4.16 | 8/8 |
| 8 | 7.347 | 54.25 | 21.92 | 2.66 | 8/8 |
| 9 | 7.278 | 24.74 | 5.95 | 2.85 | 8/8 |
| 10 | 7.147 | 15.69 | 7.86 | 2.7 | 8/8 |

The full bounded mutation gate against `origin/main` at `2b61a35` ran for 43 minutes 33 seconds. Both explicit suites passed. All 1,254 selected mutations were killed with no timeouts or errors. The 286 skipped sites were outside the changed lines. Each stage had 4 GiB and no swap. This includes the file retirement change that replaced a counter whose mutation timed out on Linux CI.

### Separate Linux HDD acceptance

`e7e77cb` failed two independent rotational storage requirements on the WDC WD6003FZBX with ext4. The test used a private Linux loopback network and synthetic high-entropy UDP frames. The 125,000 waiting slots, 128 MiB payload limit, 4 GiB scope and every durability operation were in effect.

| Check | Result |
| --- | --- |
| Capture with exports | Failed throughput. All six million packets acknowledged and reopened, 96,455/s including sync |
| Replay and interaction | Passed. 79 live queries, 285 snapshot and live pairs, 20 exports with 521,137 verified packets |
| Response p95 | 32.28 ms for the snapshot, 15.66 ms to live and 16.77 ms for the export |
| Loss | Zero kernel, device, archive and write failures. Peak pending 42,405 frames |
| Timing | 57.54 s through input and interactions and 4.67 s for shutdown including 4.51 s of final sync |
| Standalone HDD export load | Failed. The 100 synced files took 182.03 s against 10 s |

The drive averaged 120.55 MB/s written and 0.24 MB/s read across all workloads through capture sync. The archive alone used 6,869,334,014 bytes. A separate diagnostic timed the export steps on the same drive. That run took 65.68 s. The file sync calls accounted for 65.60 s. The other stages took 76 ms combined. The whole device was busy during the 69.71 s command, including the build. Its counters include other jobs. The measurement describes the diagnostic only. It cannot establish how much of the original 182.03 s was spent in file sync. Keep the deadline, every sync and both independent gates.

The instrumented capture measured each final sync call. It lost 1,344,859 frames to the full queue and completed only 11 of 20 exports. Libpcap reported no drops. About 621 MiB remained dirty or in writeback at close. Final sync took 6.16 s, including 1.50 s on exported files, 4.21 s on archive files and 0.44 s on directories. Through sync the drive averaged 108.82 MB/s written across all workloads, below the 114.49 MB/s needed for the complete archive alone. An instrumented failure does not replace the unmodified measurement.

At `fa565dc` all 100 synced exports of 1,000 frames completed in 1.95 s on the shared HDD. The capture with 20 exports verified all six million inputs and the 530,780 exported packets. It missed 100,000 frames/s by 0.518 s. The [longer capture trials and disk counters](../indexed-load/plan.md#timed-export-with-sealed-indexes-at-fa565dc) still show losses.

## Keep export confirmations visible inside mutation workers

The bounded run against `bcbe55f` stopped while collecting coverage. The stage and worker each use a private temporary directory. This put the first pending filename beyond column 140. A diagnostic run recorded only the initial `tcpview-export-1798575` before the screen ended. The production command writes to the current directory and displays the basename. Only tests set a custom export directory.

- [x] Reproduce the missing filename in a nested worker and add a deep-path test with directory identity checks.
- [x] Keep the file in the original fixture by using a short Linux path to the same directory. Keep its handle live through confirmation, refusal, shutdown, file checks and cleanup.
- [x] Preserve the fixed terminal size, complete selection and filename, the original deadline and refusal checks. Run the real nested coverage command and the bounded mutation gate.

| Coverage | Scenario |
| --- | --- |
| Unit | Bound visible feedback with a full timestamp and packet count. |
| Integration | Use the real PTY and open the resulting capture in the original directory. |
| Positive | Keep the same destination and confirm exactly one file. |
| Negative | Require the second key to be refused and reject truncated or stale confirmations. |
| Stress | Exercise nested private workers and 2,048 queued redraws. |
| Chaos | Interrupt an export reply before its cursor marker and recover. |
| Load | Measure all 20 requests with their original deadline. |
| Mutation | Reintroduce a long directory and check that it fails. Run changed-code coverage under the original limits. |

Unit, integration, positive, negative, stress, chaos and load checks passed in ten nested race runs. Both short and deep paths resolve to the original directory. Twenty requests per trial completed with worst feedback p95 of 5.8 ms. Tests also covered 2,048 stale replies per export and recovery after an interrupted terminal reply. The new explicit mutation restoring the long path was caught. The real nested coverage pass completed under the 4 GiB no-swap limit and all three selected mutations across the startup and terminal changes were killed. The concurrent live index and sustained capture with synced HDD exports remain separate open checks.
