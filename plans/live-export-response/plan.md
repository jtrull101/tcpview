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
