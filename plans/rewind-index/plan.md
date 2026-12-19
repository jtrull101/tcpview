# Session rewind index

Retrieve every matching frame after timestamp jumps, including windows that precede a segment filename or follow the next segment timestamp. Limit decoding of narrow windows to the overlapping part of each session file. Retain the legacy directory reader and avoid additional disk files.

- [x] Reproduce missing frames after timestamp regression in both archive formats.
- [x] Record time extrema and byte boundaries for groups of records. Freeze bounds at snapshot creation and discard retired segments.
- [x] Verify unit selection, live writer integration, inclusive timestamps, empty queries, corruption recovery, rotation stress, sustained throughput, mutation and standard gates.

The in-memory index belongs to the session. A file with unknown boundaries needs a conservative full read. Keep historical snapshots isolated from appends and report missing files for incomplete exports.

## Findings

A segment beginning at second 10 contained frames at seconds 0 and 40. The previous reader returned neither frame because it treated the first timestamp and the next segment's filename as bounds. Tests reproduced this in JSONL and binary archives.

Groups of 256 records amortize the cost of storing two timestamps and two offsets. Snapshots copy the group bounds so later writes cannot extend a deferred read. A query spanning disjoint groups reads the intervening bytes too. The writer clears entries on eviction and reconciles against the directory after rotation. A stale reader never prunes the writer's state.

The directory reader reserves filename pruning for unqualified legacy files. See [historical rewind](../historical-rewind/plan.md). A directory reader [rebuilds historical bounds](../historical-index/plan.md) on the first scan after a restart. The current UI limits rewind to the active session.

## Verification on Linux

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Inclusive boundaries, group rollover, stale size and isolated snapshots | Passed |
| Integration | JSONL and binary queries after backward timestamp jumps and rotation | Passed |
| Positive | Middle group isolated from unrelated damage on both sides | Passed |
| Negative | Empty windows and post-snapshot truncation | Passed |
| Stress | 65,536 records with 1 KiB frames across 1 MiB segments | Passed |
| Chaos | Damage to outer groups plus recovery following file repair | Passed |
| Load | Concurrent reads and writes in 1.21 seconds under race instrumentation, plus three indexed binary rate trials | Passed |
| Mutation | 31 of 31 generated mutants killed since 8ce68c5 | Passed |

The integrated binary benchmark processed one million synthetic TCP frames with 1 KiB payloads per trial. Including drain it measured 103,167, 103,098 and 103,424 frames/s. Corresponding model p95 was 4.00, 3.89 and 3.66 ms. No frames were dropped or failed. The benchmark measures index construction alongside live ingestion and rendering. Concurrent rewind reads are exercised separately. It excludes physical NIC capture and terminal painting.

The standard gate passed with 95.8% aggregate coverage. Cross-platform retention under live load remains open.
