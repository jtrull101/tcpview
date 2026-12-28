# Stabilize indexed lookup under contention

The [first race run after restart](../rewind-memory/plan.md#indexed-load-under-the-race-detector) failed after 11.149 s. The test writes 64 batches of 1,024 1 KiB packets, with concurrent reads from frozen snapshots. Keep the original ten-second limit and all live and historical retention assertions. Compare the entire package and full suite, as the isolated test is already fast.

- [x] Reproduce the failure and compare the previous reader against the joined-window reader.
- [x] Profile the 32-worker suite. Check both allocation and CPU costs.
- [x] Remove per-check notification buffer allocations without caching file sizes or directory identities across invalidations.
- [x] Test detachment and order across ring wraparound and eliminate per-packet snapshot copying overhead.
- [x] Replace both fixed delays. Drive concurrent readers from write progress and check actual observation counts and rotation.
- [ ] Check the full race and coverage workloads, all deadlines, bounded mutations and ten repeated runs.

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
- [ ] Verify the same mixed workload under full repository concurrency after addressing the measured source of pressure.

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
- [ ] Verify 16,000 concurrent reads, the 32-worker suite, RAM bounds and both capture profiles without reducing the workload.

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
