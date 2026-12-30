# Stabilize indexed lookup under contention

The [first race run after restart](../rewind-memory/plan.md#indexed-load-under-the-race-detector) failed after 11.149 s. The test writes 64 batches of 1,024 1 KiB packets, with concurrent reads from frozen snapshots. Keep the original ten-second limit and all live and historical retention assertions. Compare the entire package and full suite, as the isolated test is already fast.

- [x] Reproduce the failure and compare the previous reader against the joined-window reader.
- [x] Profile the 32-worker suite. Check both allocation and CPU costs.
- [x] Remove per-check notification buffer allocations without caching file sizes or directory identities across invalidations.
- [x] Test detachment and order across ring wraparound and eliminate per-packet snapshot copying overhead.
- [x] Replace both fixed delays. Drive concurrent readers from write progress and check actual observation counts and rotation.
- [x] Check the full race and coverage workloads, all deadlines, bounded mutations and ten repeated runs.

| Coverage | Planned verification |
| --- | --- |
| Unit | Unchanged, invalidated and closed watches, empty, wrapped and partial ring copies |
| Integration | Linux inotify, directory changes, mixed archive formats and real rotation |
| Positive | Preserve capture order, storage independence and fresh metadata |
| Negative | Empty ring, closed watch, listing failure, reused names and expired segment |
| Stress | Eight writers, four readers, a wrapped 500-frame ring and 1,024 segments |
| Chaos | Inject a missing or failed watch, recover and verify the correct inventory |
| Load | Profile the full 65,536-frame workload and retain its 10 s budget, the 100,000-frame age fixture and the 20,000 individual writes |
| Mutation | Change event handling and both copy boundaries, compare the diff with Gremlins in a bounded scope |

## Evidence and decisions

The first full storage profile counted 8,046 snapshots across the four readers. Per-reader counts ranged from 1,987 to 2,029. Snapshot allocations accounted for 746 MiB and directory change checks for 529 MiB out of 3,563 MiB total. The test must exercise at least as many snapshots in a predictable sequence. Keep the deadline independent of scheduling variation. A working copy used only for timing found 7.764 seconds in the 32-worker full suite, including 3.779 seconds waiting for reads. A single read took 1.149 seconds.

## Cross-package pressure

The first change to buffer reuse and event-driven reads passed the original indexed test in 5.776 and 8.891 seconds at 16 and 32 workers. A diagnostic overlay used production-sized batches to create the same 100,000-record history in a different test. It preserved the query and added a complete acknowledgment check. The indexed test then took 4.217 and 8.040 seconds, but the full 32-worker race suite failed `TestRewindRefreshLoad` at 128.811 ms p95. These observations do not isolate a reliable benefit from changing how the other test builds its fixture. Keep the per-record writes.

- [x] Profile the 100-step 50,000-row navigation workload. Preserve the tick, key, full view, 100 ms limit and native terminal checks.
- [x] Check narrow and wide rows, color and Unicode, clipping, new arrivals, canceled reads and selection parity. Measure both isolated and 32-way navigation.
- [x] Verify the same mixed workload under full repository concurrency after addressing the measured source of pressure.

The first new 32-worker check on the full suite failed at 102.980 ms navigation p95 after the isolated stress workload passed. Three full-suite traces ranged from 17.072 to 75.668 ms p95. One key spent 46 ms waiting for garbage collection. Other slow steps remained runnable or running across the tick, key and view. A race allocation profile of the UI package attributed 939.57 MiB out of 3,008.57 MiB to ring creation. Draining an interface creates a fresh ring even if that view will never receive another packet.

- [x] Reserve capacity on first insertion under the existing lock. Validate empty lookups, concurrent first writers and wraparound. Compare all UI workloads and the first frame on live capture.
- [x] Keep the full 100,000-frame export and all 100 file syncs. The bounded coverage run took 75.68 seconds against a 10-second budget during competing disk writes. An isolated run took 59.72 s. A timed diagnostic spent 21.203 s of 21.278 s in the sync calls alone. Verify disk conditions independently of the CPU tests.

Allocating rings on first use reduced the profiled UI package from 3,008.57 to 2,163.92 MiB. The new 32-worker race run passed navigation and missed the JSONL retention limit at 10.518 s, with all other packages passing. In isolation the same 32 batches of 512 frames took 2.45 s with race instrumentation. Of 105 MiB allocated, 63.65 MiB came from slice growth for decoded bytes and JSON string decoding. The full test still needs to commit and reread all packet bytes.

- [x] Measure JSONL payload decoding against the standard library. Check byte-for-byte compatibility, fallback on custom input and malformed records and the original committed retention deadline before adopting any change.

## Measurements on Linux

Two fixed delays in the test suite triggered the new lint rule. Backdate the rotation start under test control. Each of eight writers now signals one of four readers after each add. With one queued notification per reader the test checks all 16,000 snapshots and keeps the original one-minute deadline. Ring snapshots copy at most two spans under the read lock. The Linux directory watcher reuses one page per writer under its existing mutex. Three race-instrumented notification benchmarks fell from one 4 KiB allocation per call to zero. The regular build stayed at zero.

A race profile of 32 concurrent terminals showed 329.81 MiB allocated during snapshot rendering. The fixed-width path avoids measuring already formatted full pages twice. It falls back to Bubbles for clipping, partial pages and nontrivial cell widths. Across 192 comparisons with the viewport renderer, selection, padding and text matched. In isolated stress runs the highest terminal p95 fell from 37.446 to 9.993 ms. Allocations during rendering fell to 48.14 MiB.

A test of full JSONL re-encoding took 2.58 s in the isolated retention workload. Comparing all metadata took 1.69 s. Checking the writer's suffix alone took 1.55 s. Decode the metadata with the standard library, require the writer's exact scalar suffix and a single final brace, then decode the unescaped Base64. A literal CR or LF cannot be accepted even though the Base64 decoder tolerates it. Any exception gets a fresh standard JSON decode of the entire input. This also preserves support for older and user-edited files.

The following medians compare three runs of `make benchmark-json-reader` against the original decoder on the same 512-packet batches. The order was reversed in the second pair. Timings include allocations for the decoded packet slice and payloads.

| Payload | Original | Revised | Original with race detector | Revised with race detector |
| --- | ---: | ---: | ---: | ---: |
| 64 B | 2.11 ms | 1.85 ms | 32.85 ms | 35.57 ms |
| 1 KiB | 3.84 ms | 2.86 ms | 85.62 ms | 49.80 ms |
| 8 KiB | 14.48 ms | 8.15 ms | 470.69 ms | 195.97 ms |

Small records keep the original decoding path. At 1 KiB ordinary allocations increased from 836,620 to 838,788 bytes per batch. The benefit is reduced parsing work. No archive bytes or retention settings change. A 30-second differential fuzz run checked 2,579,017 inputs. Corrupting the first and last selected payloads under concurrent indexed JSONL reads produced exactly two reported losses. Restoration recovered every packet.

With less disk activity the original 100-export test took 3.88 s. During another concurrent coverage run, disk traffic returned and exports took 11.908 s. The source and recipe fault tests passed. Coverage stopped before Gremlins began injecting changes. Both failures count against verification. Keep the two-package limit and all deadlines.

## Snapshot ownership

The fuzzer registration check correctly rejected the new target until the success fixtures included it. An injected missing target now also fails. The next default race suite passed JSONL retention and failed `TestIndexLiveLoad` at 10.55 s. A sample taken outside the tests showed other programs using at least 6.4 cores on this 16-logical-CPU machine. No unrelated workloads were stopped.

Three paired isolated trials tested reading a whole indexed section and encoding into the buffered writer. The combined change took 100.15 ms against 97.81 ms for the existing implementation at the median, and 909.08 ms versus 846.05 ms under race instrumentation. Neither prototype was kept.

A trial with one reusable snapshot per reader performed the same 16,000 snapshots without repeatedly allocating arrays of 500 packets. The 65,536-frame index test took 8.353 s at 16 workers and 8.785 s at 32. Preserve the independently owned snapshot API. Only reuse an exact-length destination if its owner has no other use for the old contents. Transfer ownership on export and drop the live reference on rewind and source changes.

- [x] Test full and partial ring replacement, storage detachment, filtering, held export and return from history.
- [x] Verify 16,000 concurrent reads, the 32-worker suite, RAM bounds and both capture profiles without reducing the workload.

Tests at 16 and 32 workers checked reuse on wraparound, a length change, a filter, rewind and a pending export. An export launched before both visible packets changed still reopened with the original frames. Two one-million-frame TCP trials retained all packets at 104,966 and 104,977 frames/s. Model response p95 measured 7.95 and 6.51 ms. These runs do not establish disk throughput or terminal latency.

The default `make check` passed at 97.9% aggregate coverage. The first 32-worker race run passed all eight packages. The second failed the live index test after 10.133 s. A separate 11.4-second sample at that point measured at least 11.88 logical CPUs in use outside the test suite on a 16-thread host. Further comparison is needed to separate scheduling delay from work in the reader and writer. Preserve the original ten-second limit and run all eight packages together.

## Local checks against f9e5384

| Coverage | Evidence | Result |
| --- | --- | --- |
| Unit | Empty and wrapped rings, unchanged and invalidated watches, packet decoding and viewport parity | Passed |
| Integration | Real file rotation, inotify and reopening an export with two pending rows | Passed |
| Positive | Live and filtered pages, stable export bytes and round trips | Passed |
| Negative | Missing watch, malformed lines, invalid padding, nested fields and duplicate keys | Passed |
| Stress | 16,000 snapshots during 16,000 writes, 32 concurrent terminals with 50,000 rows each | Passed |
| Chaos | Corrupt two indexed payloads, restore both and recover the entire window | Passed |
| Load | 100 durable exports passed bounded coverage. The 32-worker live index series missed its ten-second deadline on run two | Failed |
| Mutation | Both fault suites passed. Gremlins killed 26 of 26 on changed lines under a 4 GiB limit with swap disabled | Passed |

The combined check against the remote base, ten consecutive runs, long rotating disk tests and native CI remain open. Keep this feature blocked until the concurrent load check passes.

## Rewind under load on d312628

Two temporary builds tried reserving space for partly matched record groups and sharing a short result across segments. The shared build reduced sampled allocations on 65,536 frames from 158.56 to 123.32 MiB, but two 32-worker diagnostic runs took 7.95 and 9.87 seconds compared to 5.57 and 9.62 seconds with the current reader. The extra logic did not establish a speedup. Leave both out.

The next unmodified race suite passed the index check in 9.154 seconds. It failed the 100-step rewind workload at 119.133 ms p95. Over the 25.2 s suite, tests used an average 5.59 CPU cores, other work 4.30 and the Linux CPU pressure counter reported runnable work waiting 32.4% of the time.

- [x] Measure live model copies, fixed-page rendering, cursor updates and complete views. Compare allocation, isolated time and 32-way stress.
- [x] Preserve cursor semantics, cancellation, filters, focus and responsive updates across live, history and offline views.
- [x] Prove copy ownership during partial failure and recovery. Retain the full tests, all-workload concurrency and timing budgets.
- [x] Run bounded mutation, `make check` and ten consecutive uncached 32-worker suites.

| Coverage | Verification |
| --- | --- |
| Unit | Table and editor state across value copies and updates |
| Integration | Complete Bubble Tea updates with arrival, selection, filtering, rewind and inspection |
| Positive | Preserve navigation and all rendered text |
| Negative | Invalid edits, no rows, oversized cursor changes and resize |
| Stress | 32 terminals with 50,000 packets and 100 timed interactions each |
| Chaos | Interleave arrivals, failures and corrected input without losing the selected page |
| Load | Include tick, key, full view and all ingestion checks within their original budgets |
| Mutation | Restore measured overhead and break ownership or rendering to verify test detection |

Before the fix the event-size test measured a 13,688-byte model. The table and filter editor accounted for 7,392 and 5,328 bytes. A new width also changed cached text in the previous rewind model. Keep both Bubbles values behind pointers, detach before in-place changes and retain the new value returned by each message update. Detach cached cells only when width changes. The first version failed the height-only check by discarding useful rows. Preserve its existing requirement to extend the cache on a height change.

| Linux measurement | Before | After |
| --- | ---: | ---: |
| Model size, bytes | 13,688 | 1,176 |
| Race build, bytes per capture tick | 14,608 | 1,552 |
| Race build, bytes per tick, down key and complete view | 46,753 | 28,848 |
| Ordinary build, bytes per tick, down key and complete view | 46,398 | 28,467 |

A temporary benchmark measured each operation 500 times over a prepared 50,000-row selection. A separate race run at 140 × 40 exercised 32 terminals and 3,200 complete interactions. The worst p95 was 5.97 ms. The focused race checks held the old cursor, rows and input while moving through offline, live and historical views. The fault scenario rejected an invalid filter during an arrival and recovered on both apply and cancel. All eight explicit faults and two changed-line Gremlins mutations were caught with a 4 GiB ceiling and no swap.

The full race series measured CPU consumption across each complete command using host CPU counters and child user and system time. Other CPU usage includes all work outside the command. Pressure is the fraction of time the kernel reported runnable work waiting for CPU. These are not per-key CPU readings.

| Run | Test cores | Other cores | CPU pressure | Indexed, s | Rewind p95, ms | Result |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| 1 | 4.71 | 8.31 | 46.0% | 9.997 | 44.02 | Passed |
| 2 | 4.61 | 9.47 | 53.8% | 10.616 | 34.67 | Failed on indexed read and write time |

Keep the failed series visible and the original 32 workers. This host has 16 logical CPUs. No external workload was altered.

Three paired `make benchmark-rewind` trials used the original production files from `d312628` in a temporary overlay. Test order was reversed in the middle pair. The navigation benchmark moves through the full selection and draws each view. It now allocates one extra object for the new table value per key, while using fewer bytes overall.

| Median | Original | Revised | Original with race detector | Revised with race detector |
| --- | ---: | ---: | ---: | ---: |
| Refresh | 4.164 µs | 0.754 µs | 20.887 µs | 3.952 µs |
| Navigate and render | 29.054 µs | 25.282 µs | 197.401 µs | 191.438 µs |
| Bytes per navigation | 33,984 | 29,208 | 34,536 | 29,759 |

The static Linux build, offline and summary checks, private read-only mounts, SSH replay and three interruption cases, pipeline, shutdown, export and isolated libpcap checks passed. Windows amd64 built the executable and eight test binaries with and without the performance tag. Darwin amd64 and arm64 compiled the three portable storage, filter and export test binaries. These cross-builds do not exercise native execution.

All eight three-million-frame offline cases passed 64 key-to-view checks. The highest p95 was 94.257 ms for the PCAPNG five-field filter. Synthetic TCP retained every packet in both one-million-frame runs. With fixed and high-entropy input, rates including drain were 104,958 and 104,971 frames/s and p95 measured 4.181 and 3.510 ms. With 50,001 and 125,001 pending records during a writer stall, preview p95 measured 1.158 and 4.431 ms. The independent 32-terminal check passed again at 3.371 ms worst p95.

The complete uncached `make check` at 32 workers and the strict guide build passed. Aggregate coverage was 97.9%. The Windows-only Npcap integration check cannot run on Linux. The earlier interrupted flake check still needs ten consecutive passes.

## Concurrent verification on 4a67329

The same 32-worker suite ran ten times without cached results. Each run passed all eight packages with 2,428 passing tests and subtests. The Windows-only Npcap diagnostic requires native CI. The host's other work consumed 0.64 to 3.36 logical cores on average during these runs. No priorities, worker counts or timing budgets changed.

| Run | Other cores | Indexed writes and reads, s | JSONL retention, s | Rewind p95, ms |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 2.59 | 8.339 | 6.31 | 28.80 |
| 2 | 1.63 | 8.018 | 6.31 | 34.69 |
| 3 | 3.36 | 8.327 | 7.20 | 24.41 |
| 4 | 2.04 | 8.361 | 5.43 | 54.83 |
| 5 | 2.82 | 7.555 | 4.65 | 26.14 |
| 6 | 3.23 | 8.739 | 5.10 | 34.24 |
| 7 | 0.98 | 7.588 | 7.28 | 31.11 |
| 8 | 1.70 | 7.781 | 7.38 | 43.20 |
| 9 | 1.13 | 7.871 | 5.95 | 19.65 |
| 10 | 0.64 | 7.360 | 5.20 | 13.73 |

All indexed load checks passed, including 16,000 snapshots per run. The earlier misses remain evidence of CPU contention. The [combined audit](../quality-audit/plan.md#combined-audit-at-4a67329) covers mutation, fuzzing and repository checks. [Concurrent export](../live-export-response/plan.md#writer-and-export-contention-at-4a67329) has a separate disk throughput gate.

## Index pressure during export qualification

With the first export feedback changes on top of `4a67329`, a full `make check` measured 10.00348833 seconds for 65,536 indexed writes and reads. Preserve the ten-second limit, 64 overlapping batches, full storage workload and concurrent race suite.

- [x] Compare isolated and concurrent race profiles. The isolated runs took 1.164, 0.957 and 0.980 seconds. The 32-worker storage suite took 4.401 seconds for the index. The isolated race profile spent 38.51% of CPU samples in range tracking. The concurrent allocation profile attributed 73.40 MiB of 138.15 MiB on the reader path to binary record storage.
- [x] Measure how many byte copies can be removed while preserving independent retained data, checksums and partial-read behavior.
- [ ] Verify corruption, interrupted reads and recovery, rotation, capacity, ownership, full load and mutation against the same criteria.

### Reading binary records in blocks

Six isolated race runs per build in forward and reverse order measured median index times of 1.199 s for the existing decoder, 0.986 s with direct block reads, 1.087 s with direct encoding in spare writer space and 0.966 s with both. Keep the writer unchanged. The extra gain came to 20 ms in isolation and a borrowed write buffer would have to survive rotation.

| Full 32-worker run | Reader | Other cores | Indexed, s | Result |
| ---: | --- | ---: | ---: | --- |
| 1 | Existing | 5.51 | 7.923 | Passed |
| 2 | Block | 4.61 | 8.046 | Passed |
| 3 | Block | 4.17 | 8.661 | Passed |
| 4 | Existing | 5.10 | 10.391 | Failed |

The full suites varied with contention. Keep the original ten-second limit. Exercise the read change with the existing 64 KiB record block, retaining bytes that match a window and reusing only unclaimed space. Carry the underlying error until any data returned alongside it is consumed.

| Coverage | Scenario |
| --- | --- |
| Unit | Exact header and body fits, split records, buffer ownership |
| Integration | Reopen live indexed and historical windows across rotation |
| Positive | Exact timestamps, summaries and frame bytes through short reads |
| Negative | Checksum faults, short frames, stalled streams and errors with buffered data |
| Stress | Sixteen MiB limit, single-byte reads, 16,000 concurrent snapshots |
| Chaos | Inject read faults, prove bounded failure and recover the full selection |
| Load | 65,536 indexed writes and reads with 32 workers, full HDD replay and PTY feedback |
| Mutation | Alter block reuse, error propagation and range checks, then run bounded mutation |

At `174a7c4` all four split and exact body fixtures failed with a short buffer. A discarded 65,537-byte body also backed the next small record. The revised reader passed ten focused race runs including live indexing, boundary cases, chaos recovery, HDD checks and oversized records. The first bounded mutation run killed 25 of 26. An extra read after an exact delivery survived. A regression test then caught that exact mutation on both header and body input and passed on the corrected reader. Repeat the full mutation gate, ten concurrent suites and HDD acceptance after integrating the new dependency versions from main.

## Reducing packet copies during live indexing

At `0ca9be4`, the first 32-worker race suite exceeded the ten-second limit at 10.488 s. The separate backlog and real export checks passed. Keep all packages, 64 concurrent write and snapshot pairs, file checks and the original time and retention limits.

- [x] Measure actual reads and writes. An isolated race profile took 0.729 s. Range tracking accounted for 37.29% of samples. Reader allocations included 67 MiB of record storage and 48 MiB in slice growth. A full timing build spent 2.49 s writing, 3.33 s in overlapping reads, 1.23 s waiting for previous reads and 67 ms taking snapshots.
- [x] Compare avoiding the temporary binary payload copy with bounded capacity for overlaps at the edges of complete groups. Six runs per case gave 878 ms for the control, 848 ms for the split copy, 914 ms for the reserved edge space and 947 ms for both. Keep the existing writer and reader.
- [x] Select a measured improvement, test failure handling and verify the full suite under contention.
- [ ] Run mutation, replay and full HDD acceptance.

| Coverage | Scenario |
| --- | --- |
| Unit | Check scratch space, record size, group boundaries and checksum |
| Integration | Reopen indexed and rotated archives with a real reader |
| Positive | Recover the original metadata, timestamp, length and payload in capture order |
| Negative | Validate oversized input, malformed checksums and partial writes |
| Stress | Cross buffer, grouping and rotation boundaries, including clock jumps |
| Chaos | Interrupt a write or read, report incomplete data, then reopen a healthy selection |
| Load | Compare the indexed load, binary encoder and actual Linux HDD workload |
| Mutation | Damage size accounting, ownership, bounds and checksums, then run the full bounded comparison |

## Reducing allocation pressure in concurrent capture loads

On `0ca9be4` the store race profile attributed about 0.70 GiB to metadata lookups. A separate Windows lint run rejected the existing segment lock import and the placement of the Unix close reservation helper. Decide the allowed OS adapters before changing the architecture policy.

The capture and UI race profiles together attributed 582 MiB of cumulative allocation to offline index growth. Classic PCAP grows from an empty slice even when the global header and file size provide a lower bound on the number of frames.

- [x] Compare first-record prediction, sampling, the existing 128-byte PCAPNG estimate and a conservative count from the snapshot limit. Avoid guessing from a small sample or trusting an unbounded file length. With an exact snapshot limit on 32,770 frames of 1 KiB, reserving at most one block reduced race-enabled allocation from 74.2 to 33.3 MB per file and median elapsed time from 478 to 296 ms in four samples.
- [x] Reproduce unnecessary growth with real classic PCAP input. Keep indexing every frame and verifying each read against the original file.
- [x] Use the decoder's maximum record size for an unspecified or oversized snapshot length. Verify short, variable and malformed inputs and rollover before running the combined gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Bound initial capacity for short and sparse files, unknown lengths and partial records |
| Integration | Open real PCAP files, verify payloads and timestamps and close each source |
| Positive | Full and varying frame sizes, both byte orders, both resolutions |
| Negative | Reject truncated, over-limit and invalid inputs without publishing a partial index |
| Stress | Cross the 32,768-record boundary and bound speculative allocation |
| Chaos | Change the file before export, restore it and verify a complete selection |
| Load | Profile indexing, repeat real read and rotation workloads, then validate the three-million-frame browser |
| Mutation | Change file and header arithmetic, snapshot bounds and first-block capacity under the bounded gate |

At `0ca9be4` the new checks found 301 slots for 257 frames in all four PCAP byte-order and resolution combinations, and 39,484 slots retained in a 32,768-frame block. With a full block reserved only when warranted by the input, the checks passed. Smaller frames can still require growth. No packet is accepted on the basis of the estimate.

Unit, integration, positive, negative, stress and chaos scenarios passed in ten focused race runs. An instrumented full race run reduced cumulative allocations attributed to offline index growth in capture and UI from 582 to 447 MiB. The live archive test took 8.437 s. All six selected Gremlins mutations and four explicit capacity changes were caught under 4 GiB without swap. The uncached `make check` passed at 97.9% aggregate, as did strict docs, read-only browsing, summaries and export. The full browser load, full mutation comparison, ten concurrent suites and live HDD checks remain open.

## Immutable offline selections under memory pressure

At `91edaba` the uncached eight-case browser run used local rotational storage, 4 GiB without swap and 3,000,000 packets per case. Seven cases passed. Classic PCAP missed the unchanged 100 ms limit on two filters matching every frame. The 95th percentiles were 1,098.52 ms and 1,385.72 ms. The other 62 measurements stayed at or below 50.99 ms. Keep each input, every filter pass and every deadline.

- [x] Reproduce allocating a second full set of row numbers for complete matches and retaining unused capacity for an empty result. Each active full-match filter allocated about 24.2 MB at three million rows.
- [x] Compare alternatives that evaluate every row and preserve previous selections. Verify sparse, dense, empty, contiguous, complete and cross-partition results.
- [x] Retain the original row order and independence of live and offline exports. Exercise flow totals and reset.
- [x] Test under race detection, with bounded mutation, full offline browsing and repository checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Partition matches over empty and uneven ranges, visit each input exactly once and preserve file order |
| Integration | Read a real indexed capture and export a selection while filtering |
| Positive | Full, sparse and dense filters, flow direction, parent and cursor restoration |
| Negative | Empty result and stale prior rows must never expose another frame |
| Stress | Four workers, uneven ranges, gaps around partition boundaries and independent simultaneous queries |
| Chaos | Interrupt pending export, change the selection, then reopen and export after repair |
| Load | Compare allocations and elapsed time, then run all eight three-million-frame workloads |
| Mutation | Damage borrowing, private storage, compaction and row order. Retain both 100% thresholds |

The instrumented control did not reproduce the original delay. Its slowest filter measured 38.03 ms p95, with no memory stall during the timed keys. A prototype reduced allocations for full matches to 0.20 and 0.22 MB. It observed 46.28 ms p95 on the longer filter and 10.36 ms on the shorter one. Host activity varied. Neither comparison isolates a cause for the two original delays.

The first production assertions reproduced four failures at `91edaba`. The full selection, a protocol filter matching all rows and a complete filtered flow each received a copy. The empty selection retained 200,003 positions. The revised scan borrows an immutable matching prefix per worker. If a later match follows a gap the worker takes its own slice of one lazily allocated result. A full match returns the original positions. Empty results hold no storage. Each active filter still checks every frame.

Four samples per case on 200,003 frames compared the original and selected implementations with two other temporary builds. The chosen version kept flow counters local to each worker and had the lowest median cost of the three alternatives on dense partial results. The same clear, complete and empty selections allocated 171, 175 and 10 KB per operation, down from 1,777, 1,780 and 1,615 KB. The dense partial case took 2.68 ms compared with 2.42 ms before. Sparse results took 1.85 ms compared with 1.98 ms. Partial results still require private space.

Ten focused race runs at 32 workers passed unit, integration, positive, negative, stress and chaos cases. They covered independent selection changes while an export was paused and recovery after the capture metadata changed. All five explicit mutations and all 15 selected Gremlins mutations failed the expected checks under 4 GiB without swap. Uncached `make check` passed with 98.0% aggregate coverage. Strict docs, real terminal browsing, read-only, summary, export, shutdown and pipeline checks also passed. On `683be61` all eight three-million-frame workloads passed on the Linux HDD in 4 GiB without swap. The slowest of 64 p95 measurements was 39.00 ms. These were model responses. End-to-end terminal and live archive checks are separate.

## Short reads from indexed archive sections

The concurrent store profile attributed 280.55 MB of allocations to the binary record buffer and 128.62 MB directly to the section decoder. Indexed queries often end with a short section. Use its remaining byte count to bound new read buffers while preserving full blocks for large or unbounded streams. Keep a spare byte for the JSONL scanner to observe EOF.

- [x] Show the allocations on both actual decoders and the truncated binary body before changing the implementation.
- [x] Bound new storage without exposing neighboring data, clobbering retained packets or hiding errors.
- [x] Compare small and large reads and verify mutation, race and repository checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Bound available space, split prefixes and known section limits |
| Integration | Read indexed, rotated and actively growing archive files |
| Positive | Recover exact packets, with and without a trailing JSONL newline |
| Negative | Reject partial headers and bodies without exposing later appends |
| Stress | Bound a maximum advertised body with one remaining byte and cross the normal block limit |
| Chaos | Fail after one byte, restore the input and recover the original packet |
| Load | Compare one-record reads with longer windows and keep the 10 s live index limit |
| Mutation | Change each buffer bound under the existing memory and mutation limits |

At `683be61` both readers allocated 65,536 bytes for sections as small as 79 bytes. A maximum binary body with one byte available allocated 16 MiB. The bounded reader reserves one byte in that case and still reports an unexpected end of input. Each JSONL buffer can observe EOF after an unterminated short line. Full blocks and unknown-length streams retain the existing limit.

In four alternating samples with 1 KiB payloads, a single binary read went from 65,880 to 1,496 bytes allocated and 11.90 to 1.58 µs at the median. Single-line JSONL went from 68,317 to 4,371 bytes and 19.49 to 8.28 µs. At 256 records the median JSONL time rose from 1.625 to 1.686 ms with the same storage. At 1,024 records binary used 1.60 MB instead of 1.65 MB. These comparisons use an in-memory source and include decoding, verification and the returned payloads.

Ten focused race runs passed unit, integration, positive, negative, stress and chaos checks. The 65,536-frame live load took 1.10 to 1.35 s in that set. It must also pass in the full concurrent suite. All three explicit faults and nine generated mutations were caught under the 4 GiB no-swap policy. The expanded `make benchmark-history` ran all eight section sizes and formats. Uncached `make check` passed the 97.9% aggregate gate measurement. The strict guide, real terminal, read-only, shutdown, summary, export and pipeline checks passed. The next checks cover full concurrency, sustained physical storage and native CI.

## Live reader snapshots after rotation

At `14431a0` the session reader duplicates every record group under the writer's index lock for each snapshot. Only the segment still accepting writes can change. The historical reader already reuses sealed groups after checking identity and extent. Measure this cost separately from directory scans, decoding and physical storage throughput.

- [x] Establish the cost of the current snapshot over the segment counts and index sizes of a one-minute capture and a five-minute soak.
- [x] Prove that only finalized groups can be reused. Exercise ownership, byte limits, the open batch and eviction while queries are outstanding.
- [x] Compare repeated allocation and time measurements and rerun the concurrent load under the original budgets.
- [x] Run the focused mutation gate and the uncached complete suite.
- [x] Measure the six-million-frame export and capture gates, the 100 synced exports and both five-minute retention modes on the Linux project HDD.
- [ ] Pass the original combined rotational storage gate with no loss and complete history and snapshots.
- [ ] Verify the full branch comparison, ten full race runs and native CI.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare frozen group ownership for exact, short and unregistered file generations |
| Integration | Write and rotate JSONL and binary archives and verify the selected rows against capture order |
| Positive | Share finalized records without exposing spare capacity. Freeze the active tail before appending |
| Negative | Retain the existing fallback for incomplete coverage and reject a replaced file |
| Stress | Deferred reads across pruning, segment rollover and a large session index |
| Chaos | Break final file inspection, then restore the owner and verify a fresh snapshot |
| Load | Record allocation and elapsed time, the 65,536-frame load and full capture response through synchronization |
| Mutation | Exercise missing or premature sealing, incorrect aliasing and lost record bounds |

The regression tests on `14431a0` found both formats copying sealed groups. A separate fault test bound a nonempty test handle whose length already matched the last record. The historical reader then reused groups after a failed final inspection. The writer normally creates a new empty file exclusively. File size alone cannot certify that a segment is immutable.

Record successful finalization on the file owner after flush and a successful matching handle check. Keep the flag when pruning. The session reader shares only the exact, capacity-limited slice for a sealed segment. Active data and the saved batch boundary retain private copies. The historical reader also requires the flag before considering its file generation checks.

Median of three samples from `make benchmark-index-snapshot` on Linux amd64, Ryzen 7 3800X. The benchmark uses real temporary file identities with synthetic groups, sizing segments for 1,145 bytes per frame and storing one byte per frame. These figures exclude directory scans, decoding, file writes, sync and rendering.

| Frames | Segments | Time before, µs | Time after, µs | Bytes before | Bytes after | Allocations before → after |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 100,000 | 1 | 4.72 | 4.82 | 28,672 | 28,672 | 1 → 1 |
| 6,000,000 | 51 | 459.98 | 8.34 | 2,075,267 | 27,264 | 51 → 1 |
| 30,000,000 | 254 | 2,934.42 | 23.25 | 10,395,664 | 32,768 | 254 → 1 |

Ten focused race runs at 32 workers passed, including pending and active snapshots, late appends, evictions, wrong and closed handles, recovery, cancellation and history. The 65,536-frame concurrent load took 0.82 to 0.98 s. Both formats passed a further explicit spare-capacity check. The 4 GiB no-swap run caught all four targeted faults and all six generated mutations since `14431a0`. The uncached `make check` passed at 97.9% aggregate coverage. The strict guide, read-only and terminal checks, summary, export, shutdown and pipeline passed. Physical sync and sustained capture still require separate qualification.

## Timed export with sealed indexes at `fa565dc`

A real Linux loopback capture on the shared WDC WD6003FZBX ext4 disk used 1 KiB high-entropy payloads, the 125,000-frame buffered queue plus a 128-frame in-flight batch, the 128 MiB payload limit and a 4 GiB memory limit without swap. A segment directory watcher read only Linux drive counters. It never opened the archive files. The measurement includes shutdown and the final file and directory syncs. The full replay followed the timed interval.

| Metric | Unmodified result |
| --- | --- |
| Input and archive | All 6,000,000 frames received, acknowledged and matched on reopen. Last kernel and device drop sample 0. Queue drops, failed and pending writes 0 |
| Archive data | 6,869,333,900 bytes across 51 segments |
| Complete exports | 20 files, 530,780 packets verified |
| Live history | 79 queries, 3.02 ms complete p95 |
| Terminal | 285 pairs. Snapshot p95 32.93 ms, return to live 16.22 ms, export feedback 16.84 ms |
| Peak queue | 60,479 frames and 64,470,614 payload bytes |
| Input and interactions | 57.424 s |
| Shutdown | 3.093 s, including 1.807 s for final file and directory sync |
| Entire drive during measurement | 124.10 MB/s written and 0.11 MB/s read |
| Throughput | **Failed**. 99,145 frames/s, 0.518 s over the 60 s deadline |

A separate instrumented build recorded the quit, source close, queue drain, final ring write, archive close, terminal exit and each file sync. The drive supplied only 95.10 MB/s across all writers, below the 102.40 MB/s for the input payloads alone. The capture lost 1,606,326 frames to a full queue. Of 285 snapshot requests, 131 were incomplete. No p95 is reported for incomplete results. A single flush took 2.286 s. At quit 122,207 frames were pending. The source closed in 12 ms, the queue took 3.778 s to drain, the final ring took 230 ms and the terminal finished 11 ms later. File and directory syncs then took 15.956 s. The data from this slower diagnostic cannot assign a cause to the 1.286 seconds before the final sync in the unmodified run.

The test remains blocked on storage throughput. Keep all existing deadlines and durability checks.

### Full retention without exports

A separate `make -j8 performance-hdd-check` on the same commit stopped at the first gate. The file and directory barriers finished in 4.638 s within a shutdown of 6.976 s. Input and interactions took 58.858 s. The complete 65.834 s gave **91,139 frames/s**. The drive wrote 105.11 MB/s across all workloads. The 51 segments held 6,869,332,312 bytes, requiring 114.49 MB/s over the 60-second budget.

The pipeline acknowledged and replayed every one of the six million frames. No kernel, interface, queue or write losses were reported. Peak queue depth was 105,204 frames, holding 112,147,464 payload bytes. Snapshot and live p95 were 32.47 ms and 15.85 ms across 285 pairs. The UI completed 79 live rewind queries with p95 2.85 ms, using previews on queries 57, 58 and 75.

The independent history probe failed both reads for those same three queries. It requires an exact packet on disk 75,000 frames behind input. Both snapshots were behind the requested sequence each time. Full replay after shutdown is a separate requirement.

| Requested sequence | Acknowledged at first read | Acknowledged at second read |
| ---: | ---: | ---: |
| 4,275,000 | 4,245,168 | 4,251,056 |
| 4,350,000 | 4,326,576 | 4,329,008 |
| 5,625,000 | 5,608,624 | 5,610,800 |

The standalone `make performance-export-load` used the same Linux HDD and completed 100 consecutive synced exports of 1,000 frames each in 1.95 s against 10 s. It passed separately. The combined gate is still red.

### Five-minute rolling retention with competing writes

The separate `make performance-soak-writeback` run used a 1 GiB rotating archive and requested 400 competing 16 MiB synced writes. The source received all 30 million packets. Libpcap last reported zero kernel and interface drops. The archive acknowledged 28,581,329 at 95,257 records/s including shutdown. The 125,000 waiting slots and 128 in-flight frames filled. The peak was 133,386,448 payload bytes. A full queue rejected 1,418,671 frames. There were no payload-limit rejections or write errors.

Of 798 independent reads, 108 failed. Of 1,428 recent snapshots, 88 were incomplete. The live rewind workload also reported missing rows. No response percentile qualifies when the work is incomplete. The retained suffix from sequence 29,065,164 through 29,999,999 reopened correctly.

Only 234 of 400 competing syncs finished by the deadline. The competing writer spent 35.09 s writing and 257.65 s in returned sync calls. Between the first and last segment creation events the Linux drive was busy 99.8% of the time, writing 118.62 MB/s across all jobs for 285.22 s. This interval omits shutdown. It cannot establish how much the test alone wrote to physical storage. Keep the existing bounds, probes and deadlines.

### Five-minute full retention

The standalone `make REQUIRE_ROTATIONAL=true performance-soak-hdd-full` failed. It received all 30,000,000 frames, with the last kernel and interface samples both zero. The archive acknowledged 29,373,478 records in 291.224 s through sync. The rate of 100,862 recorded frames/s cannot qualify with 626,522 queue drops. The first replay gap followed 7,946,071 matching frames. There were no payload-limit rejections or failed writes. Forty of 1,428 recent snapshots were incomplete and 49 of 798 independent history reads failed. The final sync took 3.934 s.

The 249 segments totaled 33,629,368,106 bytes. The whole drive wrote 116.44 MB/s through sync. The first 128 segment intervals lasted 150.52 s and delivered 16.69 GB across all writers, averaging 110.91 MB/s. Even if all writes went to the archive, the offered rate of 105,000 frames/s at the observed 1,144.89 bytes per frame calls for 120.21 MB/s. The difference over those intervals was about 1.40 GB. This compares scheduled arrival volume to whole-device service, without attributing writes to tcpview or treating the difference as queue occupancy.

### Independent rewind checks

All three rewind targets passed on the Linux project HDD with 4 GiB and no swap. The slowest p95 over the five million-row filter cases was 33.64 ms. The memory trial held 134,217,468 payload bytes, drained 124,507 live packets and verified the original million-frame export. The terminal trial verified another million frames after exit. Export feedback, return to live and quit feedback took 16.24, 17.54 and 16.31 ms.

### Five-minute full retention with competing writes

The remaining standalone `make REQUIRE_ROTATIONAL=true performance-soak-hdd-shared-full` failed on the same drive at `fa565dc`. All 30 million frames arrived. The last libpcap sample reported zero kernel and interface drops. Input verification ended at 285.719 s with 94,884 pending frames and 210 competing syncs complete. The queue drained by the 300 s worker deadline. Shutdown took 1.250 s including 1.209 s for the final barriers.

| Check | Observed |
| --- | ---: |
| Acknowledged through shutdown | 23,944,161 at 79,483 records/s |
| Queue drops | 6,055,839, all from a full queue |
| Longest consecutive loss | 424,162 frames |
| Peak pending | 125,128 frames and 133,386,448 payload bytes |
| Write failures | 0 |
| Incomplete recent snapshots | 409 of 1,428 |
| Failed independent history reads | 370 of 798 |
| Competing syncs complete | 248 of 400 |
| Competing bytes written | 4,177,526,784 of 6,710,886,400 |
| Whole drive through sync | 117.48 MB/s written and 1.59 MB/s read |

The independent probe first missed sequence 1,200,000 with zero drops and 92,527 pending before the first snapshot. The snapshot had acknowledged 1,181,729 frames. Replay verified 1,355,369 consecutive records before it found sequence 1,361,037 where it expected 1,355,369. The competing calls that returned spent 67.41 s writing and 232.54 s syncing. No complete snapshot percentile is available.

For this input, uncompressed payload bytes and the competing file alone require 124.77 MB/s over 300 s. The measured record size raises that requirement to about 136.86 MB/s before filesystem overhead. Whole-drive counters include unrelated jobs and describe only this interval. Neither the standalone synced-export pass nor any standalone capture can substitute for a green `make performance-hdd-check`.

## Race load after setup and ownership checks

During the CLI and PTY checks on top of `bcbe55f`, the full race suite took 10.372 seconds for the 65,536-frame load. The threshold is ten seconds. Keep all 64 batches and queries, the extra load prefix, all package concurrency and the original storage checks.

- [x] Profile the load inside the storage package with 32 workers. The isolated package took 3.462 s for the same test. It spent 1.884 s writing, 796 ms awaiting previous reads, 65 ms taking snapshots and 717 ms in other work. Concurrent reads totaled 2.935 s. Of 2,502 MiB allocated across the package, 770 MiB was attributed to retention scans, including 673 MiB from the 100,000-write archive age test.
- [x] Compare allocations for directory-relative metadata and binary record staging. Preserve live sizes, confinement, symlink handling, CRC, ownership and rotation boundaries.
- [x] Select a measured change and verify the original timed test within the complete race suite. Keep the full mutation gate.

| Coverage | Scenario |
| --- | --- |
| Unit | Check the allocation or copying boundary independently of elapsed time. |
| Integration | Write and recover indexed binary and JSONL segments with fresh sizes and real rotation. |
| Positive | Read every committed record across group and batch boundaries. |
| Negative | Reject detached directories, replaced files, invalid records and bad sizes. |
| Stress | Keep both 100,000 single writes and the 65,536-frame race workload. |
| Chaos | Recover after a failed listing or write and a replacement during flush. |
| Load | Compare the original and candidate profiles, including the concurrent race suite. |
| Mutation | Reverse the selected guard and require bounded changed-line testing. |

In a second full race run the index load took 11.377 s. In isolated comparisons, opening each of 273 candidates on Linux cut cumulative metadata allocation to 7 KiB, but took 660 µs against 492 µs. Looking up names through the open descriptor in procfs took 882 µs. Both alternatives and the slower writer staging trial were discarded.

A temporary reader reserved one shared result across small live segments. In eight focused race runs per version the median dropped from 1.116 s to 0.929 s. The last four runs per version attributed 475 MiB and 326 MiB respectively to the reader. Test a small, bounded reservation. Keep large parallel and cold scans independent. Include uncertain clock ranges, empty or corrupt results, changes in record count, and reusing a frozen query concurrently.

The binary and JSONL edge tests first kept 853 packet slots for 768 indexed frames. Both now stay within the index count. Buffer planning stops after 2,048 group checks, before a parallel-sized selection, on missing groups or above two uncertain edge groups. This reduces the extra planning pass for a narrow query over 30 million frames from 1.45 ms to 10.85 µs at the median of three samples and avoids a speculative 240 KiB result. The larger read still uses the original index.

The initial mutation run caught 27 of 28 generated changes. A reversed address check discarded the shared reservation but could still return the expected rows. With the first segment reporting one indexed frame and two actual records, that mutant tried to extend a one-slot buffer to two and failed. Keep this case alongside a spill after two valid segments. Both formats must deliver every packet in order during the fault and after restoration.

Unit, integration, positive, negative, stress and chaos checks passed in ten focused race runs at 32 workers. Coverage included empty groups, jumps, cancellation, all rows during a count mismatch, recovery, and the first and last segment of a selection. Both complete race suites after the change passed the original 65,536-frame load and 100,000 individual writes. Uncached `make check` passed at 98.0% aggregate coverage. Both explicit mutation suites passed. Gremlins killed all 28 selected changes from `bcbe55f` with 4 GiB and no swap, including the reversed address check. Ten full runs, the full branch mutation check, native CI and fresh HDD trials remain open.

## Direct binary assembly before a live flush

Two more full 32-worker race runs missed ten seconds at 10.736 and 11.208 seconds. The first had the command output patch on top of `b01cf95`. The second included the live decoder on top of `5404d4d`. Keep every existing load, durability, ownership, rotation and query assertion. Avoid the second copy of the raw frame when the complete encoded record fits in the unused part of the segment buffer.

- [x] Compare two alternatives against the original encoder with unchanged concurrent deferred queries. Reproduce the redundant copy on ordinary 1 KiB frames.
- [x] Keep the reusable fallback for a full buffer, oversized records and the first record. Prevent borrowed bytes from crossing a flush or rotation.
- [x] Compare every byte with the original encoding. Verify caller data and earlier records survive a fault or rotation.
- [x] Verify the full suite, rotation limits, recovery, retention, concurrent snapshots and bounded mutations.

| Coverage | Scenario |
| --- | --- |
| Unit | Exact buffer limit, spare byte, small tail, pending header and large variable fields. |
| Integration | Rotate real binary segments, close and reopen on the original clock. |
| Positive | Compare CRC, timestamps, addresses, zones, summaries and raw bytes against the standalone encoder. |
| Negative | Refuse malformed payloads and preserve earlier buffered data. |
| Stress | Repeated 128-frame submissions with a segment change and oversized payloads. |
| Chaos | Fail a flush and confirm a fresh archive can accept more data. |
| Load | All 64 batches of 1,024 frames, with simultaneous deferred reads and the original ten-second budget. |
| Mutation | Bypass the buffer or include insufficient space, lose a field, or rely on a borrowed slice after rotation. |

At `5404d4d`, three isolated samples per build in forward then reverse order gave medians of 863.06 ms for the original, 752.13 ms for direct assembly and 1,026.09 ms for separate header and payload writes. These are diagnostics under the race detector. The direct prototype used an estimate of fixed overhead. The retained implementation needs to cover all variable fields.

The ordinary writer used a separate slice even when the segment had sufficient space. A test that reclaimed the available space immediately after a simulated handoff also corrupted the next record. The writer now reserves for all fixed and variable fields, including both IPv6 zones. It uses the active segment's free area only when that entire bound fits. Rotation copies the encoded record into writer-owned scratch before the old buffer can be flushed or reset.

| Coverage | Result on Linux |
| --- | --- |
| Unit, positive and negative | Passed for no payload, exact space, one byte short or spare, 1 MiB, link metadata, zones, byte equivalence and an unchanged buffered prefix. |
| Integration, stress and chaos | Passed real segment changes, caller and buffer ownership, replacement during flush, failed rotation with zero acknowledgments, then a fresh write, close and reopen. |
| Load | Ten focused 32-worker race runs took 1.21 to 1.86 seconds. The full race suite passed once in `make check`, with 98.1% aggregate coverage. Ten consecutive suites and HDD qualification remain open. |
| Mutation | The seven targeted faults and explicit suite passed. All 20 generated changes relative to `c6348e3` were killed with 4 GiB and no swap. All 1,733 unselected sites were outside changed lines. |

## Reduce copies on the active archive writer

On `db1fea8` the full 32-worker check passed once, but the first of ten consecutive suites missed the 65,536-frame live index deadline by 383 ms. Rewind passed at 30.91 ms p95. The isolated race profile showed 3.18 of 10.94 sampled CPU seconds in range access tracking. The buffer can already accept direct assembly. A write still copies the destination onto itself, and the writer passes each packet by value through several functions.

- [x] Compare the existing path with temporary builds that borrow packet metadata or commit directly assembled records without copying. Use identical tests and include ordinary builds.
- [x] Reproduce the selected cause before any source change. Keep existing timing, memory, integrity and race checks.
- [x] Release pinned encoder directory handles and verify with 64 file descriptors over ten runs.
- [x] Keep only measured improvements. Verify failure recovery and rotation and run mutation tests.
- [ ] Check whole-suite contention and HDD acceptance separately.

| Coverage | Scenario |
| --- | --- |
| Unit | Distinguish borrowed data from owned staging and check byte boundaries. |
| Integration | Real segments, rotation, live indexing, recovery and reopen on JSONL and binary. |
| Positive | Compare exact bytes and metadata of ordinary and large records. |
| Negative | Preserve a source after redaction, reject invalid payloads and report short writes. |
| Stress | Verify 65,536 frames and reads across 64 live batches and the unchanged 100,000-write history. |
| Chaos | Stop and resume a partial flush, fail a write and preserve the last complete snapshot. |
| Load | Compare ordinary and race builds, ten full concurrent runs, rotational qualification and real terminal response. |
| Mutation | Reverse ownership, corrupt buffered boundaries or lose an error. Require 100% efficacy. |

The original test failed all three size checks. Each writer stage took a 192-byte packet value on Linux amd64. The writer now borrows a packet for the duration of the call. Redaction still copies the packet first, and the JSON fallback still clears the writer's staging slot. There are no queue or file format changes.

Six alternating samples per variant on this busy host gave the following medians for 65,536 indexed writes and reads. These timings compare builds. They do not measure sustained disk throughput.

| Temporary build | Ordinary | Race detector |
| --- | ---: | ---: |
| `db1fea8` | 102.80 ms | 943.43 ms |
| Borrow packet metadata | 95.30 ms | 850.55 ms |
| Custom output buffer | 99.31 ms | 870.35 ms |
| Both changes | 97.68 ms | 868.29 ms |

Only the metadata change was retained. The standard output buffer remains in place. Ten parallel passes of the JSONL encoder tests with a 64-file process limit exposed 183 open-file errors when fixtures retained the archive directory. Releasing each writer fixed all ten runs under the same limit.

| Coverage | Result |
| --- | --- |
| Unit, positive | Passed. All three writer calls now pass one pointer. Encoding benchmarks reported zero allocations per record for JSONL and binary. |
| Integration, negative | Passed. An unencodable year between two valid frames left the caller's bytes intact. Two records were acknowledged and reopened from distinct segments, with and without redaction, in both formats. |
| Stress, chaos | Passed ten race-enabled runs including a failed flush, partial batch, writeback failure, snapshot and retention recovery. |
| Load | Ten focused 32-worker passes took 2.53–5.47 s for the live index. The 10 s limit is unchanged. Full concurrency and sustained HDD qualification are separate. |
| Mutation | Five focused changes failed as expected, including mutating the borrowed input directly. All six generated changes since `db1fea8` were killed. All 1,761 unselected sites were outside the changed lines. |

`make docs` and `make check` passed with 98.1% aggregate coverage. Windows test packages and the macOS store, filter and export packages cross-compiled. Native verification is outstanding.

## Bound repeated JSONL decoding during live retention

The first whole-suite run at `92c5e12` missed the ten-second live index deadline at 10.17 s and JSONL retention at 10.99 s. Rewind passed at 42.54 ms p95. A separate traced run reproduced both misses at 10.72 s and 10.68 s. In ten isolated JSONL runs the decoder spent 3.32 CPU seconds in metadata unmarshal and 1.35 in Base64 decode. The measured functions omit other time charged directly to race instrumentation.

- [x] Reproduce both failures and profile an unchanged JSONL retention run.
- [x] Compare repeated and changing flows, including real timestamps and summaries. Reject optimizations that depend on ordering or trust an earlier frame.
- [x] Verify changed keys, duplicates, ownership, partial failure and exact fallback against the standard decoder.
- [x] Run the race suite, differential fuzzing and both bounded mutation stages.
- [ ] Require ten consecutive full-suite race passes and recheck HDD qualification.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare the decoder with a fresh unmarshal on each record. |
| Integration | Write rotating JSONL segments, attach history and read concurrent snapshots. |
| Positive | Vary timestamps, summaries, payloads and link types across records. |
| Negative | Reject malformed headers, payloads, trailing fields and ambiguous reuse. Keep standard handling of older records. |
| Stress | Exercise changing flows, large payloads, section boundaries, eviction and reuse of scanner storage. |
| Chaos | Damage selected records, report each loss and recover the original frames on restoration. |
| Load | Measure 512-frame blocks and 16,384 rotating writes under contention. Preserve the ten-second gate. |
| Mutation | Corrupt a match, return stale bytes or lose a parsing error. Require all selected mutations to fail tests. |

Six runs per build alternated in all orders on the same busy host. The table shows medians for 512 frames of 1 KiB each. The mixed case changes source port on every frame. Every case changes timestamp and payload. These are component timings.

| Input | Original | Retained | Original with race detector | Retained with race detector |
| --- | ---: | ---: | ---: | ---: |
| Empty summary | 2.64 ms | 1.23 ms | 40.16 ms | 16.32 ms |
| One flow, live summaries | 3.14 ms | 1.67 ms | 45.15 ms | 27.17 ms |
| Changing flow, live summaries | 3.29 ms | 3.03 ms | 49.67 ms | 51.98 ms |
| Isolated rotating workload | 120 ms | 80 ms | 1.55 s | 0.89 s |

The mixed case shows a 5% slowdown under instrumentation. Waiting for two consecutive matches reduced that median to 51.16 ms, but raised the ordinary median to 3.35 ms. A single packet buffer also slowed mixed inputs in a separate comparison. Kept two distinct packet values. One holds the fields to compare against the writer's encoding. The other gives the standard decoder a stable address. Every returned payload belongs to its own record.

| Coverage | Result |
| --- | --- |
| Unit, positive, negative | Passed 22 changes of content or framing. Each comparison used a new standard unmarshal. Duplicate keys, alternate offsets, missing delimiters, malformed summaries and invalid payloads exercised fallback. |
| Integration and stress | Ten 32-worker race runs passed on temporary segments with concurrent history, rotation and retention. Generated payloads, timestamps, summaries and both link-type fields were checked. |
| Chaos | Passed damage, partial reads, partial writes and restoration, including corruption at both boundaries of an indexed JSONL window. |
| Load | The focused live index took 1.31–1.77 s and JSONL retention took 1.25–1.68 s. Windows amd64 and macOS arm64 store tests cross-compiled. Native CI, full contention and the disk checks remain separate. |
| Mutation | Six targeted changes were caught, including stale time, retained data and missing comparisons on the fields and suffix. |

Differential fuzzing passed 2,440,109 decoder inputs with fresh and previously used buffers, and 2,355,588 encoder inputs, under 4 GiB with swap disabled.

`make docs`, `make check` and both bounded mutation stages passed. Aggregate coverage was 98.1%. All 18 changes selected since `92c5e12` were killed. None of the 1,758 unselected sites was on a changed line.

## Reduce work during concurrent snapshot reads

Run 10 of the complete 32-worker race series at `908078d` took 10.308 seconds to read and write 65,536 indexed frames across rotating files. The previous nine passed in 8.01 to 9.97 s. A separate seven-run profile used 513 MiB for record input buffers and 86 MiB for result storage. The decoder returned each whole packet before appending to the output. Measure that boundary and concurrent retention overhead without changing the 10 s deadline, rotation or the file format.

- [x] Compare the shipping decoder, a caller-owned result and direct append, preserving all validation including outside the requested range.
- [x] Examine repeated header copies and retention checks. Keep only improvements supported by unchanged workloads.
- [x] Reproduce the selected limitation in a focused test before applying the change.
- [x] Verify corruption, cold scans, concurrent indexing, rotation, the repository race suite and bounded mutation checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Limit packet copies and compare decoded values against the current reference. |
| Integration | Use real rotating binary files and simultaneous deferred readers. |
| Positive | Preserve full payloads, signed timestamps, exact summaries, both address families and the metadata-only marker. |
| Negative | Reject truncated records, invalid lengths, stale identities and corrupt payloads even outside a window. |
| Stress | Cross read buffers and segment boundaries while a second writer rotates or removes a file. |
| Chaos | Corrupt data, interrupt reads, restore the file and validate the next snapshot. |
| Load | Measure 65,536 indexed frames, committed retention, 100,000 single writes and concurrent host pressure. |
| Mutation | Invalidate a match, a timestamp or a frame boundary, leaving all cutoffs in force. |

### Keep retention metadata attached to the enumerated directory

During the scan comparison the Linux writer was found to open the directory once for names and again for sizes. A different directory at the same path between those opens could supply the size used to decide eviction. A later identity check could not detect a temporary swap after restoration.

- [x] Exercise a same-name replacement with different sizes, including restoring the original path before the final writer check.
- [x] Require the writer to validate its selected directory and keep that directory open through enumeration and metadata lookup. Preserve no-follow checks and the final writer verification.
- [x] Verify cached and fresh names, symlinked parents, changed sizes, missing files, failures and recovery. Measure ordinary and race builds with real directories.

The six interleaved 65,536-frame runs on each build produced the following medians. The decoder experiments did not show a consistent improvement across ordinary and race builds. They were discarded.

| Decoder | Ordinary ms | Race ms |
| --- | ---: | ---: |
| Original | 97.67 | 886.33 |
| Caller-owned output | 107.11 | 929.82 |
| Direct append | 100.26 | 881.25 |
| Copy selected fields | 110.49 | 869.40 |

Tests at `718f661` observed the wrong file sizes of 1 and 24 bytes during a Unix directory swap. The original segment had 8 bytes. A separate test that supplied an unrelated pathname returned empty files instead of the original metadata in both the snapshot and retention paths.

The writer now obtains a verified directory before reading names. It inspects those names under the same directory, closes both handles and repeats the writer identity check. A temporary implementation used the directory handle's name for result paths. On Unix the added slash caused two extra allocations per uncached path. Using the configured path for result names restored the original naming behavior.

| Files | Ordinary µs before / after | Race µs before / after | Ordinary bytes per scan before / after | Allocations before / after |
| ---: | ---: | ---: | ---: | ---: |
| 32 | 63.0 / 63.5 | 144.0 / 87.5 | 2,854 / 2,502 | 64 / 56 |
| 273 | 294.4 / 319.6 | 548.1 / 490.8 | 8,638 / 8,286 | 305 / 297 |
| 1,024 | 1,688.5 / 1,673.8 | 6,076.8 / 5,910.3 | 215,223 / 214,807 | 2,081 / 2,073 |

Each cell is the median of six 200-scan measurements per variant. Alternating 65,536-frame live index medians changed from 104.16 to 97.68 ms in ordinary builds and from 921.94 to 988.26 ms under the race detector. Timing was mixed. The reason to keep the change is that retention can no longer take its sizes from a different parent.

| Coverage | Result |
| --- | --- |
| Unit | Passed. Sizes and snapshot identities came from the verified directory for both pathname forms. |
| Integration | Passed on Linux. Real rotating segments, directory handles and inotify invalidation were exercised. |
| Positive | Passed. The writer restored normal access and retained files with exact content and names. |
| Negative | Passed. A detached writer, a closed root and a failed cursor close all reported errors. |
| Stress | Passed. A 1,024-file scan refreshed changing sizes above the 512-slot reuse bound. |
| Chaos | Passed. Both Unix directory swaps preserved sizes, snapshot identity and unrelated content. |
| Load | Passed the ten focused 32-worker runs. Each indexed, wrote and read 65,536 packets in 1.09 to 1.26 s. |
| Mutation | Passed. The four added source changes and all 10 generated mutations since `718f661` failed their tests. No unselected site fell on a changed line. |

The strict documentation build and `make check` passed with 98.1% aggregate coverage. The store test binaries cross-compiled for Windows amd64, Darwin amd64 and arm64 and Linux 386.

- [ ] Verify ten consecutive complete race suites, native CI and the HDD workloads before qualifying the branch.

## Keep concurrent indexing inside the ten-second budget

At `91ef214` the fourth complete 32-worker race run took 10.081 s to write and read 65,536 packets. At `f55e2fb` the first run failed at 13.451 s. The 16 MiB detail workload passed in 2.34 s and rewind p95 was 45.49 ms. All other tests passed. The second suite used 5.23 CPU threads on average alongside 7.93 outside the scope. The scope peaked at 5.86 GiB and used no swap.

- [x] Capture an unmodified failure and measure the pressure on the whole suite.
- [x] Compare isolated ordinary and race builds under equivalent workloads. Check where CPU time and memory go under contention.
- [x] Keep only verified improvements to the writer or the reader. Preserve ownership, timing and all 64 overlapping batches.
- [ ] Verify the change under mutation, ten complete race runs and real disk workloads.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare exact records and boundary timestamps against the reference writer and reader. |
| Integration | Use real directory scans, segments, rotations, disk snapshots and a fresh reopen. |
| Positive | Increasing and reversed timestamps, both formats, exact metadata and binary frame copies. |
| Negative | Invalid times, missing data, malformed records and empty windows. |
| Stress | Overlap 64 batches of 1,024 frames and check high volume retention across rotations. |
| Chaos | Inject a failed write or invalid timestamp, then recover in the same session. |
| Load | Keep the ten-second live index gate with full parallel execution, plus the separate rotational deadline. |
| Mutation | Corrupt a boundary, a timestamp or an ownership decision. Check all changed lines under 4 GiB with no swap. |

A second full suite with profiles at `f55e2fb` again failed the live index at 10.290 s. An isolated eight-run profile attributed 310 ms to timestamp formatting in 930 ms of binary encoding. Formatting the entire timestamp twice up front cost more for sparse input. The selected writer uses the standard formatter on the first record, caches the whole second and zone on repetition and appends the current nanoseconds without trailing zeroes. A new location or second invalidates the entry. The writer lock owns the cache. JSONL showed mixed results and keeps the existing formatter.

Six alternating prototype pairs measured these medians, with the same archive workloads on both sides. Each race pair improved the live index.

| Build | 65,536 indexed packets before and after | Dense binary ns/write before and after | Sparse binary ns/write before and after |
| --- | --- | --- | --- |
| Ordinary | 112.29 to 109.35 ms | 199.55 to 161.85 | 201.4 to 198.25 |
| Race | 938.14 to 837.82 ms | 2,730 to 1,986.5 | 2,440 to 2,481 |

The independent three-run 32-worker benchmark measured 178.2 to 156.0 ns at 100,000 timestamps/s and 179.2 to 180.7 ns for one per second. Both builds allocated zero bytes per write. No wire format changed.

| Coverage | Observed on Linux amd64 |
| --- | --- |
| Unit | Passed. Complete binary records matched fresh encoding across changes in second, location and precision. |
| Integration | Passed. Both HDD and ordinary binary encoding and reopened on-disk batches passed. |
| Positive | Passed. Epoch, rollover, reverse jumps, the zero date and year 9999 retained their exact representations. |
| Negative | Passed. Year 10000 and offset +24 repeatedly failed without increasing acknowledgments. |
| Stress | Passed. Ten race runs with 32 workers exercised binary retention, overlap, rotation and stalled readback. `FuzzBinaryClock` passed 5,698,509 cases in a minute under 4 GiB without swap. |
| Chaos | Passed. Each invalid clock fault left both earlier and both later records readable after reopen. |
| Load | Passed the ten focused races in 1.021 to 1.432 s for all 65,536 indexed writes and reads. Full-suite repeatability and rotational throughput remain open. |
| Mutation | Passed all explicit probes, including five new clock edits, and all 10 eligible Gremlins mutations against `f55e2fb`. No changed line was skipped. |

The guide and `make check` passed. Coverage was 98.1% overall and in the store.

## Indexed read sizes under contention

Run nine at `f2c5dec` failed the ten-second live index gate at 10.335 s after eight passes. The earlier 10.290 s race trace at `f55e2fb` attributed 3.81 s of reader coordination to channel receives and recorded 2.35 s in positional reads, including time descheduled. Those intervals overlap. The trace also measured 0.91 s of wait in GC assists. After the PCAPNG memory improvement at `cc73250` two runs passed at 8.728 and 8.870 s. The third failed at 10.858 s with 3,297 other checks passing. That scope peaked at 6.72 GiB with zero swap, alongside 5.56 other CPU threads on average. Keep all 64 overlapping write and query batches.

- [x] Measure the normal 64 KiB reader against smaller and larger reads using the same real indexed ranges, with and without the race detector.
- [x] Retain a change only if it reduces cost while preserving the memory available to small or sparse results and exact corruption and cancellation behavior.
- [ ] Verify with the complete race series, bounded mutation and disk readback.

| Coverage | Scenario |
| --- | --- |
| Unit | Check exact capacity and completeness on both sides of a read boundary. |
| Integration | Rotate real archive segments, query while writing, reopen and compare serial and parallel reads. |
| Positive | Full groups, partial edges, timestamp regressions and complete payloads. |
| Negative | Malformed headers, damaged checksums, oversized bodies and short reads. |
| Stress | Large payloads, concurrent readers and a small retained subset. |
| Chaos | Interrupt reads, cancel a query and restore the exact full range. |
| Load | Measure 65,536 simultaneous writes and reads, 25,000-frame rewind and the unchanged ten-second gate. |
| Mutation | Break size, ownership and recovery checks. Keep both 100% gates. |

Six comparisons per variant alternated ordinary and race builds of the same private source overlays. The variants changed only the record buffer for windows with at least 256 guaranteed packet matches. Index times cover all 65,536 writes and reads. Rewind times include reading and decoding 25,000 frames. Each cell is a median in milliseconds.

| KiB | Index | Serial rewind | Parallel rewind | Race index | Race serial | Race parallel |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 16 | 95.44 | 26.08 | 7.92 | 747.04 | 138.56 | 36.00 |
| 64 | 93.21 | 23.04 | 7.08 | 806.55 | 141.03 | 37.12 |
| 256 | 88.50 | 21.04 | 7.53 | 798.46 | 158.76 | 67.01 |
| 1,024 | 94.91 | 20.59 | 7.39 | 784.75 | 172.36 | 60.89 |

Each build passed the focused record and window boundaries, failure and recovery cases and six isolated live runs in each mode. The 16 KiB race build was faster on three index pairs and slower on three. Ordinary parallel rewind allocations grew from 33.01 MB at 64 KiB to 34.48 MB at 16 KiB. Both larger reads slowed parallel rewind in both builds and can retain more bytes behind one match.

Keep the 64 KiB reader. No prototype enters the product, so there is no reader change to mutate. The isolated results do not resolve the concurrent deadline failure.

## Reuse the Linux writer's pinned directory on notification hits

At `d9f165a` the ten-run series stopped after 8.599, 8.621 and 10.844 s in the live index test. The third run passed the other 3,327 checks, including 26.73 ms p95 for rewind. Other processes used an estimated 3.50, 5.70 and 8.65 CPU threads across the corresponding runs. The store profile at `f55e2fb` attributed 8.55 CPU seconds to listing files for writers. An unchanged Linux directory still needs current sizes and identity checks. Check whether its already pinned handle can serve the cached names without opening a new cursor.

- [x] Count directory opens during stable appends. Retain both writer verification steps, current sizes and the named segment checks.
- [x] Compare allocations and elapsed time in ordinary and race builds. Retain a change only if it saves work without weakening the identity or eviction contract.
- [x] Verify actual rotation, cache invalidation, mutation and focused concurrent indexing.
- [x] Obtain ten consecutive concurrent suites. Track HDD qualification independently.

| Coverage | Scenario |
| --- | --- |
| Unit | Count directory opens after a stable batch using independent Linux notifications. |
| Integration | Use real writers and files, check sizes and identities, read after close and rotation. |
| Positive | Unchanged names, changing sizes, active writer and both archive formats. |
| Negative | Parent or active segment replacement, symlink, expired watch and failed inspection. |
| Stress | 32, 273 and 1,024 files, 100,000 writes and simultaneous deferred reads. |
| Chaos | Detach the parent or lose directory events, then verify recovery and eviction. |
| Load | Compare elapsed time and allocated bytes, then run the unchanged 65,536-frame index load. |
| Mutation | Remove the fast path, skip a refresh or use stale metadata. Keep 100% on changed lines. |

The original writer emitted six directory events for a steady batch in both formats. Opening the directory and its cursor together can coalesce adjacent open notifications. The new writer emits four events for the two sequential verification calls. On a valid Linux watch it checks the configured path against the watched and pinned directory and uses the existing handle for fresh metadata. A consumed invalidation discards the names before the next scan. Idle writers, snapshots and platforms without this watch keep the separate cursor. A scan never supplies a saved file size.

The following medians compare six alternating measurements of 210 scans in each build. Each row saved 11 allocations per scan.

| Files | Ordinary µs before / after | Race µs before / after | Ordinary bytes before / after |
| ---: | ---: | ---: | ---: |
| 32 | 92.21 / 76.15 | 243.74 / 119.62 | 2,502 / 2,002 |
| 273 | 569.76 / 510.54 | 925.39 / 870.93 | 8,286 / 7,786 |
| 1,024 | 4,495.50 / 3,757.71 | 10,932.41 / 9,067.07 | 214,845 / 214,318 |

Unit, integration, positive, negative, stress and chaos scenarios passed in ten focused 32-worker race runs. The live index took 0.955 to 2.214 s during those runs. In the separate alternating comparisons, live indexing medians changed from 592 to 518 ms in ordinary builds and from 1,393 to 2,018 ms in race builds. The host was busy and individual samples varied substantially. Keep the measured savings in allocations and directory opens. Full concurrent load remains incomplete. The race suite inside `make check` took 11.171 s in the index test. All other packages passed. Both explicit mutation stages and all five changed-line mutations passed compared with `d9f165a`. The three explicit directory faults were detected and the diff audit found no skipped changed sites.

## Publish time bounds in record groups

The test of a stable Linux directory reduced work for retention but the full race check still missed the live index deadline at 11.171 s. Each record currently acquires the session index lock. A query for a newly written batch can include a partial group from an earlier batch even when the new batch fills an entire group. Measure the cost of that excess and test publishing bounded groups from the writer.

- [x] Reproduce decoding outside an otherwise self-contained batch. Keep both prefix records and every read, write and time assertion.
- [x] Compare per-record publication with local accumulation. Merge adjacent groups only if they fit the original 256-record bound. Preserve the committed prefix while a batch is pending.
- [x] Prove exact byte and timestamp spans, frozen reads after later writes, corruption reporting, partial failures, rotation, cancellation and live throughput.
- [x] Verify the bounded mutation gate and repository checks.
- [x] Verify ten full concurrent runs. Record remaining disk qualification separately.

| Coverage | Scenario |
| --- | --- |
| Unit | Exact spans at the limits, merged counts, extrema, offsets and groups that cannot be merged. |
| Integration | Rotate real JSONL and binary files, reopen and compare complete records. |
| Positive | Nonmonotonic timestamps, ties, complete groups and isolated batches. |
| Negative | Malformed payload, stale segment, short frame, corruption within or outside the query. |
| Stress | Alternate full and short batches, oversized records and concurrent readers. |
| Chaos | Interrupt a flush, repair the file and prove visibility at every boundary. |
| Load | Compare actual bytes read and elapsed time with concurrent writes for 65,536 frames. |
| Mutation | Break publication, byte and time bounds or the maximum group count. Require both explicit and generated checks. |

With 255 earlier records and a new 256-record batch, the original index requested bytes 0 through 93,450 in JSONL and 0 through 42,350 in binary. The new batch began at offsets 46,634 and 21,134 respectively. The earlier group also included the first record of the new batch, making its entire range eligible.

Each writer now keeps one pending group under its archive lock and publishes it under the session lock at 256 successful records or on an explicit flush. The last group absorbs a new one only when the sum fits. That keeps groups bounded and any two neighboring groups together contain more than 256 records. Rejected inputs do not enter the group. Completed groups never cross a rotation. The reader still checks exact file sizes before trusting an index and cold scans still add individual records. No format, queue, sync or time limit changed.

Eight pairs of runs alternated the old and new writers using the existing 65,536-frame workload. A private test build read process I/O and allocation counters outside the timed window. These are medians on one host, including incidental process reads. Both versions wrote 71.23 MB. Ordinary allocations by count rose from 27,164 to a median of 27,181.5.

| Build | Index ms before / after | Read MB before / after | Allocated MB before / after |
| --- | ---: | ---: | ---: |
| Ordinary | 88.85 / 83.07 | 80.10 / 72.45 | 105.81 / 102.29 |
| Race detector | 930.90 / 659.26 | 80.10 / 72.45 | 106.00 / 102.45 |

| Coverage | Result |
| --- | --- |
| Unit | Passed. Exact-fit and overflow groups, empty writes, counts, offsets and nonmonotonic clock extrema agreed with the original sequence. |
| Integration | Passed. JSONL and binary rotated after a partial group, skipped an invalid packet and returned the two valid records in time order. |
| Positive | Passed. A frozen batch read excluded later appends, including an identical timestamp. |
| Negative | Passed. A malformed earlier line or checksum reported one corrupt record on full read. A changed length invalidated its checksum and the next boundary. |
| Stress | Passed ten focused races at 32 workers including live indexing, cold and sealed history, large batches and concurrent deferred reads. |
| Chaos | Passed interrupted flushes and pending snapshots. Damage before the requested group stayed outside its read. Repair restored every earlier record. |
| Load | All ten focused live index tests passed in 0.862 to 1.028 s. |
| Mutation | Passed. Five focused faults lost a rotation, repeated a group, discarded a timestamp extreme or published each record separately. The two explicit stages passed, and all 21 generated mutations since `d9f165a` were killed under 4 GiB without swap. A diff audit confirmed none of the 1,826 skipped sites were on changed lines. |

The guide and the uncached 32-worker `make check` passed with 98.1% aggregate coverage. Native platforms, the full ten-run series and disk qualification remain separate checks.

### Linux archive identity checks

The full 32-worker run on `be5dee9` failed at 10.309 s for 65,536 indexed writes and reads. Rewind p95 was 31.55 ms and 3,348 results passed. A diagnostic with a CPU profile, allocation profile and trace recorded 8.596 s on the same test. The race detector observed about 230 MiB of allocations in writer verification across the store suite. With the offline page and flow changes at `0c4783c`, the live index was the only `make check` failure at 11.470 s. Every batch must still open the current directory twice and compare the named segment with its open handle, including after retention waits.

- [x] Measure the cost of repeated ownership checks separately from enumeration, writing and indexing.
- [x] Compare temporary implementations against the current check. Keep all directory, file, permission and error checks. Keep OS-specific calls in the existing adapters.
- [x] Verify directory replacement, reused writers, active segment swaps, basename resolution, close and recovery. Require improvement on both race and ordinary builds.
- [x] Pass ten full race suites with the same worker count and deadlines.

| Coverage | Scenario |
| --- | --- |
| Unit | Verify identity through two paths to the same file, missing entries, a new inode and a new device. |
| Integration | Use real files with locks, inotify, rotations and retention. |
| Positive | Keep the pinned directory when the same target is reached via a parent symlink. |
| Negative | Reject renamed directories, links to the active file and files replaced by other regular files. |
| Stress | Recheck many files before and after concurrent rotation and unlink. |
| Chaos | Swap the writer or parent during a flush or retirement wait. Restore it and prove recovery. |
| Load | Measure allocations and elapsed time, plus all concurrent indexed reads. |
| Mutation | Change identity fields, the directory gate, the no-follow check and error propagation. |

The existing writer failed an allocation budget of at most five allocations per ownership check. Both ordinary and race builds allocated 11 times. Six alternating prototype measurements compared the original root lookup with a Go file handle and a direct Linux directory descriptor. Only the direct open met the budget, at four allocations. The Go file handle took six. Timing for the larger retention scans varied across processes, including slower ordinary runs on the direct variant.

The chosen implementation verifies the configured directory with a fresh read-only, close-on-exec descriptor and a lookup of `.`. Linux rejects replacements that are not directories at open. The current segment's basename is checked without following links, using the same device and inode fields as `os.SameFile`. Creation and eviction still use the confined root. Outside Linux, both checks retain the original root implementation.

A second comparison alternated eight pairs within the same process using the same directory, writer, segment and candidate names. Each pair measured 21,000 individual ownership checks and 1,000, 210 and 60 complete scans of 32, 273 and 1,024 files. The table gives medians in microseconds per operation, before and after.

| Operation | Ordinary elapsed | Ordinary CPU | Race elapsed | Race CPU |
| --- | ---: | ---: | ---: | ---: |
| Ownership | 7.28 / 5.32 | 7.58 / 5.40 | 15.10 / 8.02 | 15.61 / 8.26 |
| 32 files | 39.95 / 35.93 | 41.33 / 36.89 | 77.90 / 70.63 | 79.35 / 73.20 |
| 273 files | 277 / 264 | 282 / 271 | 551 / 568 | 554 / 569 |
| 1,024 files | 1,756 / 1,361 | 1,816 / 1,441 | 5,655 / 5,839 | 5,728 / 5,903 |

All sixteen individual comparisons reduced elapsed and CPU time. The ordinary check allocates 354 bytes instead of 906. The race check allocates 368 instead of 920. The larger race scans varied and their elapsed medians rose about 3%. Each candidate still needs fresh metadata. This change targets the two mandatory identity checks on every batch.

| Coverage | Result |
| --- | --- |
| Unit | Passed. Device and inode independently reject a changed parent with and without an open segment. |
| Integration and positive | Passed. Real directory alias, file handles, two open and close pairs, repeated writes after repair and both archive formats. |
| Negative | Passed. A missing segment, substituted regular file, symlink, wrong parent and descriptor exhaustion failed with the expected cause. |
| Stress | Passed. Ten focused 32-worker race runs included directory events, rotation, active and historical reads. |
| Chaos | Passed. Interrupted opens resumed. Permanent errors, moves during a flush or deferred close and parent restoration preserved ownership and acknowledgements. |
| Load | Ten focused race runs completed 65,536 indexed writes and reads in 0.662 to 0.896 seconds. |
| Mutation | All seven explicit Linux faults were detected. The first checks missed two faults because a later check rejected the write. A separate pre-append assertion and unchanged byte count now verify the first check. |

Both retention benchmark targets passed with four allocations. The normal temporary directory measured 5.258 µs and 354 bytes per check. The longer workspace path measured 7.234 µs and 418 bytes. Emulated Linux ARM64 passed all 67 focused results. Windows AMD64, macOS AMD64 and ARM64 and Linux ARM64 compiled and passed vet. Cross-compilation and emulation leave native CI outstanding.

The first six complete 32-worker race suites passed 3,378 results each. The seventh passed 3,377 and failed live indexing at 10.028966238 seconds against ten. Rewind reached 66.03 ms p95. The process group used up to 6.18 GiB without swap during that run, with other processes using an average of 7.44 CPU threads. The series stopped at that failure. Keep the workload and deadlines unchanged.

A separate complete run with CPU, allocation and scheduling profiles passed at 6.712 seconds for live indexing and 21.47 ms p95 for rewind. The sampled allocation cost of writer verification across the store suite fell from roughly 230 to 104 MiB. The trace recorded 0.74 seconds of GC assist waits in the live index. This diagnostic run is separate from the ten-run requirement.

The guide and `make check` passed at 98.1% aggregate coverage. The 4 GiB no-swap mutation run reached the ten-minute timeout in the first stage. Of 384 overlay tests, 49 were still waiting. The two active cases had run for two seconds or less. No generated mutation score is available from that run. Recheck all changes from `0c4783c` after [reducing the build cost](../quality-audit/plan.md).

With the revised probe driver the full set of 392 source faults passed in 466.384 s. Gremlins killed 10 of 10 mutations from `0c4783c`. The separate 32-worker `make check` at `69cde1d` with the driver changes failed only on the live index, which took 11.770 s.

### Reduce copies while reading indexed binary records

In the ownership-check series, the seventh 32-worker race run needed 10.029 seconds for 65,536 writes and reads. The full profile attributed about 90 MiB of allocations to the indexed reader and 0.74 s of GC waits to the combined test. The reader returns a full packet from decoding before appending it to the result. Measure the cost of passing this value and filling an uncommitted output slot, keeping the wire format, record validation, per-file timestamps and offsets exact.

- [x] Compare the current reader, a named result, a temporary slot, a direct output slot and an append inside the decoder on identical inputs. Include complete rewind and a rejected window.
- [x] Reproduce the cost before changing the reader. Require a measured gain on ordinary and race builds. Reject unhelpful prototypes.
- [x] Verify packet, partial read and recovery cases. Require new coverage and mutation checks for any retained change.

| Coverage | Scenario |
| --- | --- |
| Unit | A single validated record with exact timestamps, bytes, lengths and field values. |
| Integration | Read an indexed interval over consecutive rotated archives on disk and compare with complete historical results. |
| Positive | Repeated, empty, metadata-only and varied records, exact and underestimated reservations. |
| Negative | Reject missing bytes, inconsistent fields, corrupt payloads and timestamps, including outside the requested interval. |
| Stress | Decode multiple groups of 1 KiB payloads. Check that earlier results remain unchanged during later reads. |
| Chaos | Corrupt or truncate a section between reads. Preserve exact counts and unaffected packets, and recover after repair. |
| Load | Compare the same 65,536 writes and reads, 25,000-frame rewinds and repeated window decodes. |
| Mutation | Change return ownership, one committed slot, skipped records and validation on nonmatches. |

At `7bf34f4`, each of the five builds passed the focused race tests, including binary truncation, corrupt records, metadata, block retention, repeated history and live reads. The benchmark checked the record count and the first and last timestamps and final payload byte on every iteration with matches. The empty selection returned zero records. Four rounds alternated the order for each build mode. Medians in milliseconds follow. Live includes 65,536 appends and reads. The three block columns cover 1,024 records each. The last two columns cover 25,000 frames.

| Mode | Variant | Live | Reserved | Empty | Cold | Serial rewind | Parallel rewind |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Ordinary | Current | 89.625 | 0.728 | 0.319 | 0.846 | 22.868 | 6.790 |
| Ordinary | Direct slot | 90.661 | 0.702 | 0.338 | 0.681 | 22.655 | 7.193 |
| Ordinary | Append in decoder | 91.070 | 0.655 | 0.263 | 0.706 | 20.083 | 7.176 |
| Ordinary | Named return | 94.940 | 0.680 | 0.292 | 0.817 | 21.855 | 6.864 |
| Ordinary | Temporary | 77.512 | 0.767 | 0.313 | 0.796 | 25.441 | 6.814 |
| Race | Current | 593.114 | 5.255 | 2.515 | 4.469 | 150.957 | 34.117 |
| Race | Direct slot | 569.595 | 4.978 | 2.365 | 4.761 | 125.939 | 36.037 |
| Race | Append in decoder | 602.419 | 4.832 | 2.613 | 4.493 | 146.857 | 36.471 |
| Race | Named return | 603.089 | 5.073 | 2.377 | 3.807 | 128.053 | 33.168 |
| Race | Temporary | 626.273 | 5.123 | 2.368 | 4.801 | 155.304 | 37.560 |

No variant improved the live median in both modes. Keep the current implementation. Unit, integration, positive, negative, stress, recovery and isolated load comparisons passed. Mutation is inapplicable to the discarded code. The concurrent deadline remains open.

## Bound repeated binary metadata work during full race runs

On `5d6a015` the 32-worker series stopped on its first run. 3,457 results passed, and only the live index missed its ten-second budget. It took 11.508 s while rewind reached 3.70 ms p95. The suite used 5.72 CPU threads on average. Other processes used 9.16. Peak recorded memory was 6.16 GiB with no swap.

A complete run with CPU, allocation and execution tracing reproduced the live index miss at 10.231 s. Rewind p95 was 38.04 ms. The trace attributed 1.14 seconds to indexed data reads in the OS and 0.80 seconds to garbage collection assists. The allocation profile sampled 86.10 MiB for the indexed queries, including 64 MiB of frame data. The store process sampled 1,674 MiB overall, including 210 MiB inside the Linux retention lookup callback. The reader must still validate each field, timestamp, checksum and frame against the frozen archive.

- [x] Compare bounded reuse of byte-identical binary metadata against the existing label and clock reuse. Include varying flows, summaries, timestamps, payload bytes and lengths and malformed input. Keep all wire bytes and the exact historical result.
- [x] Compare the reader and writer separately and together. Include the real 65,536-frame workload and the 50,000-frame rotated range. Consider the ordinary and race costs of changing fields and any retained memory.
- [x] Investigate directory-entry checks without trusting cached sizes, symlinks or identity in place of fresh metadata.
- [x] Verify every retained change against independent references, concurrent loads, bounded fault testing and a new ten-run series. Keep all workload sizes and deadlines.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare a reused codec with a fresh one on exact, different and empty fields. |
| Integration | Write real segments and verify multiple concurrent queries and a cold reopen. |
| Positive | Include literal and reconstructed summaries, zones, timestamps and changing payloads. |
| Negative | Reject corrupt records, truncated fields, stale identities, invalid sizes and invalid metadata. |
| Stress | Change one field at a time, alternate unrelated flows, exceed any reuse bound and refill the input storage. |
| Chaos | Interrupt a read, damage a record and recover after the next complete input. |
| Load | Compare ordinary and race builds with 65,536 writes and reads and complete rotated windows. |
| Mutation | Inject stale fields, trusted partial matches and lost error checks. Account for all changed locations. |

The next uncached race suite also exceeded ten seconds for all four byte-order and block-type combinations in the separate PCAPNG whole-second test. Measure the cost of 30,000 section changes and restore both budgets without reducing concurrency or assertions.

### Exact metadata reuse at `b7170be`

The first private reader parsed a bad timestamp before validating all six fields. The exact-field case in `TestBinaryFieldBounds` then reported the wrong error. The corrected build validates every field boundary before parsing the clock when the prefix changes. All six builds passed the focused race suite. Independent reader and writer instances agreed across new addresses, zones, ports, labels, lengths, flags and summary choices. Faults included invalid timestamps, missing fields and an invalid payload following a metadata-only frame.

Each build ran six times in alternating order on the occupied 16-thread Linux host. The reader compared a record prefix of at most 192 bytes after the timestamp. The writer compared individual values before copying an encoded header. Both continued to handle timestamps, checksums and raw bytes on every record. The last two builds compared two byte searches with the existing basename check, then also updated matching directory slots in place. Both made a fresh no-follow metadata lookup for every retained name.

| Measurement | Original | Reader | Writer | Both | Byte searches | Slots |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Live ms | 151.56 | 151.95 | 159.93 | 118.03 | 128.03 | 148.16 |
| Live race ms | 784.90 | 938.57 | 764.01 | 757.62 | 704.74 | 700.09 |
| Advancing rewind ms | 24.52 | 26.17 | 21.83 | 20.36 | — | — |
| Advancing rewind race ms | 95.58 | 139.92 | 99.51 | 124.00 | — | — |
| Repeated write ns | 177.25 | 201.10 | 162.80 | 161.65 | — | — |
| Repeated write race ns | 2518.50 | 2628.50 | 1710.50 | 1930.00 | — | — |
| Changing write ns | 218.60 | 232.85 | 248.85 | 223.90 | — | — |
| Changing write race ns | 2675.50 | 2436.00 | 3186.00 | 3090.50 | — | — |
| Mixed read race µs per 256 | 1156.68 | 1527.30 | 1035.88 | 1419.23 | — | — |
| 273-file scan µs | 302.19 | — | — | — | 325.60 | 292.16 |
| 273-file scan race µs | 662.82 | — | — | — | 483.74 | 474.68 |

Discard both complete metadata caches. The combined build improved median live times but cost more on changing writes and advancing race rewinds. The writer could also keep a large string backing a short label alive across batches. Reusing directory slots increased complexity without reducing allocations. Compare direct field writes and a smaller reader change next. Measure process CPU as well as wall time. The two byte searches need a second comparison because normal and instrumented results disagreed for 273 files.

These were private builds. Unit, integration, positive, negative, stress, fault recovery and isolated load comparisons passed. No production code changed, so mutation of these discarded builds does not apply. Full concurrent qualification remains open.

### Direct binary fields and Linux retention names

At `b7170be` six private comparisons alternated the order of seven ordinary and race builds. The direct writer appended fields individually. The short writer also used a one-byte length for small fields. The address writer appended addresses directly. The reader attempted to match the last literal prefix and kept the ordinary path for reconstructed summaries. The pair combined direct field writes with that reader. The last build changed only the Linux separator tests.

| Measurement | Original | Direct | Short | Address | Reader | Pair | Byte searches |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Live ms | 132.19 | 139.58 | 121.70 | 133.03 | 183.13 | 106.73 | 118.81 |
| Live race ms | 660.01 | 625.62 | 633.15 | 579.29 | 637.32 | 779.98 | 731.41 |
| Live CPU ms | 261.50 | 258.00 | 255.50 | 259.50 | 260.00 | 236.00 | 225.50 |
| Live race CPU ms | 1075.50 | 1024.00 | 1033.50 | 985.50 | 1028.50 | 1081.00 | 1099.50 |
| All writes CPU ms | 372.00 | 390.00 | 421.50 | 386.50 | 416.00 | 401.00 | — |
| All writes race CPU ms | 936.50 | 918.00 | 888.50 | 914.50 | 1010.00 | 989.00 | — |
| All reads CPU ms | 295.00 | — | — | — | 312.00 | 315.00 | — |
| All reads race CPU ms | 710.50 | — | — | — | 812.00 | 896.00 | — |
| 32-file scan µs | 45.23 | — | — | — | — | — | 46.20 |
| 273-file scan µs | 338.43 | — | — | — | — | — | 282.49 |
| 1,024-file scan µs | 1546.72 | — | — | — | — | — | 1576.23 |
| 32-file scan race µs | 85.09 | — | — | — | — | — | 69.53 |
| 273-file scan race µs | 557.27 | — | — | — | — | — | 438.09 |
| 1,024-file scan race µs | 5973.37 | — | — | — | — | — | 5974.23 |

The live result is the median elapsed time for all 65,536 writes and reads with rotation. CPU is total user and system time for the test process. It includes setup. The five fixed write workloads each used 350,000 records in ordinary builds and 75,000 under instrumentation. Read counts were 160 and 100 batches of 256 respectively. Each retention measurement used 125 scans. Compare within the same build mode. Dashes identify comparisons that did not exercise the changed operation.

Keep the existing binary codec. No alternative improved both live times and ordinary codec CPU cost. The writer's private header storage and all reader changes were discarded. Both sets of focused compatibility checks passed. No mutations apply to those discarded variants.

Keep the two single-byte searches in Linux retention. A 273-file scan improved in both modes here, and a 32-file scan used less race time in both sets of measurements. The earlier ordinary 273-file measurement had been slower. At 1,024 files the second comparison showed a small ordinary regression. The number of allocations stayed the same. These measurements do not establish a speedup for the full suite.

The original basename tests passed with a fault that ignored a zero byte at the beginning of a name. Adding leading and embedded zero bytes failed the same fault at the leading byte. The existing tests already cover empty names, dot entries, separators, a trailing zero, raw bytes, literal backslashes and length errors. Keep both path probes in the Linux mutation gate, including the exact failing case for a leading zero. The writer still checks every current entry using the pinned descriptor and `AT_SYMLINK_NOFOLLOW`. The original fault output contained a zero byte from the path and printed the same text for a validation error and the kernel error. Quote the path error and show both cause types so the diagnostic remains readable.

| Coverage | Result for the Linux name check |
| --- | --- |
| Unit, positive, negative | Passed all single-name and rejected-name checks, including the kernel error for an overlong name. |
| Integration, stress, chaos | Passed ten 32-worker focused race runs with real directory handles, notification bursts, replacement, invalid descriptors and restored files. |
| Load | Passed the 32, 273 and 1,024-file scans and all isolated live workloads. The concurrent 10-second deadline remains open. |
| Mutation | All four selected Linux faults failed their intended assertions under the 4 GiB limit. The full comparison remains open. |

### Frame delivery and ordering

The indexed race trace at `5d6a015` included 1.14 seconds inside positional reads. The CPU profile charged 250 ms to reading fields from record buffers and 270 ms to stable sorting across the concurrent store suite. Test the common case of complete records in the current block and chronological results. Keep the 64 KiB buffer, one capacity-limited frame at a time and stable order for out-of-order inputs.

- [x] Compare moving error classification to failed reads and separating block refill from ordinary reads.
- [x] Measure the cost of identifying a chronological window before sorting it, both separately and with the reader changes.
- [x] Keep only demonstrated improvements with the same test limits. Repeat validation on any retained change.

| Coverage | Scenario |
| --- | --- |
| Unit | Request the exact available bytes and the first byte needing a refill. Preserve the capacity and later bytes. |
| Integration | Verify concurrent session queries across actual segment rotations and an independent reopen. |
| Positive | Include increasing times, tied groups and descending records with stable ties. |
| Negative | Truncated headers and records, overflow, malformed lengths and invalid checksums. |
| Stress | Frequent refills, 50,000-frame rewind and output spanning many segments. |
| Chaos | Split and fail a read, restore a damaged segment and recover the correct order. |
| Load | Six ordinary and race comparisons across the 65,536-frame live case, the codec and rotated rewind. |
| Mutation | Detect lost or repeated bytes, unstable sorting and errors mistaken for a clean end. |

### Isolated delivery measurements at `77cf184`

All seven private builds used the same Linux name checks, 64 KiB block limit and test inputs. The complete build combines error classification only on failure, a separate refill when the current block cannot satisfy a read and a forward scan that sorts only on a clock reversal. A separate experiment borrowed complete bodies inside the caller. Rewind with unsorted timestamps still requires a stable sort. Each ordinary and instrumented build ran six trials in varying order inside a 4 GiB scope without swap.

| Measurement | Original | Errors | Refill | Body | Ordering | Errors and refill | All three |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Live ms | 123.86 | 131.81 | 141.29 | 118.41 | 105.30 | 112.91 | 109.15 |
| Live race ms | 675.62 | 781.47 | 649.40 | 671.22 | 737.96 | 658.93 | 620.08 |
| Live CPU ms | 251.50 | 263.50 | 248.50 | 250.50 | 243.50 | 243.50 | 239.00 |
| Live race CPU ms | 1047.00 | 1157.50 | 1070.50 | 1058.50 | 1119.00 | 1033.00 | 998.00 |
| Read CPU ms | 345.50 | 331.00 | 335.50 | 319.50 | 304.50 | 303.00 | 295.00 |
| Read race CPU ms | 688.50 | 753.00 | 833.00 | 893.00 | 846.50 | 744.00 | 689.50 |
| Rotated CPU ms | 920.00 | 957.50 | 945.50 | 950.50 | 966.00 | 936.00 | 881.00 |
| Rotated race CPU ms | 4615.50 | 4501.50 | 4607.50 | 4624.50 | 4699.50 | 4539.50 | 4448.50 |

Each live trial wrote and reread 65,536 1 KiB frames during rotation. CPU time is user plus system time for the whole test process. Reader measurements used 180 batches per workload in ordinary builds and 105 in race builds. Rotated rewind read 50,000 frames per operation, four times each for tied and advancing clocks. All correctness checks and all 84 live trials passed. These are isolated workloads on the occupied host. The ordinary baseline alone ranged from 102 to 169 ms.

The combined build reduced the median live time and total CPU time in both modes. Median elapsed time under race detection fell from 101.66 to 82.03 ms for tied clocks and from 96.26 to 73.69 ms for advancing clocks. The race CPU median for the separate binary reader increased by 1 ms, from 688.5 to 689.5 ms. The ordering change by itself did worse for the instrumented live workload. Keep the combined path for concurrent testing. Drop the duplicate body delivery experiment.

Existing recovery and tie tests still passed after treating a wrapped read failure as clean EOF, returning bare EOF when a body was missing and skipping a window whose first pair was out of order. Add focused checks for every boundary and confirm each fault produces the expected failure before changing the production code.

- [x] Require the underlying read error or a precise corrupt record count, then reopen the complete record.
- [x] Verify stable order after first, last and interior clock reversals with ties.
- [x] Exercise the selected reader under real contention and the bounded mutation gate.

The three new probes failed against the original tests, then each reached its intended assertion on the original implementation. A missing test helper import prevented the first build and was corrected before the comparison. Ten focused 32-worker race runs of the selected build passed. The live case took between 1.07 and 2.60 seconds per run alongside the selected archive tests. Each of six mutations independently produced the required assertion under the 4 GiB guard.

| Full 32-worker race suite | Live index s | Rewind p95 ms | Threads used by other processes | Peak GiB | Result |
| --- | ---: | ---: | ---: | ---: | --- |
| 1 | 7.906 | 14.27 | 9.64 | 5.77 | Passed |
| 2 | 9.692 | 6.30 | 8.01 | 5.46 | Passed |
| 3 | 9.762 | 37.22 | 8.04 | 5.63 | Passed |
| 4 | 10.810 | 7.46 | 8.69 | 5.69 | Failed live index |

The series stopped at the first failure. There was no swap usage. A single diagnostic run with tracing recorded 9.403 s for the live index, 38.34 ms for rewind p95 and 1.19 s of waits for garbage collection on index goroutines. Those waits can overlap. Across the store suite, checking live file handles accounted for part of 55 MiB in file stat allocations. Checking directory paths allocated another 21.5 MiB in the process. The 100,000 individual archive writes used 6.78 CPU seconds during the run. These measurements cannot isolate a single cause of the missed deadline.

| Coverage | Result |
| --- | --- |
| Unit, positive | Passed complete, empty, partial and deferred reads. Ascending windows, ties and each position of the first reversal passed. |
| Integration, stress | Passed live binary rotation, independent cold reopen, interrupted snapshots and the repeated focused race workloads. |
| Negative, chaos | Passed wrapped and short reads at each boundary, damaged records, injected I/O failures and restoration with the shared fault builder. |
| Load | All 84 isolated trials passed. Incomplete under full contention after run four failed. |
| Mutation | All six faults and the subsequent change gate from `77cf184` passed. |

The bounded one-minute binary fuzz tests passed 4,268,540 clock inputs and 4,284,005 summary inputs.

### Metadata allocations and full ring replacement

Keep the error and order changes under test. Measure two additional costs in the same store test process as the missed index deadline. Check the identity of an active segment with a fresh file descriptor stat, and the watched parent with a fresh path stat. Never cache sizes. Keep directory access checks, current file detection, link refusal, watch invalidation and the original diagnostic for a closed file. Measure replacing the oldest full ring slot directly while preserving the caller's eviction storage, age pruning and chronological output.

- [x] Compare each variant against the retained reader on the same synthetic inputs with and without instrumentation.
- [x] Confirm ownership, interruption, invalidation, capacity, age and ordering boundaries on real files and in-memory packets.
- [x] Keep only demonstrated improvements and recheck them against the unchanged full workload.

| Coverage | Scenario |
| --- | --- |
| Unit | Verify the exact identity fields and oldest slot at capacity one, after wrap and during age expiry. |
| Integration | Exercise a fresh writer, directory notifications, real size changes, replacements and active rotation. |
| Positive | Correctly ordered evictions, private names and file handles that still match. |
| Negative | Reject detached, closed, replaced and inaccessible files with the expected cause. |
| Stress | Concurrent ring snapshots, 100,000 writes, many files and saturated queues. |
| Chaos | Interrupt the lookup, swap a watched directory or segment, restore and resume. |
| Load | Six alternating trials of the full ring and writer checks, then uncached 32-worker suites. |
| Mutation | Remove identity checks, fail the interruption or skip an eviction. Preserve full coverage and efficacy. |

The first comparison tested the open file and watched parent independently, together, and alongside a direct replacement in a full ring. Both identity checks together reduced median allocation on one file from 707 to 290 bytes, or 720 to 304 with race instrumentation. Every name still requires a fresh size. The median duration of 48-file scans fell from 65.67 to 60.01 µs in ordinary builds and 88.31 to 74.17 µs in race builds. Ring insertion with caller-owned storage took 48.27 ns instead of 55.01 ns, or 1,311 ns instead of 1,389.5 ns in the race build.

Four controlled edits initially passed the selected tests, including trusting a different device, replacing the stat diagnostic, dropping a one-slot insert and retaining an expired payload. The new assertions caught all four before the implementation changed. A single-attempt lookup then failed both interrupted cases. The Linux checks retry interrupted lookups only, and return the other errors with the original path and operation.

The second comparison alternated the integrated build and `9200b22` six times in each mode under 4 GiB with no swap. Each trial included 350,000 full insertions per strategy, 5,500 checks per file count, the 100,000-write query, and the unchanged 65,536-frame load alongside both concurrent ring tests. The table gives medians. CPU time sums user and system time.

| Measurement | 9200b22 | Integrated |
| --- | ---: | ---: |
| Capacity eviction, ns | 52.37 | 45.36 |
| Capacity eviction with race detector, ns | 1385.50 | 1322.50 |
| Archive identity, µs | 6.26 | 4.89 |
| Archive identity with race detector, µs | 7.78 | 6.19 |
| One listed file, ns | 8276.50 | 7569.00 |
| One listed file with race detector, ns | 12996.50 | 10738.00 |
| 48 listed files, ns | 65243.50 | 60582.50 |
| 48 listed files with race detector, ns | 90519.00 | 80589.00 |
| 100,000 single writes and query, CPU ms | 4326.50 | 4130.50 |
| 100,000 single writes and query with race detector, CPU ms | 8516.00 | 8313.00 |
| Concurrent live index, elapsed ms | 128.55 | 159.18 |
| Concurrent live index with race detector, elapsed ms | 727.37 | 849.71 |
| Concurrent ring and index tests, CPU ms | 566.50 | 575.50 |
| Concurrent ring and index tests with race detector, CPU ms | 5008.00 | 4946.50 |

Allocation for one listed file in the integrated build was 290 bytes or 304 bytes under race instrumentation. Keep the measured per-operation improvements. The mixed index times varied in both comparisons and do not establish a general latency improvement. The ten complete suites remain a separate requirement.

Unit, integration, positive, negative, stress and chaos checks passed with real directory handles, changed device and inode fields, closed files, interruptions and recovery. The queue model compared raw payloads, timestamps, reuse of a nonempty destination and empty slots at capacities one, two and five. It covered wrap, exact age, one nanosecond past the boundary and clock reversal. The focused boundaries passed ten race runs with 32 workers. All ten selected source faults were detected inside the 4 GiB limit.

The mixed race timing rose in both sets of medians, from 717 to 797 ms and 727 to 850 ms. Compare the same binaries with the index running on its own and with the same two competing ring tests. Keep both real directory checks and the ten-second index limit unchanged.

The last comparison rotated all four binaries through six orders. Each standalone process ran the index twice. The ring code does not run during standalone indexing, so its separate build was measured only in the mixed test. All times below are medians.

| Measurement | 9200b22 | Identity prototype | Ring | Integrated |
| --- | ---: | ---: | ---: | ---: |
| Index alone, ms | 103.12 | 105.38 | — | 99.75 |
| Index with ring traffic, ms | 134.99 | 169.54 | 152.08 | 149.90 |
| Whole mixed workload, CPU ms | 579.50 | 561.00 | 547.00 | 548.00 |
| Race index alone, ms | 618.98 | 649.45 | — | 650.98 |
| Race index with ring traffic, ms | 730.09 | 659.06 | 743.71 | 706.01 |
| Whole mixed race workload, CPU ms | 5023.00 | 5027.50 | 4905.00 | 4768.00 |

All 120 index runs passed. The integrated race timings ranged from 585 to 826 ms alone and 631 to 841 ms with competing work. Mixed CPU fell by about 5% in both modes. The slower standalone race result and the slower mixed ordinary result remain in the table. Keep both changes for their direct cost and verify under full contention.

The first full check passed at 98.1% aggregate coverage. Its profile left the failed lookup of an open file untested. Replacing that error with the closed-file error still passed the earlier targeted test. The full source gate also failed because the replaced-directory probe still named the earlier comparison. The probe now removes both identity fields at the new site and still demands the original detached-directory assertion.

The segment check now passes the descriptor to an injectable lookup. The table covers interruptions, denial, bad descriptors, I/O failure, preserved operation and path, and a successful real lookup matching the file's device and inode after recovery. Both lookup helpers reached 100% statement coverage. Eight targeted Linux probes passed, including a wrong descriptor and wrong error. Ten broader focused race runs passed with live indexing between 0.663 and 1.239 s. Six more measurements per mode confirmed exactly five allocations, 290 bytes per listed file check on a one-file directory and 304 bytes with race instrumentation.

The guide and uncached `make check` passed with 32 workers, 98.1% aggregate coverage and 100% coverage of the changed writer identity, retry and ring insertion functions. The 4 GiB no-swap gate detected all 434 source faults in 440.021 s. The installer, release and workspace probes passed. Gremlins killed 29 of 29 generated mutations since `77cf184`, including the preceding record reader changes. None of the 1,879 skipped locations were on changed lines. Native CI, ten complete race suites and HDD qualification are separate gates.

### Ten complete race runs at `fca911a`

Each uncached `make test-race` used 32 workers, a separate 12 GiB scope and no swap. All ten suites passed without a restart. Each live test wrote and reread 65,536 1 KiB frames during rotation. Rewind p95 includes tick, key and view. Other CPU use is the average number of active threads outside the test scope, estimated from the host and scope CPU counters.

| Run | Checks passed | Live index, s | Rewind p95, ms | Peak GiB | Other CPU threads | Result |
| ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 1 | 3519 | 7.764 | 16.42 | 6.43 | 4.37 | Passed |
| 2 | 3519 | 8.792 | 25.06 | 6.05 | 5.15 | Passed |
| 3 | 3519 | 7.794 | 8.97 | 5.55 | 4.55 | Passed |
| 4 | 3519 | 8.266 | 19.46 | 5.9 | 3.08 | Passed |
| 5 | 3519 | 8.334 | 25.63 | 6.05 | 4.03 | Passed |
| 6 | 3519 | 8.167 | 18.10 | 5.74 | 3.38 | Passed |
| 7 | 3519 | 8.470 | 6.89 | 6 | 4.09 | Passed |
| 8 | 3519 | 9.889 | 44.85 | 5.76 | 5.25 | Passed |
| 9 | 3519 | 8.959 | 15.97 | 5.61 | 4.98 | Passed |
| 10 | 3519 | 8.412 | 26.14 | 5.46 | 4.71 | Passed |

The slowest index run left 111 ms of margin. None of these scopes used swap. This verifies the concurrent suite on Linux. The full branch mutation run, native CI and physical HDD tests still have separate acceptance criteria.
