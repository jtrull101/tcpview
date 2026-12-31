# Offline selection dashboard

Summarize all matching indexed frames when the user presses d. Preserve the selection and active flow. Use metadata only and keep the output bounded by protocol count.

- [x] Verify protocol totals, captured and original sizes, missing timestamps and clock jumps.
- [x] Check filtered and flow scopes, empty selections, return navigation and file interruption.
- [x] Measure repeated large inputs, run mutation and standard checks.

Unit and positive cases check exact counts. Negative cases cover zero timestamps and empty selections. Integration uses real capture files. Stress and load exercise repeated multi-page summaries. Chaos modifies the file after indexing and checks recovery. Mutation covers all changed production code.

The independent UDP fixture yields 12,000 frames and 924,000 wire bytes, split between 8,000 frames on port 47808 and 4,000 on port 51000. The stress case includes 100 dashboard openings within ten seconds, preserving the cursor. A partial PCAP record verifies 64 captured bytes against a 1,500-byte original. The stale-file scenario checks the dashboard remains available from indexed metadata while detailed reads fail and recover. Gremlins killed 17 of 17 changed-code mutants against d7e9626.

## Three-million-frame dashboard

- [x] Time dashboard entry through View after a new selection on PCAP and PCAPNG. Verify the selection count, restoration and unchanged source.
- [x] If the 100 ms p95 gate fails, reduce aggregate work and verify all signal counters, totals, time boundaries, malformed and stale files, race, load and mutation coverage.

On Linux at 670b947 the new dashboard check failed at 150.35 ms for PCAPNG and 143.40 ms for PCAP. A single sequential scan still took 141.35 and 143.03 ms. Up to four independent ranges now compute their own protocol maps, counters and timestamps in one pass. The caller handles the final range and merges after all workers finish. Dashboard p95 reached 60.56 and 50.09 ms, then 46.35 and 48.35 ms under four-core affinity. Each trial timed 20 dashboard entries after fresh flow selections, through View. Index creation and terminal transport are outside the measurement.

Serial comparison covered all counters, missing time, nonchronological data and uneven boundaries. Race, headless summary, stale-file recovery, terminal browsing, 50 of 50 selected mutants in a 4 GiB scope and make check passed locally with 97.3% aggregate coverage.

## Alternating TCP and UDP traffic

- [x] Exercise a protocol change on every frame of both three-million-frame terminal workloads. Verify the UDP count, filter, seek, read-only and p95 checks.
- [x] Compare full and filtered totals against serial observations, including empty and unknown protocols.
- [x] Confirm the original TCP-only terminal tests, race, malformed inputs, recovery, mutation and repository checks.

At be98253 the alternating workload measured 83.82 ms PCAP and 83.63 ms PCAPNG dashboard p95. Keep each worker's per-protocol counters in place and copy totals into the result once per protocol. A temporary 524,288-frame benchmark compared four runs per build in alternating order. Mean scan time fell from 10.24 to 8.48 ms with alternating protocols and from 7.53 to 6.70 ms with TCP. The change adds one allocation per distinct protocol per worker. Terminal timings vary with scheduling. The TCP-only PCAP dashboard reached 82.72 ms in this trial, above the previous 66.54 ms measurement. See docs/performance.md for all four results.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Compare arbitrary labels and repeated protocol groups with individual observations | Passed |
| Integration | Compiled terminal on read-only Linux mounts for both formats | Passed |
| Positive | All and selected indices with uneven partitions and returning protocols | Passed |
| Negative | Empty results, empty protocol name, malformed captures | Passed |
| Stress | Three million frames per trial under a 4 GiB ceiling | Passed |
| Chaos | Existing indexed-file replacement and recovery tests | Passed |
| Load | Twenty samples per action across four workloads on the rotational HDD | Passed |
| Mutation | Four selected mutants killed, 1,251 skipped by bounded changed-code run | Passed |

## Summarize complete index blocks

- [x] Reproduce a dense PCAP dashboard miss on two physical Linux cores (2,3) and a 4 GiB no-swap scope. At 05afc1e the 20-sample p95 was 100.445157 ms. Keep all four workloads and the strict 100 ms gate.
- [x] Build immutable totals on rollover and require exact index continuity before reuse. Compare sparse selections, overlapping groups, holes, duplicates, time reversals and missing times against serial totals.
- [x] Verify recovery, race, mutation, both formats on two cores, terminal and repository checks.

The first block-only trial reduced dashboard p95 to 3.70–6.87 ms, but multi-field filtering took 107.29–118.67 ms and dense PCAPNG flow selection took 119.66 ms on the same two cores. Test a per-block index of repeated filter fields including interface identity and wire length. Preserve exact timestamps, payloads, capture lengths and file offsets on the original records.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Complete blocks and repeated views under race detection | Passed |
| Negative | Gaps, duplicate indices and distinct interface fields | Passed |
| Integration, load | Four model and four terminal workloads on two cores | Passed |
| Stress | Three million distinct addresses, identical filtered totals | Passed |
| Chaos | Existing offline read failure and recovery tests | Passed |
| Mutation | Bounded changed-code run killed 21 of 21 selected, 1,252 skipped | Passed |
