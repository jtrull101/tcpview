# Cancel obsolete rewind reads

Keep one archive window in progress per terminal when the user scrubs, returns to live capture, switches interfaces or exits. A pending export must keep its original complete selection. Keep concurrent readers independent across terminals.

- [x] Reproduce delayed commands reading abandoned windows with the model and an actual archive.
- [x] Cancel the prior request at every transition. Reject obsolete work before it reads, prevent overlapping decodes and retain the existing result identity check.
- [x] Stop canceled reads at file and buffered read boundaries, including indexed, pending and historical snapshots. Never publish partial historical indexes.
- [x] Exercise hot keys, stalled reads, errors and a held export. Check memory limits and verify the newest window.
- [x] Verify throughput, terminal latency, race, mutation, documentation and cross-platform builds.

| Category | Scenario |
| --- | --- |
| Unit | Delayed dispatch, request identity, a single read per model and release on error |
| Integration | Actual session, pending and historical files, plus live capture and export |
| Positive | A newer selection succeeds and the earlier export retains the right packets |
| Negative | Ignore canceled success and failure without reporting a corrupt archive or enabling preview export |
| Stress | Deliver many abandoned commands out of order and leave during a large rewind |
| Chaos | Hold a file read, cancel while blocked, release it and verify an independent read and the next request |
| Load | Exercise large windows in a 4 GiB scope and check terminal p95 and retained records at the target rate |
| Mutation | Bounded changed-line testing and targeted faults for missed cancellation, shared state and stale delivery |

A regular-file read already inside the kernel may finish before the cancellation can take effect. Cancel at the next read boundary and bound concurrent work per terminal. Preserve the original deadline and queue limits.

At `397e429` two test cases each scheduled 100 reads, returned to live capture and dispatched the commands while an export held the original selection. Both the archive and pipeline paths reread 100,000 abandoned frames each with a 1 KiB payload. The 4 GiB no-swap test process allocated about 303 MB across the two concurrent cases during command execution. This records cumulative allocation, not peak resident memory.

The same probe after cancellation returned no obsolete frames in 200 dispatches. Concurrent allocation deltas were 1,496 and 200 bytes. The archived and buffered tests also cover actual pending exports with four combinations of format and pipeline. Ten focused race runs passed, including a blocked file read, an obsolete queue entry, late success, late error and a newer request.

On the rotational workspace drive with 4 GiB and swap disabled, 100 abandoned requests returned no data. Key through model view p95 was 31.87 µs. During a real PTY export the previous and next window keys responded in 16.27 and 16.53 ms, with live capture back in 16.57 ms. The test verified all 1,000,000 exported frames after shutdown. These arrow times measure feedback. They exclude waiting for a new full window.

The first bounded mutation run killed 13 of 15 generated mutations. The two survivors allowed unnecessary reads when no archive was enabled or the current window was already cached. Added a table for those two views and the return to live capture, including a check that all three refresh without any queued read. All 15 selected mutations and five explicit faults then failed as expected. The changed-line run skipped 1,455 outside this change. The full PR still has a separate PCAPNG option tracker decision open.

Rewind preview key through model view p95 was 1.33, 3.72 and 25.50 ms at 50,001, 125,001 and 1,000,001 pending records. The three one-million-frame terminal workloads lost no records. Revisiting 50,000 complete indexed rows took 33.72 ms p95. A complete recent snapshot took 99.39 ms in JSONL and 33.67 ms in binary. JSONL has little margin on this host.

The four full-retention HDD trials reopened and verified every payload, with no archive losses or final backlog. Each timing includes shutdown and the final file and directory sync. Physical adapters were outside the isolated Linux loopback tests.

| HDD workload | Records | Frames/s | Ready snapshot p95 | Other checks |
| --- | ---: | ---: | ---: | --- |
| Concurrent exports | 6,000,000 | 100,945 | 33.41 ms | 20 exports, 521,541 packets, 16.68 ms feedback p95 |
| Uncontended | 6,000,000 | 103,250 | 33.61 ms | 79 live rewind queries |
| Uncontended endurance | 30,000,000 | 104,586 | 48.75 ms | 399 live rewind queries |
| Competing writer | 30,000,000 | 102,513 | 48.89 ms | 399 live rewind queries, all 400 competing syncs |

The 1 GiB rolling test acknowledged 30,000,000 records at 104,954/s without loss. It completed all 400 competing syncs and 399 live queries, with 32.76 ms snapshot p95. Sequences 29,064,268 to 29,999,999 reopened successfully. The cap retained 935,732 records in 1,071,308,983 bytes. This checks the retained tail only.

A separate filter probe isolated a 119.43 ms Enter-to-view p95 for all TCP packets in the full one-million-frame window. That result remains above the 100 ms budget. The faster rewind keys measure a different action.

## Local verification on Linux

| Coverage | Result |
| --- | --- |
| Unit | Passed delayed dispatch, local cache hits, cancellation and independent snapshot ownership |
| Integration | Passed real HDD archives and terminal, complete PCAPNG export, static libpcap build and read-only browsing |
| Positive | Passed reload of the latest timestamp with an earlier export intact |
| Negative | Passed obsolete error and success, canceled prefix and queued requests |
| Stress | Passed 100 reverse dispatches and a preview with 1,000,001 pending frames |
| Chaos | Passed blocked file, queued replacement, late failure, release and recovery |
| Load | Passed all 102 million HDD inputs. Separate one-million-frame retention tests exceeded 104,900/s. Slowest of 64 offline action p95 measurements was 40.30 ms |
| Mutation | Passed 15 generated and five explicit faults for this change. Full PR gate blocked by the separate option tracker decision |

Strict documentation and `make check` passed with 97.8% aggregate coverage, 97.9% in storage and 99.3% in UI. Ten consecutive full `make test-race` runs passed uncached across all eight packages with 32 workers. The Windows amd64 binary, vet and both sets of eight test programs passed cross-compilation. The macOS amd64 and arm64 storage, filter and export test programs and vet passed cross-checks. Native Windows and macOS CI remain pending. The documentation theme warning and 11 uncalled module advisories remain tracked separately.
