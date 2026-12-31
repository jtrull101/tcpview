# Responsive display filters on large rewind windows

Apply a new filter to one million stored 1 KiB payloads with a 100 ms p95 budget through a full terminal frame. Keep the complete result available to detail and export. Filter edits must never change an export already in progress.

- [x] Measure the one-million-frame case with real indexed HDD history and the current filter path.
- [x] Add a PTY trial with full, sparse, dense, empty, compound and cleared selections under 4 GiB with swap off. Verify the actual count in each response.
- [x] Preserve the complete snapshot while lowering the amount of packet data copied per filter. Reuse the existing bounded scan and keep capture order.
- [x] Verify packet identity, partial selections, paging, invalid input, held export, injected faults and concurrent readers.
- [x] Recheck terminal capture, read-only offline browsing, lint, race tests, changed-line mutation and cross-compilation.
- [ ] Verify the combined full-retention workload, repository-wide mutation gate and hosted platform checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Select exact matches, identify matches across worker boundaries and preserve packet identity |
| Integration | Rotational archive with indexed binary reads, real terminal and PCAPNG export |
| Positive | Verify chronological ties, first and last match, detail and the exported order |
| Negative | Empty match, metadata-only data, malformed filter and canceled input |
| Stress | Dense and sparse interleaved matches on one million frames |
| Chaos | Inject a delayed or failed export while switching filters and verify recovery |
| Load | Measure 20 independent observations per response under 4 GiB without swap, plus the live capture trials |
| Mutation | Run bounded changed-line mutation and explicit faults for stable ordering and frozen selections |

On the initial HDD fixture, applying `proto=tcp` to the ten-second window took 119.43 ms p95 from Enter through the model view. The compound query took 74.78 ms, zero matches 59.81 ms and clearing the filter 4.41 ms. These 20 observations per expression exclude terminal transport. The acceptance test must include it.

Keep the same rate, payload size, queue limits and latency bound. The HDD test uses synthetic traffic. Physical adapter and independent-host trials remain separate.

## Terminal reproduction and fix

The PTY trial ran on the rotational workspace disk under a 4 GiB limit without swap. The test uses one million TCP records with 1 KiB payloads and a second capture interface every hundredth frame. Each query changes the displayed count. The timer ends on the final cursor command after the new count appears. The six expressions produce four distinct counts. Each number below is the p95 of 20 independent edits in milliseconds.

| Selection | Matches | Initial | Contiguous ranges | Indexed selection | One metadata check per selection |
| --- | ---: | ---: | ---: | ---: | ---: |
| Sparse interface | 10,000 | 67.21 | 33.71 | 33.70 | 17.50 |
| All TCP | 1,000,000 | 183.22 | 17.38 | 33.57 | 17.34 |
| Dense interface | 990,000 | 83.90 | 133.23 | 50.70 | 17.31 |
| Compound | 1,000,000 | 182.37 | 117.35 | 150.33 | 33.64 |
| No matches | 0 | 66.97 | 33.95 | 50.71 | 17.36 |
| Clear | 1,000,000 | 17.46 | 17.33 | 17.44 | 17.33 |

The initial tests also found that zero matches retained a full-window packet allocation and that every selected packet was copied. Borrowing contiguous slices alone left a long copy for interleaved captures. An index keeps packet identity across the four scan workers, rendered pages, resize, detail and both passes of the exporter. The export can retain the backing window even when only a few packets match.

A CPU profile of the indexed version measured 6.37 of 12.21 sampled CPU seconds in the export eligibility check. It rescanned up to one million records during every redraw, including edits before Enter. The fixed selection stores whether any match is metadata-only. The model continues to check for loading, failed reads and missing ranges on each view.

Ten focused race runs passed across the editor, export, metadata and snapshot paths. The stalled-writer test switched to the opposite interface before releasing the export. It checked all 257 original matches in order across a page boundary and then all 257 new matches. An unavailable directory produced no file. The next export succeeded.

### Repeatability

