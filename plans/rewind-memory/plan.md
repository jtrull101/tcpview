# Keep large rewind windows usable during export

Preserve the exact original PCAPNG, responsive feedback, current selection and archive limits while moving between complete ten-second HDD windows. The [filter workload](../rewind-filter/plan.md#adjacent-windows-during-export) exposed this case at `3e5d8af`.

- [x] Reproduce the failure using 30 seconds of indexed TCP data, 1 KiB payloads and an outstanding export. Inspect the old selection, the display cache and the new result separately.
- [x] Test ownership across delayed navigation, reverse direction, filter changes, failed reads and shutdown. Require the old export to remain byte-exact.
- [x] Release obsolete data at a safe point. Measure heap use during the second move, identify remaining pressure and verify with default Go runtime settings under the 4 GiB limit without swap.
- [ ] Recheck UI latency, export, read-only browsing, throughput, full replay, mutation, race and cross-compilation.
- [ ] Verify native CI and the full PR mutation gate.

| Coverage | Scenario |
| --- | --- |
| Unit | Change a loaded window and check cache, preview, pending selection and request identity |
| Integration | Use the actual pipeline, indexed HDD segments, independent PCAPNG reader and terminal |
| Positive | Newest to oldest across two complete moves and back again with exact time bounds and bytes |
| Negative | Obsolete delivery, missing history and export attempts during preview |
| Stress | Three consecutive million-frame windows and a delayed export under a 4 GiB limit |
| Chaos | Hold an export, move into another window, release the write and verify recovery through the shared fixture |
| Load | Measure repeated transitions, offline filtering and HDD acceptance with 100,000 frames/s and 100 ms p95 |
| Mutation | Inject retained-cache and stale-selection faults and run changed-line mutation within the bounded scope |

## Decisions and open checks

Make no change to the selected time bounds, payload, queue capacity or export completeness. The UI must still serve a redraw of its current selection without going to disk. The first response to a move can be a labeled preview. Verify the complete selection separately. Do not count a preview as a completed history read.

The initial diagnostic used forced collections only to measure live memory in an 8 GiB scope. Repeating the same workload with normal runtime settings under 4 GiB failed in the kernel with 4,170,676 KiB resident anonymous memory. The test fixture and pending write lived in a private temporary directory on the rotational drive.

## Heap and queue evidence

The cache tests first failed for JSONL and binary with and without a pipeline. Both interrupted export cases kept a reference to the previous selection through the display cache. Dropping the old cache let a simple four-move test pass, with up to 4,196,388,864 anonymous bytes sampled at a memory limit event. The same code with the live archive writer blocked failed during the second move. Linux killed the process in its own no-swap scope at 4,173,280 KiB anonymous resident memory. The backlog held 124,506 independent packet buffers.

Joining all nonempty segment results once reduced allocation for the first move from 2,110,987,272 to 1,649,432,160 bytes. A small test on 17 tied one-frame segments reproduced growth to 21 slots in both formats before the change. A single reservation used 17 on this host. The optimized multi-segment path still exhausted memory with a full queue. Go collected at 2,882 MiB and kept 2,862 MiB live. The next collection could come after the memory ceiling.

Leave unchanged the single-segment payload, corruption handling and stable timestamp ordering. Drop the cache when a different window is requested, without mutating any fields visible to the exporter. Request collection before the next active background decode when the discarded window had at least 524,288 records. At 1 KiB each this corresponds to 512 MiB of payload alone. A canceled request keeps cleanup pending until delivery. The application does not change Go's process memory limit or collection interval.

| Full queue experiment | Highest anonymous bytes sampled on a limit event | Result |
| --- | ---: | --- |
| Retire old view and request collection on every load | 3,511,361,536 | Passed |
| Also join segments once | 3,320,692,736 | Passed |
| Join once and reclaim only after a large selection | 3,319,803,904 | Passed |

The last run used the production change and an instrumented test. Its four requested collections each took 11 to 14 ms of wall time on the reader. The first load and 100 canceled moves ran without requesting collection. These samples include anonymous memory observed when Linux reclaimed pages, so they do not estimate a minimum RAM requirement. The 4 GiB scope includes file cache, reached the ceiling and completed with zero out-of-memory events and zero swap.

## Regression checks

Six initial ownership cases retained an obsolete cache. The reclamation tests then failed when replacing a half-million rows or more and on the active read after a canceled command. The Makefile test rejected a missing target. After the target was added, Go reported success without the test present, and the required pass check correctly failed.

`make performance-rewind-memory REQUIRE_ROTATIONAL=true` records a preloaded selection and four moves over three adjacent one-million-frame windows. It uses the live TCP decoder and exact summaries. The boundary between each pair of windows falls halfway between two frames. Each run checked every timestamp and payload in the five displays and the first and last summary in each window. All 124,507 additional frames reached the archive and an independent PCAPNG reader replayed the complete original export. The queue peak was 124,506 frames and 134,217,468 payload bytes on all three runs. The 4 GiB scopes excluded swap.

| Run | Longest key through model view | Full range read and update | Completed |
| --- | ---: | ---: | ---: |
| 1 | 0.38 ms | 3.64–9.13 s | 64.38 s |
| 2 | 0.29 ms | 3.39–8.61 s | 64.59 s |
| 3 | 0.65 ms | 3.85–8.57 s | 65.88 s |

The memory and recovery scenario holds writer dispatch and simulates an archive stall. It measures model feedback and separately checks each complete read. Terminal timing, sustained throughput and real SSH delivery require separate checks.

The bounded comparison to `3e5d8af` killed all six selected production mutations, with 1,479 outside this diff. The source overlays also caught retaining the old cache, erasing an exported frame, missing or repeating cleanup and growing the result for every segment. Two Makefile faults removed the memory limit or the required medium. Both were rejected. Ten focused race runs passed for the UI and storage.

## Cold file regression check

- [x] Run both three-million-frame detail tests after requesting file-cache eviction. Check p95 against the original 100 ms limit with all record comparisons enabled.
- [x] Separate storage latency, verification and model rendering under contention. Check for repeated reads, avoid stale data and preserve verification of both packet and shared headers.
- [x] Repeat the full regression workload once the cause is understood. Keep failed observations in the record.

After the host restarted, under competing disk activity on the same WDC disk, the PCAPNG trial took 88.041 ms p95 and 112.627 ms maximum. Classic PCAP failed at 100.048 ms p95 and 100.509 ms maximum. Before the restart, the same workload had taken 9.750 and 9.486 ms p95 respectively. This test loads indexed data in the offline browser and does not call the archive rewind path.

An instrumented repeat measured each packet read, file identity check, digest verification and rendered view. On classic PCAP the slowest request spent 247.485 of 247.644 ms in one `ReadAt` for 1,094 bytes. The process fetched one 4 KiB page from storage. Rechecking the packet and global header took 0.018 ms. The second-slowest read took 99.752 ms, with 269 device writes completed during the selection. The earlier failed request had no syscall tracing, so the breakdown describes the instrumented repeat only.

The diagnostic p95 values were 40.026 ms for PCAPNG and 99.943 ms for PCAP. The process read 4 to 16 KiB of disk data per selection across both formats. Keep the original completion test. A slow disk needs separate interaction coverage so that cancel and exit can remain responsive while the requested data is unavailable.

## Indexed load under the race detector

`make check` on the first full Linux run after restart failed in `TestIndexLiveLoad`. All 65,536 packets were present, but the 64 concurrent write and read batches took 11.149 s against a 10 s deadline. The static build, offline action tests, retention, both cross-builds and security checks had passed before this failure.

- [x] Profile allocation and timing in the indexed lookup and in parallel package execution. Compare the previous version and isolate any avoidable work.
- [x] Preserve 64 rotations, 1 KiB payloads, all record and recovery checks, full test concurrency and the existing deadline.
- [x] Verify `make check` and ten consecutive high-concurrency race suites.

At 32 workers, two comparisons with the full storage suite took 3.476 and 2.920 seconds on the joined-window version and 3.306 and 3.022 seconds with the previous reader. Only the previous reader failed the two new segment-capacity checks. An instrumented full race run took 4.385 seconds at 16 workers and 7.764 seconds at 32. The slower trial spent 3.779 seconds waiting for reads. The longest read took 1.149 seconds. One isolated run took 0.864 seconds. These results show sensitivity to concurrent work and do not isolate a regression in joining segments.

Profiling the storage race suite showed 3,563 MiB of cumulative allocations. Linux directory notification reads allocated 529 MiB. Concurrent ring readers copied 8,046 snapshots, allocating 746 MiB. The archive age query fixture performed 100,000 single writes and accounted for 1,197 MiB including its directory scans. The handling of live readers and notification buffers needs a separate check.

### Local coverage at the rewind change

| Coverage | Result |
| --- | --- |
| Unit | Passed both reader formats, request cancellation and snapshot ownership |
| Integration | Passed static Linux CLI, read-only mounts, decoder summaries and independent PCAPNG replay. Interrupted large PCAPNG export still needs a full run |
| Positive | Passed four completed moves across three windows with exact bounds |
| Negative | Passed delayed and canceled requests, absent segments and rejected partial exports |
| Stress | Passed three no-swap 4 GiB trials and 32 simultaneous navigation sessions |
| Chaos | Passed held export and live backlog followed by complete drain and original export |
| Load | Failed the cold PCAP and indexed race limits above. All 64 model p95 checks were below 41.63 ms. Both TCP retention tests exceeded 104,900/s without loss |
| Mutation | Passed all six selected mutations and seven explicit faults. Combined gate awaits the approved option tracker change |

`make docs` passed with the existing Material support warning. Static analysis, secrets and dependency checks passed with 11 module advisories outside the call graph. Both Windows test profiles built and scoped macOS amd64 and arm64 vet and builds passed. The failed `make check` stopped before coverage and the ten full race runs. This is an intermediate result.

## HDD regression checks on 4a67329

Both cold detail checks passed with all three million indexed records per file. The earlier misses under disk contention remain relevant. A cache eviction request affects only the test file.

| Measurement | PCAP | PCAPNG |
| --- | ---: | ---: |
| Full packet detail p95 | 23.35 ms | 12.33 ms |
| Longest packet detail | 26.60 ms | 19.67 ms |
| Slowest of ten terminal actions at p95 | 50.54 ms | 66.66 ms |
| Mixed TCP and UDP terminal, slowest p95 | 66.65 ms | 50.54 ms |
| Reset clock or missing timestamps, slowest p95 | 66.64 ms | 50.65 ms |

The 4 GiB rewind trial drained 124,507 live frames and reached 124,506 pending frames and 134,217,468 payload bytes. Loading each full million-frame window took 5.38 to 12.78 seconds. Each key through model feedback took under 0.13 ms. The slowest terminal filter p95 was 33.89 ms. The separate rewind export test replayed all one million packets. See the [ten full race runs](../indexed-load/plan.md#concurrent-verification-on-4a67329) and the [independent live export failure](../live-export-response/plan.md#writer-and-export-contention-at-4a67329).
