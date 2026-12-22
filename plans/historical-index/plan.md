# Historical index

Rebuild session-qualified record groups on the first directory scan and reuse them for later queries. Preserve legacy pruning and active session behavior. Keep metadata only in memory. Validate identity, size and modification time before reuse. Discard damaged scans and evicted entries.

- [x] Verify narrow reads of JSONL and binary segments after restart.
- [x] Test byte offsets, mutation, damaged inputs, replacement and concurrent queries.
- [x] Measure repeated reads across rotations and run standard gates.

Coverage includes unit group bounds, positive and negative windows, real files, corruption and repair, concurrent readers, sustained load and changed-code mutation. No disk sidecars or payload cache.

The directory reader rebuilds bounds while decoding a segment. Each snapshot retains its own file generation, identified by file identity, size and modification time. Before publishing or using offsets, the reader rechecks the directory entry. Same-size edits that also preserve the original modification time and file identity cannot be distinguished by these checks. The cache belongs to one reader and disappears when it is released.

On Linux with the race detector, 32,768 reverse-ordered binary records with 1 KiB payloads took 837 ms to scan. The next 64 concurrent single-frame windows finished in 88.5 ms together. These are store timings and exclude terminal rendering.

Linux passed the writer offset comparisons, exact windows, short reads, file replacement, eviction, concurrent load, corruption and recovery. A surviving mutant showed that a partial scan could hide a warning on later queries. The repeated-warning regression killed it. All 19 changed-code mutants passed against 39e8418. The standard gate passed with 95.7% aggregate coverage.