Three consecutive rotational PTY trials each tested 20 submissions for each of six expressions. The slowest of the 18 p95 results was 33.85 ms for the compound expression. The [performance guide](../../docs/performance.md#filter-a-million-archived-frames) lists the worst observed p95 per expression. One million frames reached the independent PCAPNG reader in order after an export with concurrent navigation and live input. Its feedback took 16.28 ms, returning to live took 15.63 ms and quit feedback took 16.22 ms.

A separate model probe measured 10.97 ms p95 for all TCP matches and 17.36 ms for the compound query. The former allocated 8,097,410 bytes per submission, including the view. On this host a full extra copy of a million packet structs would require 192,000,000 bytes before counting payloads. These are cumulative allocation measurements.

At 32 concurrent terminals the highest navigation p95 was 41.67 ms. Waiting queues of 50,001, 125,001 and 1,000,001 frames produced preview p95 of 1.42, 4.96 and 40.80 ms. The separate million-frame terminal trials lost no records. Completed recent windows took 83.04 ms p95 in JSONL and 33.56 ms in binary. The 50,000-row rewind took 33.61 ms.

### Adjacent windows during export

The separate export test returns to live before the previous full window is delivered. A pending export may retain the entire source of a sparse match. Check the live memory cost when the user waits for two more complete ten-second windows before that export finishes.

- [x] Probe three consecutive million-frame windows on the rotational fixture, with a pending selection from the first. Validate the timestamp range of each window and the exported bytes.
- [x] Measure memory after each delivery and while the next read and the old export are both outstanding. Record any limit separately from the filter response times.

In an 8 GiB scope with forced garbage collection, three adjacent indexed windows contained the expected million frames each. The export held the initial unfiltered selection and the independent reader verified all one million output packets. Heap use reached 4,090,873,584 bytes with a pending export, the previously loaded window and the queued result. It fell to 2,736,624,128 bytes after the second navigation result was applied. In the normal 4 GiB no-swap test the kernel killed the test process before that second delivery. The memory group reported 4,170,676 KiB anonymous resident memory at termination. The temporary capture directory was removed. This failure also affects unfiltered exports.

## Local checks against `2484c33`

| Coverage | Result |
| --- | --- |
| Unit | Passed contiguous storage, offsets, packet identity and metadata eligibility |
| Integration | Passed read-only PCAP and both PCAPNG byte orders in a Linux terminal, indexed HDD, PCAPNG replay and static build |
| Positive | Passed first and last match, detail, page boundaries and stable export order |
| Negative | Passed empty, invalid, canceled and metadata-only selections |
| Stress | Passed million-frame filters and 32 simultaneous navigation cases. Failed three complete adjacent windows with a held export under 4 GiB |
| Chaos | Passed blocked and failed exports, filter replacement and recovery |
| Load | Passed three filter runs. All 64 offline action measurements were below 38.44 ms p95. Both million-frame TCP retention runs exceeded 104,900/s with zero losses |
| Mutation | Passed 33 of 33 selected changes plus five selection faults and two Make recipe faults. Separate full diff still blocked by a PCAPNG option array |

Strict documentation and `make check` passed at 97.8% aggregate coverage. All ten full uncached race runs passed with 32 workers. Windows amd64 cross-builds and scoped macOS amd64 and arm64 test builds passed. Native execution remains pending. The Material support warning and 11 indirect advisories with no affected calls remain open.

## Follow-up with decoded TCP summaries

The [rewind memory fix](../rewind-memory/plan.md) passed three consecutive trials with a held export, a full archive queue and four complete moves between three windows. It replaces the previous window as soon as the selection changes. The exporter retains the original immutable packets.

The terminal tests now include full summaries from the TCP decoder. All 360 submissions passed, with a worst p95 of 34.23 ms across the 18 groups. Editor entry stayed below 17.41 ms p95. Navigation stayed below 39.07 ms p95 across 32 simultaneous sessions. A delayed export preserved the original million records and passed independent verification after exit.

The three pairs of recent-snapshot trials achieved at least 104,805 frames/s including shutdown. The slowest complete snapshot p95 reached 83.13 ms in JSONL and 33.68 ms in binary. The separate 50,000-row rewind reached 33.76 ms. All timings are rounded up to hundredths of a millisecond.
