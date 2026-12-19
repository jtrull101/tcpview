# Archive burst budget

At c7ab50d on ext4 the million-frame workload received every input, dropped 35,294 archive evictions and drained in 10.071 seconds. The slowest write took 446 ms. UI p95 was 4.64 ms. A single stall duration understates the impact of successive slow writes.

- [x] Reproduce the performance failure at the approved limits.
- [x] Model an 85,294-frame backlog, adding the observed drops to queue capacity as a stress scenario.
- [x] Compare a temporary 100,000-frame, 128 MiB raw buffer candidate with the default. Measure both loss and drain time.
- [x] Preserve capture order when archived, pending and live frames share a timestamp. Reproduce before fixing and check the same window after drain.
- [x] Check interleaved timestamps within one archive segment and equal timestamps in the UI fallback merge.
- [ ] Decide memory policy before changing defaults. A larger queue cannot make an undersized disk faster.
- [ ] Verify queue ordering and limits, writer faults, integration, sustained rate, mutation and standard gates.

## Temporary Go overlay results

The stress variant used 85,294 evictions in TestStorageStallBudget with the writer initially stopped. The candidate also changed ArchiveQueueCapacity to 100,000 and pendingPayloadLimit to 128 MiB. No production settings changed.

| Scenario | Approved | Candidate |
| --- | --- | --- |
| Modeled backlog, 85,294 evictions | 50,000 committed, 35,294 dropped | All committed in order |
| One million TCP frames with 1 KiB payloads | 99,299 frames/s, 35,294 dropped | 103,908 frames/s, zero drops |
| Model response p95 | 4.64 ms | 8.98 ms |
| Slowest batch | 446.05 ms | 14.48 ms |

The separate timed runs saw different storage delays. Only the modeled backlog isolates queue capacity. Raw memory limits exclude metadata, runtime allocations and live frames. The existing 321 ms test passed at the approved defaults.

## Rewind ordering

When timestamps tied, the live ring came before older pending records. Before the fix a 49,999-frame backlog returned frame 50,000 at position 1. Jitter within an archive segment and the fallback UI merge also reordered ties. Preserve the input order at each tier and use stable timestamp sorting. The stress scenario compares the same window before and after the queue drains.

| Coverage | Result |
| --- | --- |
| Unit | Passed for the shared chaos builder and UI merge |
| Integration | Passed with a real archive, queue and ring |
| Positive | Passed for equal and interleaved timestamps |
| Negative | Passed for empty windows, overflow and injected write failures |
| Stress | Passed with 49,999 pending frames and exact accounting for 85,294 evictions |
| Chaos | Passed during paused persistence and after draining |
| Mutation | Passed for three targeted ordering changes and 7/7 generated mutants |
| Load | Incomplete for sustained full archives. See the individual runs below. |

The race, coverage, lint and security gates passed with 95.7% aggregate coverage. Each trial below offered one million synthetic TCP frames including 1 KiB payloads and measured drain time and model response on the workspace filesystem.

| Buffer policy | Frames/s | UI p95 (ms) | Dropped | Slowest batch (ms) |
| --- | ---: | ---: | ---: | ---: |
| Approved | 103638 | 4.40 | 0 | 108 |
| Approved | 90212 | 4.15 | 135593 | 603 |
| Approved | 94208 | 4.45 | 69888 | 416 |
| Candidate | 102431 | 4.58 | 0 | 100 |
| Candidate | 91946 | 4.39 | 0 | 469 |
| Candidate | 103557 | 4.35 | 0 | 35 |
| Approved, metadata only | 104435 | 4.20 | 0 | 227 |
| Approved, metadata only | 103680 | 5.92 | 0 | 180 |
| Approved, metadata only | 104348 | 4.58 | 0 | 36 |

Metadata-only runs used a Go overlay to set ArchiveOptions.MetadataOnly in the test fixture. They diagnose the effect of fewer bytes written. They cannot demonstrate full-payload retention or export. Increasing queue capacity alone missed the required drain rate in one of three trials. Keep the approved defaults while deciding the full-payload storage strategy.
