# Archive burst budget

At c7ab50d on ext4 the million-frame workload received every input, dropped 35,294 archive evictions and drained in 10.071 seconds. The slowest write took 446 ms. UI p95 was 4.64 ms. A single stall duration understates the impact of successive slow writes.

- [x] Reproduce the performance failure at the approved limits.
- [x] Model an 85,294-frame backlog, adding the observed drops to queue capacity as a stress scenario.
- [x] Compare a temporary 100,000-frame, 128 MiB raw buffer candidate with the default. Measure both loss and drain time.
- [x] Preserve capture order when archived, pending and live frames share a timestamp. Reproduce before fixing and check the same window after drain.
- [x] Check interleaved timestamps within one archive segment and equal timestamps in the UI fallback merge.
- [x] Retain the approved defaults. Use the opt-in writer to reduce bytes written.
- [x] Verify queue ordering and limits, writer faults, integration, sustained rate, mutation and standard gates.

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

## Isolated format trial

- [x] Use a temporary Go overlay for a binary record prototype. Keep the repository writer and reader unchanged pending a format decision.
- [x] Compare round trips against legacy JSON lines and reject partial or corrupted frames.
- [x] Measure encoded sizes and three consecutive full-payload trials using the approved memory limits. Count drain time and report every result.

The first overlay stored a sample 1,078-byte frame in 1,206 bytes, down from 1,729 bytes in JSONL. It passed three one-million-frame runs at 103,604, 103,341 and 103,625 frames/s with zero drops. It accepted an out-of-range timestamp and the smaller fixture no longer triggered eviction in the 4 KiB retention test.

The revised overlay used a version marker, length and CRC32C per record, a validated RFC 3339 timestamp with fractional seconds, length-prefixed addresses and text, binary ports, link type and flags, and the original raw bytes. The sample was 1,229 bytes. The reader handled legacy JSONL and trial segments in the same directory. The mixed-format round trip, invalid-year batch, retention, truncated input, byte corruption and rewind ordering tests passed.

| Revised trial | Frames/s including drain | UI p95 (ms) | Dropped | Slowest batch (ms) |
| --- | ---: | ---: | ---: | ---: |
| 1 | 103782 | 4.43 | 0 | 220 |
| 2 | 103783 | 3.52 | 0 | 10 |
| 3 | 103790 | 8.41 | 0 | 99 |

These trials used the existing 50,000-frame queue and 64 MiB raw buffer, synthetic TCP input and the workspace filesystem. Each processed one million frames with 1 KiB payloads. No trial measured physical NIC drops or terminal paint. No trial encountered the 603 ms storage stall observed with JSONL. The trials establish feasibility on this host, with no guarantee across other storage devices.

The unmodified storage suite failed the private-file test because its glob only matched JSONL. The compatibility overlay enumerated every file, required exactly one trial segment and retained all permission assertions. No production source, default or test in the checkout changed for this experiment.

The corrupt-tail UI test also searched only for JSONL. Pointing the isolated test at the trial extension exposed a reader bug. A damaged final record hid earlier verified frames. The revised reader reports corruption, keeps verified frames and stops when the next boundary is unknown. With those two test discovery changes the overlay passed the full race suite. The timed trials preceded this reader-only fix.

| Trial coverage | Evidence |
| --- | --- |
| Unit and positive | Passed. Packet fields and raw bytes round-tripped. |
| Integration | Passed. Legacy and binary segments shared one directory. |
| Negative and chaos | Passed. Checksum mismatch, partial input, damaged tail and storage faults. |
| Stress | Passed. Rotation, retention and pending rewind windows under the race detector. |
| Load | Passed for the three revised writer trials on this host. |
| Mutation | Blocked for the temporary overlay. The production mutation target compares tracked changes and does not exercise the isolated codec. |

A production switch requires a decision on external JSONL consumers. An old binary cannot read or account for new segments when enforcing retention. Keep the current format until the migration policy is decided.

## Opt-in binary writer

The default writer remains JSONL to preserve external consumers. An explicit flag or config option enables binary segments. Both formats share the retention cap and session filtering. No migration, automatic conversion or memory increase.

- [x] Reproduce unavailable binary mode via CLI and storage tests.
- [x] Integrate bounded, checksummed records and mixed-format reading.
- [x] Exercise unit, integration, positive, negative, stress, corruption recovery, sustained load and mutation gates against the integrated path.

| Integrated coverage | Result |
| --- | --- |
| Unit | Passed for flag packing, malformed fields, empty input and maximum body size |
| Integration | Passed for local and remote CLI configuration, mixed segments, session filtering, retention and export |
| Positive | Passed for full packets, link type preservation, IPv6 zones and metadata-only retention |
| Negative | Passed for invalid timestamps, truncated fields, checksum mismatch and oversized records |
| Stress | Passed at 16 MiB and on the first byte over the limit, including private rotating files under a 4 KiB cap |
| Chaos | Passed with a damaged tail during rewind. Valid frames stayed visible, export was blocked, and repair restored export |
| Mutation | Passed with 41/41 generated mutants since 6e9b76a and targeted CLI precedence, missing option and missing payload mutations |

The first mutation run found an equivalent assignment when setting the initial bit in a zero byte. Direct assignment was approved. The other two survivors were caught by checking combined link and metadata flags and the exact error for an incomplete field length. The threshold remained 100%. The integrated checkout passed make check with 95.7% aggregate coverage.

| Integrated load | Frames/s including drain | UI p95 (ms) | Dropped | Slowest batch (ms) |
| --- | ---: | ---: | ---: | ---: |
| Binary 1 | 103828 | 4.29 | 0 | 144 |
| Binary 2 | 103471 | 4.84 | 0 | 28 |
| Binary 3 | 103581 | 4.92 | 0 | 164 |
| Default JSONL | 103479 | 4.86 | 0 | 83 |

All four runs passed with one million synthetic TCP frames carrying 1 KiB each on the workspace filesystem. The deterministic stall tests also passed, including exact loss accounting beyond capacity. Default JSONL remains sensitive to storage latency as earlier trials demonstrate. The opt-in format addresses throughput without changing the approved memory budget. These measurements exclude live NIC input and terminal paint.
