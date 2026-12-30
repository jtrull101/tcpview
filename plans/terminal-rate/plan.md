# Terminal rate verification

Measure from the scheduled keyboard arrival to the corresponding view and final cursor command reaching a private Linux pseudo-terminal. Include the real Bubble Tea input parser, model, render cadence, terminal writes and capture shutdown. No physical NIC or monitor is involved.

- [x] Reproduce the event-loop panic with a non-comparable source. Preserve rejection of stale packet and error channels.
- [x] Verify marker detection across fragmented writes and unrelated redraws.
- [x] Exercise real keypresses and shutdown on a private terminal.
- [x] Use the same one million synthetic TCP frames, 1 KiB payloads, binary archive, indexing, 100,000 frames/s minimum including drain, zero errors and p95 below 100 ms.
- [x] Run race and mutation checks and record every measured trial.

Keep the existing model latency benchmark. Compare live-to-help and help-to-live independently to expose asymmetric rendering delays.

## Implementation and coverage

The private 140 × 40 terminal uses Linux PTY ioctls from the already pinned golang.org/x/sys v0.45.0 module. The module is now a direct test dependency. Each test allocates its own controller and terminal, drives the same alternate screen renderer as the CLI, and waits on bytes read from the PTY. The renderer finishes each frame with a cursor positioning command. Header text alone does not stop the timer.

The first real event-loop trial panicked during source comparison. A callback field made the value source non-comparable. The unit test reproduced the panic. The model now compares the source's stable packet and error channels. Messages from replaced or detached streams are rejected. An initial parser check also failed on a full-width table. The reader now buffers an entire screen and rejects truncated output.

| Category | Scenario | Result |
| --- | --- | --- |
| Unit | Fragments, unrelated frames, literal H and terminal cursor boundaries | Passed |
| Integration | Private Linux PTY and real Bubble Tea keyboard input, rendering and quit | Passed |
| Positive | Current value source with a callback field and repeated view changes | Passed |
| Negative | Detached and stale packet or error channels, incomplete frames | Passed |
| Stress | 1,000 unrelated redraws, oversized input and full-width tables | Passed |
| Chaos | Source error rendered followed by resumed packet delivery and successful shutdown | Passed |
| Mutation | Five generated source-routing mutants and two explicit frame detection faults | Passed |

The model and PTY benchmarks share the same scheduled traffic generator. Timing includes the final queue and ring flush, with the startup screen outside the timed interval. An initial successful run reached 103,359 frames/s with help p95 16.59 ms and live p95 16.64 ms. No archive drops or failed writes occurred.

## Load results

Three consecutive runs of `make performance-terminal` passed. Each delivered one million synthetic TCP frames, opened help 47 times and returned to live capture 47 times. There were no source errors, archive drops, failed writes or pending frames at shutdown.

| Run | Frames/s including shutdown | Help p95 | Live p95 |
| --- | ---: | ---: | ---: |
| 1 | 103,450 | 16.96 ms | 18.38 ms |
| 2 | 103,381 | 17.01 ms | 17.60 ms |
| 3 | 103,421 | 17.11 ms | 17.23 ms |

The model-only binary regression check passed at 103,429 frames/s with 4.15 ms p95. The standard gate passed with 95.8% aggregate coverage. This evidence covers terminal output on Linux, excluding physical NIC ingestion, graphical terminal paint and other operating systems.

## Packet inspection during capture

- [x] Reproduce a 1 KiB detail view overflowing the benchmark terminal.
- [x] Limit formatting to visible lines, retain byte offsets and support arrows, pages and first/last navigation.
- [x] Verify live inspection and return to capture with the same million-frame Linux PTY budget.

Unit and positive checks compare visible metadata and exact byte offsets. Negative and stress cases cover empty data, short terminals and maximum offline payloads. Integration and load use live loopback and PTY responses. Chaos exercises resize and source failure. Mutation covers new navigation and formatting.

- [ ] Establish why one default-storage inspection run lost archive evictions under host I/O pressure and verify sustained repeatability.

The regression produced 78 lines at height 40. Render only visible hex lines and use absolute offsets. Tests cover one-line resize and recovery, a partial last line and 100 navigation cycles over 16 MiB. An initial mutation run exposed a missing second-page assertion and an unbounded mutated loop. The chunk iterator and exact row tests passed 26 of 26 generated mutants.

The inspection benchmark schedules Enter after the first table refresh. It measures through the first hex row and final terminal cursor command, and separately measures Enter back to the live table. The same rate, latency, loss and shutdown gates apply. Each passing trial measured 47 transitions each way for one million 1 KiB payloads.

| Trial | Frames/s | Open p95 ms | Live p95 ms | Archive drops |
| --- | ---: | ---: | ---: | ---: |
| JSONL inspection before chunk iteration | 102207 | 16.56 | 16.25 | 0 |
| JSONL inspection after chunk iteration | unavailable | unavailable | unavailable | 34620 |
| Binary inspection | 102355 | 16.69 | 16.74 | 0 |
| JSONL inspection with diagnostic logging | 102811 | 16.04 | 16.11 | 0 |
| JSONL help | 103057 | 16.47 | 16.49 | 0 |
| Binary history help | 102134 | 16.57 | 16.62 | 0 |
| Synthetic TCP help | 103434 | 17.09 | 17.01 | 0 |

The failed run reported no failed writes. Shutdown surfaced the archive loss before the latency report. The harness now prints the report before failing. Linux full I/O pressure averaged 33.58% over ten seconds shortly after the failure. Similar host pressure also occurred around successful trials, so causation remains unproven. Keep the approved buffer limits and all failures visible.

## Pending archive storage

- [x] Measure the existing queue and reproduce pending metadata growth beyond the frame budget.
- [x] Share one fixed packet buffer between the archive writer and pending rewind reads. Keep the 50,000-slot channel, 128-frame in-flight maximum and 64 MiB raw byte limit.
- [x] Check wraparound, oldest-first reads, rejected frames, failure recovery and race safety. Compare benchmark allocations and run the inspection load and mutation gates.

Unit and integration verify ordering across the buffer boundary with a disk reader. Negative, stress and chaos scenarios hold a writer and inject failures at capacity. Load compares the synthetic queue benchmark and real PTY. Mutation targets the capture pipeline. A lower allocation cost does not establish the cause of the previous loss.

At 6f64917 the growing pending slice reached 60,994 slots at queue capacity in addition to the buffered packet channel. One fixed array now holds 50,128 packets. The single producer sends slot addresses and the writer clears slots after commit. The no-archive path allocates no pending slots. The race suite verified ordering through wraparound, the exact capacity, byte limits and injected failures. All 15 generated mutants were killed.

| Benchmark | Before | Fixed pending storage |
| --- | ---: | ---: |
| Half backlog, bytes allocated per 128 frames | 138912 | 24576 |
| Half backlog, ns per 128 frames | 77624 | 33907 |
| 50000 frames archived, bytes allocated | 87107510 | 41047602 |
| Archive frames/s | 238216 | 261352 |

Three JSONL inspection trials sustained 92,511, 89,912 and 102,366 frames/s including shutdown. All received one million frames. The first took 10.81 seconds despite no losses and the second dropped 34,551 archive evictions. Worst inspection p95 stayed below 17 ms. Binary inspection and history sustained 102,702 and 102,722 frames/s with zero drops. The portable binary retention test reached 104,451 frames/s. Allocation improvements alone did not fix storage pressure. Load coverage remains incomplete.

### Final ring batching and failure diagnostics

The next three default JSONL trials processed input and interactions in 9.55, 9.54 and 9.54 seconds. Including shutdown they achieved 104,076, 104,131 and 85,926 frames/s. The third dropped 34,600 archive evictions. The slowest p95 stayed below 17 ms. Binary inspection achieved 104,126 frames/s and portable retention achieved 104,979 frames/s.

One historical query found zero copies at query 3 pass 0. Exiting the test before keyboard shutdown also raced temporary directory removal. The harness now waits for drain and joins verification and shutdown errors. An injected failed lookup verified the failure and final counters remained visible and no capture directory survived teardown. A real history run achieved 103,837 frames/s with no drops. The earlier missed record remains unresolved because its drain counters were unavailable. Keep the failure in the load assessment.

### Reuse eviction storage

- [x] Profile append, flush and retention under live inspection.
- [x] Reuse one caller-owned packet slot for the usual capacity eviction. Preserve ordered growth for age pruning.
- [ ] Verify unit, positive and negative cases for reuse, prefix preservation and overflow. Exercise pipeline integration, queue stress, stalled storage chaos, sustained inspection load and changed-line mutation.

A temporary Go overlay timed writer stages without recording packet contents. JSONL inspection reached 104,151, 104,056 and 102,523 frames/s, and binary inspection reached 104,091. The historical read run reached 97,514 frames/s with 32,027 drops and one missing sample. Several retention checks took over 100 ms, peaking at 252 ms. The timing includes file enumeration, index pruning and deletion. It does not isolate any one operation.

After reusing the eviction slot, BenchmarkPipelineBacklog measured zero allocations per 128 frames. Pipeline race and stalled-writer tests passed. Uninstrumented history passed at 102,568 frames/s with no loss. JSONL inspection reached 100,368 frames/s and 16.36 ms p95 but dropped 15,106 archive records. Keep load coverage open.

Four Go overlay mutants were killed (phantom Add eviction, missing age eviction, discarded caller storage, spurious pipeline eviction). Gremlins generated no mutants for these changed assignments. The 100% thresholds remain unchanged.

### Sustained retention

- [x] Isolate directory scan, pruning, unlink and final close with temporary timing overlays.
- [x] Reproduce the fixed PTY timeout when offering six million frames.
- [ ] Verify original and sustained workloads with unchanged rate, loss and latency gates.
- [x] Test bounded overlap of final close with writing before changing production code.

Instrumented short history, JSONL inspection and history passed at 104,119, 104,074 and 104,348 frames/s. Extended trials all terminated at the fixed 20-second harness deadline. In partial history 534 final closes consumed 5.26 seconds, peaking at 359 ms. Opening, locking and unlinking together consumed 32 ms. Scans above 3 ms accounted for 138 ms including 41 microseconds of index pruning.

Run `make performance-sustained` on Linux for the three six-million-frame workloads. Each trial runs in a separate private network namespace on the workspace filesystem and has a 60-second budget including shutdown. The PTY and generator have a further 10 seconds for failure handling, matching the margin in the original 10-second workload. All trials run even if one fails. Each requires 100,000 frames/s, 1 KiB payloads, p95 under 100 ms and zero loss.

| Workload | Frames/s | Worst p95 ms | Archive drops |
|---|---:|---:|---:|
| Binary history | 104,883 | 17.99 | 196,938 |
| JSONL detail | 103,832 | 17.85 | 699,102 |
| Binary detail | 104,876 | 16.39 | 0 |

History missed sample 34. A temporary Unix overlay unlinked synchronously, then closed at most one removed file in the background and collected its error before the next deletion or shutdown. History and binary detail passed with no drops. JSONL still dropped 710,026 records. A single comparison under variable disk contention does not warrant changing production error timing.

The original million-frame PTY workload passed at 104,868 frames/s with zero drops. Injecting a zero PTY deadline through a Go overlay failed on the first render. The new target exercises existing integration, stress and load checks. Unit coverage of the test-only duration constants is inapplicable. Retain the failed load result until all workloads pass.

### Terminal shutdown under output backpressure

- [x] Reproduce the blocked shutdown during sustained capture and inspect the timeout stack.
- [x] Drain unmeasured rendering while waiting for exit and join the reader at shutdown.
- [ ] Verify idle and saturated terminals, error propagation and the sustained load gate.

A four-run history comparison started with the background-close overlay. That trial timed out after ten minutes. The harness was waiting for exit while the renderer held its mutex in a PTY write. Both synchronous trials dropped records (2,001 and 227,587), as did the last overlay trial (116,698). Keep synchronous close and its existing error contract.

Idle, 1 MiB output, shutdown error, expired deadline and source recovery PTY tests passed three race-enabled repetitions. Dropping the shutdown error via a Go overlay failed both output cases. All three sustained workloads terminated normally with measurements. Binary history, JSONL detail and binary detail reached 104,139, 103,504 and 104,891 frames/s, with respective archive losses of 4,326, 838,282 and 15,940. Worst p95 was 18.40 ms. The loss gate failed for all three. Running make check or mutation during workspace benchmarks picked up generated Go files. Both gates passed after benchmark teardown.

### Keep compiler files out of the capture directory

- [x] Reproduce architecture and format failures against temporary Go build sources under internal.
- [x] Verify compiler and test process directories separately for standard, profiled and isolated loopback runs.
- [x] Exercise parallel make expansions, a live run alongside package placement, mutation and make check.

Use the workspace filesystem for fixture I/O and preserve the caller's build environment. Keep the architecture and formatting gates intact.

All 13 make expansions initially failed the directory test. Applying TMPDIR through Go's test executor kept runtime data on the same disk while leaving compiler settings intact. Package placement passed during a million-frame live run (104,115 frames/s, zero drops). The profile target reached 104,894 frames/s with no drops. Both SSH replay and interruption tests passed. Two Makefile mutations were caught. Gremlins found no production changes. make check passed at 96.3%.

### Sustained backlog measurements

A temporary Go overlay sampled queue counters every 10,000 input frames. One instrumented set passed all three six-million-frame trials with worst p95 18.49 ms and peak sampled pending counts of 340 (history), 8,140 (JSONL) and 1,601 (binary). Uninstrumented history then dropped 341,675 and missed query 18, JSONL dropped 662,176 and binary dropped none. All exceeded 104,000 input frames/s with p95 below 18 ms.

Two further instrumented JSONL trials dropped 197,291 and 220,434 frames. Each loss episode reached 50,128 pending frames including the in-flight batch and 53,436,448 raw bytes, below the 64 MiB limit. The pending count stayed above 4,096 for roughly 10.1 and 14.6 seconds, respectively, through the last sample in the first run. Pending plus cumulative drops reached 245,746 and 266,502 in the affected intervals. A 200,000 frame queue would still overflow at those observed service rates. Keep the current bounds and investigate sustained write throughput.

### Remove per-record encoder allocations

- [x] Confirm the JSON encoder argument escapes to the heap and measure the 50,000-frame archive benchmark.
- [x] Reuse an input slot under the writer lock and release references on both success and failure.
- [ ] Verify byte compatibility, ownership, invalid timestamps, rotation, injected I/O faults, queue stress, throughput, mutation and standard checks.

CPU profiling attributed 28.5% of sampled time to encoding. Go escape analysis moved the packet argument of encode to the heap. Before changes BenchmarkPipelineArchive reported 69,894 allocations and 31,082,136 bytes per batch at 212,211 frames/s.

The isolated 1 KiB IPv4 encoder benchmark went from one allocation and 192 bytes for JSONL and three allocations and 200 bytes for binary to zero in both cases. Scoped IPv6 addresses can grow beyond the stack buffers. BenchmarkPipelineArchive measured 25,341 allocations and 22,175,440 bytes at 274,957 frames/s after the change. These are individual observations and do not establish a sustained speedup.

JSONL byte comparisons, encoder recovery after invalid timestamps, binary IPv4, IPv6, scoped and mapped address checks, metadata rotation, pipeline stress, storage faults and stall tests passed. One Gremlins mutation and four targeted assignment mutations were killed. Make check passed at 96.3% aggregate coverage.

Six-million-frame runs reached 104,714 frames/s for binary history and 104,884 for binary inspection, both lossless. JSONL reached 104,164 input frames/s but dropped 591,873 archive records. All p95 values were under 18 ms. Keep load acceptance open.

### Verify persisted loopback payloads

- [x] Inject a one-byte payload change after sequence validation and confirm the original benchmark misses it.
- [x] Reopen the session after shutdown in bounded timestamp windows, verifying UDP payloads and a contiguous retained suffix through the last datagram.
- [ ] Verify normal retention, empty or damaged archives, gaps, duplicates, truncated frames, missing tail, injection, timing boundaries, sustained load and standard gates.

The original binary inspection trial accepted an altered first payload byte on the final datagram at 104,119 frames/s with zero reported loss. The same injection now fails at sequence 999,999. The reader uses a fresh directory snapshot after measured shutdown and checks a contiguous suffix in 100 ms windows. It checks the full 1 KiB fixture payload, excluding link and transport headers. Disk size and rotation checks cover both formats.

One-million-frame JSONL detail, binary detail and history trials verified 610,900, 863,240 and 107,615 retained datagrams. The six-million-frame binary detail trial passed at 104,893 frames/s with worst p95 16.43 ms and verified 857,824 retained datagrams. Sustained history lost 97,993 records and JSONL lost 629,803. Both failed before readback. Unit boundaries, equal timestamps, damaged data, missing or duplicate frames, injected corruption and recovery, tagged lint, three targeted mutations and make check passed (96.3%). Gremlins generated no production mutants for these test changes.

### Retention directory scans

- [x] Measure directory scans with 32 and 1,024 entries and reproduce nonregular entries in retention.
- [x] Reuse each path and the filename ordering supplied by ReadDir. Only include regular files at metadata inspection.
- [ ] Verify ordering, real retention, nonregular names, large directories, competing sessions, storage interruptions, throughput, mutations and make check.

The old scan included both a FIFO and a symlink. Replacing a listed directory with a file yielded an empty result without an error. The revised scan handles files missing after enumeration, reports other metadata errors and checks the file type at inspection time. This does not guard against a subsequent replacement after inspection. Directory moves, replacements and restoration passed in the chaos harness.

The 32-file scan dropped from 208 to 173 allocations. The 1,024-file scan dropped from 6,166 to 5,139. Individual timings varied. Two paired 32-file measurements took 83.6 and 109.1 microseconds before, 66.7 and 81.0 after. Competing writer, rotation, storage fault, mixed-format order and race checks passed. Two Gremlins mutants and three injected changes to link handling, type filtering and error propagation were caught. Make check passed at 96.4%.

Six-million-frame history and JSONL inspection trials reached 104,724 and 104,791 input frames/s but dropped 16,573 and 1,610,270 records. Binary inspection reached 104,875 frames/s with no drops and verified 857,824 retained records. Worst p95 across these trials was 19.76 ms. Load acceptance remains open.

### Timestamp collisions in archive rotation

- [x] Reproduce reused filenames, incorrect retained size and loss of the rotation boundary with repeated timestamps.
- [x] Create new segments exclusively and preserve lexical rotation order for equal timestamps without changing session selection or record formats.
- [ ] Verify legacy parsing, real JSONL and binary rotation, readback, existing-file protection, retention stress, injected failures and recovery, load and mutation.

Before the fix 128 rotations at one timestamp appended to a single segment. The JSONL writer tracked 203 bytes for a 25,874-byte file and a fresh writer modified its predecessor. Segments now use an exclusive create with a tilde and fixed-width ordinal between the timestamp and optional session ID. On startup the writer reads the largest retained ordinal so earlier evictions leave no reusable holes. Old timestamp names remain readable. Packet encoding and session suffixes are unchanged.

Tests reproduced a restart ordering problem and a current-directory path mismatch during development. A cleaned segment path now agrees with directory scans, including when the archive directory is a single dot. Rotation, session and directory readback, active writer protection, injected directory interruption and recovery, shutdown and race tests passed. Seven Gremlins mutations and four injected changes were caught. Make check passed at 96.4%.

Initial sustained trials lost 953,179 history and 841,127 JSONL records. After path normalization, portable retention passed at 104,973 frames/s. Binary inspection passed at 104,890 frames/s and reopened 857,824 records. History reached 102,838 input frames/s with 78,540 archive drops and JSONL reached 104,718 with 709,641 drops. All p95 measurements were below 18 ms. Sustained load acceptance is still open.

### Storage control at 6740d5a

- [x] Compare the sustained workload with the archive on tmpfs while keeping the frame count, payload, retention, queue and latency gates unchanged.
- [ ] Validate sustained lossless operation on persistent reference storage.

On this Linux host /tmp is tmpfs. Run `make performance-sustained WORKSPACE_EXEC='env TMPDIR=/tmp'` to repeat the volatile control here. Leave WORKSPACE_EXEC unchanged for disk acceptance. Each private loopback trial sent six million numbered 1 KiB UDP payloads and measured 285 transitions per view. Rates include shutdown. Latencies below round up to hundredths of a millisecond.

| Trial | Frames/s | Open p95 ms | Return p95 ms | Reopened frames |
| --- | ---: | ---: | ---: | ---: |
| Binary history | 104,722 | 15.92 | 15.97 | 108,880 |
| JSONL detail | 104,875 | 16.56 | 16.73 | 610,965 |
| Binary detail | 104,846 | 16.05 | 16.13 | 857,824 |

All three verified continuous retained sequences ending at 5,999,999 with zero kernel, interface or archive drops, failed writes or pending frames. The result implicates persistent storage pressure in previous losses. It does not establish a minimum drive speed or prove durability. The disk failures above remain open.

### Segment allocation experiment

- [x] Compare the current writer with Linux KEEP_SIZE allocation in temporary overlays on the same filesystem.
- [x] Record write and eviction timing, throughput, drops and PTY response for all three sustained workloads.

Use the existing integration, stress and load gates. Keep production unchanged while investigating. File size, segment limits, retention and failure conditions remain in effect. Unit, fault and mutation gates apply to any subsequent implementation.

- [x] Test at most eight concurrent final closes after synchronous unlink. Join every close at shutdown and propagate errors. Measure the extra potential disk footprint before considering adoption.

At 96a371e three temporary overlays timed file writes and eviction calls inside the existing sustained target on the ext4 workspace HDD. Each row covers six million frames. Trial order was baseline, KEEP_SIZE reservation at segment creation, then bounded final closes without reservation. Disk contention varied across trials. Rates count input including shutdown and do not imply lossless storage.

| Writer | Workload | Frames/s | Worst p95 ms | Archive drops | Write total s | Eviction wait s |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Baseline | History | 104,313 | 17.60 | 1,288,639 | 4.46 | 27.273 |
| Baseline | JSONL | 104,824 | 16.13 | 1,525,312 | 8.74 | 22.981 |
| Baseline | Binary | 102,714 | 16.05 | 1,271,789 | 5.28 | 25.763 |
| Reserve | History | 104,891 | 16.34 | 618,341 | 6.00 | 13.466 |
| Reserve | JSONL | 103,649 | 16.51 | 1,903,453 | 4.91 | 27.234 |
| Reserve | Binary | 103,814 | 16.29 | 341,795 | 5.18 | 8.380 |
| Overlap | History | 104,623 | 16.69 | 663 | 6.64 | 0.109 |
| Overlap | JSONL | 104,801 | 17.10 | 0 | 7.34 | 0.039 |
| Overlap | Binary | 104,870 | 16.59 | 0 | 8.52 | 0.070 |

Reservation alone failed every workload. The overlap experiment held the writer lock through unlink, then assigned final close to one of eight outstanding operations. A ninth unlinked file could wait for a slot. Shutdown collected all remaining results. Eviction wait measures synchronous time only. With default 32 MiB segments this can temporarily hold roughly 288 MiB of unlinked data per writer, plus record overshoot. Larger preexisting files could hold more. Close errors could arrive after the originating batch.

Both inspection cases with overlap verified their retained suffixes, 610,965 JSONL and 857,824 binary records. A history write took 482.5 ms in the same trial that dropped 663 records. At the offered rate 50,000 queue slots cover about 476 ms from empty. This timing is consistent with loss but does not prove which write caused it. Keep production synchronous pending the disk budget and error timing decision. No production code changed. The full load gate remains open.

### Measure smaller close limits

- [x] Test two and four slots, reserving a slot before unlink so no extra removed segment waits for capacity.
- [x] Measure peak outstanding logical bytes and active closes, verify final drain and compare all three sustained workloads.

Temporary instrumentation only. Retain all production limits and run each configuration once. Use the existing load, stress and integration checks. No shipped code changes.

At 1b810ba temporary Linux overlays acquired capacity before unlink and joined every close on shutdown. For each unlinked file the experiment added its logical length to an atomic counter before launching the close and subtracted it after close returned. This measures outstanding logical file lengths, not physical blocks. Each row used six million frames on the workspace HDD. Rates include shutdown. Worst p95 rounds up to hundredths of a millisecond.

| Slots | Workload | Frames/s | Worst p95 ms | Drops | Peak active | Peak bytes | Longest write ms |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 2 | History | 104,690 | 18.69 | 0 | 2 | 8,389,899 | 361.2 |
| 2 | JSONL | 104,518 | 18.24 | 4,931 | 2 | 67,111,456 | 307.2 |
| 2 | Binary | 104,548 | 15.84 | 0 | 2 | 67,110,122 | 214.2 |
| 4 | History | 104,778 | 17.55 | 0 | 4 | 16,780,941 | 379.2 |
| 4 | JSONL | 104,502 | 16.56 | 8,460 | 3 | 100,666,803 | 518.6 |
| 4 | Binary | 104,878 | 16.23 | 0 | 1 | 33,555,242 | 330.2 |

All six shutdowns had zero outstanding bytes and active closes. The four lossless trials verified retained sequences through frame 5,999,999. In the four-slot JSONL trial the peak number of active closes was below the limit and one write exceeded the 476 ms empty-queue budget. The two-slot JSONL trial also lost frames despite a shorter maximum write. Measure accumulated writer lag across consecutive batches before changing the close limit. Different contention prevents ranking the slot counts from these single samples. Both configurations failed the full load gate. No production changes.

A separate two-slot JSONL overlay sampled queue length after dequeuing each batch and again after persistence. The slowest batch took 324.56 ms and the queue grew from 95 to 34,169. Peak observed occupancy was 34,250 frames (36,510,500 bytes). This instrumented run reached 104,869 frames/s with p95 under 15.87 ms, zero loss, complete shutdown and 610,965 reopened frames. It did not reproduce the loss, so the earlier failures remain unresolved. Make check passed at 96.4% aggregate coverage.

### Attribute archive drops

- [x] Reproduce indistinguishable loss reports for queue and payload pressure.
- [x] Preserve aggregate drops and report counts by first rejecting limit on shutdown. Queue saturation takes precedence when both limits apply.
- [ ] Verify exact totals at limits, simultaneous pressure, recovery, stalled storage, write failure, race tests, sustained load, mutation and make check.

Unit and negative tests exercise individual boundaries. Integration, stress and chaos cover a stalled writer and resumed delivery. Sustained tests verify the reported cause under disk load without changing the throughput, latency or zero loss requirements.

Before the change, overflow, mixed failure and byte-pressure tests received only the aggregate loss. With cause reporting, queue-only, byte-only and simultaneous pressure cases passed. The chaos builder withheld writes until both limits were reached, released a batch and verified stable totals after drain. Race tests, synthetic pipeline load, all seven selected mutations and make check passed (96.5% aggregate).

The unmodified storage policy still failed all three six-million-frame HDD trials. History reached 104,847 frames/s with 614,663 drops and missed query 12. JSONL and binary inspection reached 103,616 and 103,268 frames/s with 1,552,173 and 943,405 drops respectively. Worst p95 was below 17.11 ms. Every reported rejection occurred with a full queue. No additional rejections were attributed to payload capacity. No writes failed and nothing remained pending. Raising the byte cap alone would not address those rejections. Sustained lossless load coverage remains incomplete.

### Preserve live diagnostics when shutdown fails

- [x] Inject a terminal shutdown failure and require the libpcap sample in the failing benchmark output.
- [x] Verify the last available sample during teardown independently of archive success. Keep missing and nonzero counters fatal to the trial.
- [x] Exercise isolated kernel overflow and recovery, the injected failure, real sustained capture, tagged lint and repository gates.

Test-only change. Use the existing counter unit tests, private loopback integration, real overflow stress, recovery and the shutdown fault as a negative control. No production changes to mutate.

Before the change a Go overlay injected a shutdown error after one million verified frames and the output lacked libpcap counters. After moving the check to teardown, the same error failed the trial with both counters visible. A second overlay injected one kernel drop into an otherwise successful tmpfs run and failed the trial after retained sequence verification. The private loopback overflow test measured 8,161 kernel drops through both libpcap and the source. Tagged lint and make check passed at 96.5% aggregate coverage. Gremlins selected no production mutants.

The three six-million-frame HDD trials reported available last samples with zero kernel and interface drops. These are cached samples taken while the handle was open. The sequence checker reported no missing datagrams. Archive queues dropped 763,752 history frames, 2,232,427 JSONL and 943,469 binary. History query 3 found no copy. All three trials still failed sustained acceptance despite exceeding 102,700 input frames/s and keeping p95 below 16.89 ms.

### Request segment writeback at rotation

- [x] Use a temporary Linux overlay to request writeback of flushed segments before synchronous close.
- [x] Compare write, writeback submission and eviction timing on the HDD across all sustained workloads.

Keep the existing file sizes, retention rules, queue and shutdown behavior. Treat request errors as failures. This is an integration, stress and load experiment. No production change or durability claim.

The overlay requested SYNC_FILE_RANGE_WRITE at rotation. Submissions took 52.65, 48.35 and 52.60 seconds in history, JSONL and binary trials. Writes took 1.88, 3.58 and 1.59 seconds and eviction took 0.82, 0.28 and 0.25 seconds. All trials failed, losing 4,856,200, 4,353,607 and 4,280,413 frames respectively. Reject this approach.

### Measure acknowledged archive throughput

- [x] Inject an omitted final ring batch and check whether the terminal benchmark detects it.
- [x] Count successful records under the archive writer lock, excluding rejected records and all uncertain batches. Require the full workload count after shutdown.
- [x] Test partial batches, failed flush and retention, directory outage and recovery, rotation, real terminal throughput, stress, load, mutation and make check.

Keep input speed, sequence validation, pending and failed counts, shutdown and PTY limits. Report acknowledged records independently of later eviction. Acknowledgment means WriteBatch success after flushing to the OS and checking retention. It does not guarantee power-loss durability.

A temporary build omitted one 128-frame ring batch. The original million-frame terminal target passed. The new gate measured 999,872 and failed. The intact tmpfs control acknowledged all one million records at 104,851 records/s. On the HDD before the lock change, history acknowledged all six million records at 104,492 records/s. JSONL acknowledged 4,971,913 at 86,090 records/s and binary inspection acknowledged 5,970,993 at 104,365 records/s. Both inspection trials failed. All three selected arithmetic mutations were caught.

### Retention while a descriptor survives rotation

- [x] Reproduce a stale lock with a duplicate descriptor representing a concurrent fork.
- [x] Release the writer lock after the final flush, even if another descriptor remains open.
- [x] Verify active protection, immediate eviction after rotation and shutdown, snapshot errors, competing writers, stress, injected failures, throughput and mutation.

The first combined make check failed TestSessionSnapshotEviction. Test the descriptor lifetime independently of process scheduling. Preserve Windows sharing semantics and all retention limits.

A duplicate descriptor reproduced retention failure after both rotation and writer shutdown. The original incident did not identify the lock holder. Unix writers now unlock after flush and before close. Both errors propagate. Duplicates no longer prolong protection, while eviction still fails for an active writer. Removing the unlock through a Go overlay broke both cases. Storage fault and recovery, rotation, snapshot, race, tagged lint and make check passed (96.6% aggregate). Windows amd64 and macOS arm64 store tests cross-compiled. Native verification remains open.

- [ ] Reach lossless sustained HDD archive throughput. Load coverage remains incomplete.

With both changes, the HDD acknowledged 1,680,577 history records (29,359/s), 4,479,174 JSONL (72,923/s) and 1,352,282 binary (23,638/s). Each acknowledgment count plus queue drops equalled six million. No writes failed or remained pending. All three workloads failed lossless acceptance and JSONL input including shutdown also fell below target. Worst PTY p95 stayed below 17.10 ms. Host I/O pressure varied substantially between trials. These results do not isolate the lock change's performance impact.

### Portable archive acknowledgment gate

- [x] Inject an omitted early batch outside the retained suffix and verify the portable benchmark rejects it.
- [x] Distinguish submitted from acknowledged records across portable TCP targets and verify the full count after ring drain.
- [x] Exercise loss and recovery tests, stress, positive Linux load, the injected mutation, tagged lint, Windows cross-compilation and make check.
- [ ] Verify native Windows and macOS runs.

Keep existing retained payload and sequence checks. Use the shared writer tests for unit, failure and chaos coverage. Native Windows and macOS execution needs CI.

At f806c3f a temporary Go overlay acknowledged the first submission to the pipeline without calling the archive writer. The old portable test passed with 36 omitted frames. After sharing the terminal count check, the next injection failed with 999,963 acknowledgments for a million frames, matching the 37 omitted frames. Both retained suffixes were intact. First batch sizes depend on queue occupancy.

On Linux, portable retention acknowledged one million frames at 104,997 records/s with 5.41 ms model p95 and reopened sequences 974,078 through 999,999. The binary, JSONL and PTY targets acknowledged a million records each at 104,871, 104,954 and 104,850 records/s respectively. Portable retention used the system temporary filesystem (tmpfs). The other three used the workspace HDD. These short tests do not establish sustained lossless performance.

Tagged lint and make check passed (96.6% aggregate). Gremlins selected no production mutants for the test-only change. The Windows amd64 performance suite cross-compiled. The Darwin arm64 build without cgo failed on missing libpcap types. Native macOS CI installs libpcap and uses cgo. Native platform runs remain unverified.

### Rewind across backward clock jumps

- [x] Reproduce missing frames and reversed timestamp ties across rotated segments after a backward jump.
- [x] Preserve existing timestamp-based retention and legacy filename pruning while reading numbered segments in capture order.
- [x] Verify session and directory readers, binary and JSONL, exact and wide windows, rotation stress, outage recovery, load, mutation and make check.

Use real rotated segments, a backward clock jump, and distinct payloads. Verify both indexed and reopened queries. Existing snapshot eviction and directory outage tests cover negative and recovery behavior.

At 5ce8f25 exact queries on unscoped segments missed the first tied frame. Wider queries returned both ties in reverse order for unscoped and session archives in both formats. Snapshots now order numbered segments by their fixed-width rotation digits while leaving unnumbered positions intact. Packet time remains the primary sort key. This restores tie order within a writer. Independent writers can share ordinals and have no global arrival order. Retention still uses filename order.

The first attempt fully decoded unscoped history and took 5.84 seconds for the 100,000-record load test. The revised version keeps the upper-bound shortcut for advancing consecutive unscoped segments, while declining to treat a numbered filename as the earliest possible packet time. This remains a heuristic for unscoped files. Session readers use actual timestamp bounds. The original two-second query gate, rotation stress, snapshot eviction, outage recovery, race tests, all 14 selected mutations and make check passed (96.5% aggregate). A separate reversed-comparator overlay failed all four new cases.

Linux loopback history acknowledged one million records at 101,191/s including shutdown, worst p95 20.75 ms, and reopened sequences 892,396 through 999,999. Portable retention acknowledged one million at 104,992/s and reopened 25,635 records. Neither trial lost frames. Six-million-frame sustained HDD acceptance is still open.

### Unscoped segment upper bounds

- [x] Reproduce a hidden late packet when a segment starting at second 0 contains second 10 and the next starts at second 5.
- [x] Keep each unscoped writer's rotation timestamp at least as late as its previous records. Preserve original packet times and session writer behavior.
- [x] Verify exact and broad lookups, rotation, eviction, failed writes, directory recovery, portable load, mutation and make check.
- [x] Verify lossless live HDD load.

Exercise both encodings and fresh readers. Compare scoped and unscoped filenames and decoded packets. This concerns one unscoped writer. Previously written names and independent writer clocks are outside that guarantee.

At d24cb3e the first segment held timestamps 0, 10 and 0 seconds. After rotating at second 5, a query for second 10 returned no packet in either unscoped format. The next unscoped filename now uses the later of the incoming timestamp and the latest successfully appended record. Packet timestamps stay intact. Session writers still use the first packet timestamp. This does not repair old filenames or establish bounds across unrelated writers.

The first mutation run exposed missing coverage for resumed forward time. A third rotation at second 11 now verifies that the filename advances again. All three mutations were caught. Race, storage fault, 100,000-record query, rotation and snapshot checks passed. Make check passed at 96.5% aggregate coverage.

Portable retention acknowledged one million at 104,996 records/s and reopened 25,635 frames. Live history reached 104,356 input frames/s and 101,592 acknowledgments/s with worst p95 below 16.90 ms. The queue dropped 26,487 records and history query 11 missed its target. Live load acceptance remains incomplete.

### Directory scan cost within writer batches

- [x] Time directory listing separately from eviction and total batch time in live loopback capture.
- [x] Compare a names-only directory read followed by fresh metadata checks against the existing scan at 32 and 1,024 entries.
- [x] Preserve mixed-format order, regular-file checks, metadata race handling and directory outage recovery. Verify mutation and make check.
- [x] Verify lossless sustained HDD load.

Use the existing directory benchmarks, unit and integration cases, concurrent writer and retention stress cases, shared chaos harness and terminal workloads. Keep full retention checks on every batch.

At f388418 a temporary timing overlay measured 15,776 history batch listings taking 2.63 of 6.34 seconds, plus 1.64 seconds of eviction. The million-frame trial lost 2,811 records. Binary inspection passed with 21,243 listings taking 2.40 of 4.34 seconds. Each listing allocated directory entries that fresh Lstat calls superseded.

The writer now sorts bare filenames and still checks current metadata for each candidate. A direct open triggered G304. Using OpenInRoot confines enumeration to the archive root. Tests separately cover a missing root and failure to read a regular file as a directory, including handle closure. The 32-entry benchmark fell from 173 to 146 allocations and 1,024 entries from 5,139 to 4,120. Baseline and final samples took 84.2 and 72.2 microseconds at 32 files, 2.14 and 1.86 ms at 1,024. Timings varied across runs. Retention, competing writer, directory replacement and recovery, race tests, five Gremlins mutants, an injected reversed order and make check passed at 96.6% aggregate coverage.

Before switching to rooted enumeration the six-million-frame history test passed while JSONL and binary inspection lost 430,443 and 74,951 records. Final history, JSONL and binary trials acknowledged 103,135, 83,144 and 101,657 records/s. Full queues rejected 69,578, 1,222,797 and 183,989 records respectively. Peak p95 stayed below 16.81 ms. The lower allocation count does not establish lossless disk performance.

### Publish the sustained acceptance evidence

- [x] Compare the native one-million-frame retention check with the sustained private-loopback workload in the performance guide.
- [x] Verify recorded measurements against CI logs and the HDD report, then run the strict documentation build.

Documentation only. Integration covers the rendered site. Positive and negative examples show passing model runs and failed sustained runs. No production or test behavior changes.

The strict guide build passed with the upstream Material lifecycle notice visible. Checked the rendered table against each native CI log at 510c6a0 and all three HDD rows recorded at 67845d6. Final make check passed at 96.5% aggregate. Storage selection for sustained acceptance remains open.

### Compare segment sizes at constant retention

- [x] Measure the unmodified sustained target at 50fc385 on the workspace ext4 HDD.
- [x] Compare binary inspection with 16, 64 and 128 MiB segment overlays against the default 32 MiB segments. Keep 1 GiB retention, six million verified UDP frames, PTY actions, queue limits and failure gates intact.
- [x] Record acknowledged rate, queue drops, terminal p95 and retained suffix when available.

Temporary experiment only. The existing workload covers integration, stress and load. No production changes. Keep the existing three-workload acceptance gate.

At 50fc385 history and JSONL inspection each acknowledged all six million records at 104,614 and 104,689 records/s. Worst p95 was 17.60 and 17.91 ms respectively. Retained suffixes began at 5,891,181 and 5,389,035. Binary inspection received 104,085 frames/s but acknowledged 4,878,041 at 84,622 records/s. Its queue dropped 1,121,959 records. Peak p95 was 23.22 ms. All three reported zero failed or pending writes and zero last sampled kernel and device drops. Full system I/O stalls totaled 25.34 seconds in the 208.43-second command including compilation.


Each row below is a separate binary detail trial, in execution order. The overlays only set MaxFileBytes. Each run received six million frames with 285 keyboard transitions per view. Every rejection occurred at a full queue. There were no failed or pending writes and the last libpcap samples showed zero kernel and device drops. Failed acknowledgment checks prevented retained suffix validation in the failing trials.

| Segment MiB | Acknowledged records/s | Dropped | Worst PTY p95 ms | First retained sequence |
| ---: | ---: | ---: | ---: | ---: |
| 16 | 72,666 | 1,791,915 | 16.73 | Unverified |
| 32 | 94,492 | 560,632 | 18.93 | Unverified |
| 64 | 104,865 | 0 | 17.53 | 5,142,176 |
| 128 | 104,881 | 0 | 17.59 | 5,142,130 |
| 128 | 68,464 | 2,083,598 | 16.86 | Unverified |
| 64 | 75,173 | 1,639,912 | 17.03 | Unverified |
| 32 | 57,811 | 2,639,366 | 16.95 | Unverified |

The two larger segment sizes passed once each and failed when repeated in reverse order. The 32 MiB control also varied by over two million drops. Concurrent disk use varied between trials. Keep the existing default. A segment size change alone has not demonstrated reliable lossless operation on this host.

### Attribute queue pressure to writer phases

- [x] Trace writer phase at each rejected frame in a temporary Linux overlay.
- [x] Check the sum of phase totals against the pipeline, retaining all three six-million-frame load gates.
- [x] Identify which synchronous operations overlap losses before changing production.

Use one probe per archive and collect totals after drain. The overlay leaves queue, retention, shutdown, payload and timing budgets intact. Correlation alone cannot establish cause. The experiment changes no shipped executable.

The probe attributed 3,551,665 of 3,902,514 rejections to final close. The bounded prototype retained all history records but still lost detail records.

- [x] Bound Linux background closes to two files and 64 MiB logical bytes per writer before unlink. Close larger files synchronously.
- [x] Test accounting and exact limits (unit, positive), real unlink and shutdown (integration), overflow (stress), injected close failures and recovery (negative, chaos).
- [ ] Run sustained capture (load), changed-line mutation testing and make check.

A blocked-close test reproduced deletion of a replacement installed during the capacity wait. The writer now repeats the inode identity check after each wait. Oversized segments drain prior closes before synchronous eviction. A completed error rejects the next batch before append if the writer has not already reported it. Shutdown drains remaining work.

The initial mutation run timed out on a missing completion channel. Allocate both slots at construction. An overwrite of cumulative byte accounting survived the next run, so assert each reservation. All 22 changed-code mutants then died. Under concurrent mutation load two store workloads exceeded 10 seconds. Isolated race checks passed, but the indexed coverage run took 11.74 seconds. With four parallel Go workers make check passed at 96.5% aggregate and 97.2% store coverage. The sustained benchmark uses normal host parallelism.

The production run received six million packets per workload. History acknowledged 5,707,177 (97,087/s), JSONL 2,891,416 (49,487/s), binary 4,887,639 (84,049/s). Worst p95 was 19.74 ms. All three failed the lossless gate. No write failures or pending records remained.

- [x] Probe rotation before crossing the size threshold so two full default segments fit the approved byte budget. Keep oversized records intact.

The temporary pre-rotation build acknowledged 103,133/s history, 102,311/s JSONL and 104,438/s binary. It lost 84,924, 89,673 and 2,120 records respectively. Worst p95 was 19.72 ms. Host I/O varies, so this comparison cannot establish causality. Moving the threshold changes segment boundaries even for explicit limits. Decide whether to change that contract before shipping it.

- [x] Measure default-only pre-rotation with rejection phase counters. Keep the explicit history limit and record all three load results separately. Distinguish waits for close capacity from writes and flushes.

With default-only pre-rotation JSONL acknowledged all six million at 104,505/s and binary at 103,763/s. History kept its explicit 4 MiB segments, acknowledged 5,878,861 at 102,769/s and missed query 11. Of 121,139 queue rejections, 77,559 coincided with close capacity waits, 43,498 with appends and 82 with directory scans. Worst UI p95 was 20.40 ms.

- [x] Separate file creation, rotation and buffered writes in a focused six-million-frame history probe.

The focused probe acknowledged 5,997,255 at 103,556/s. All 2,745 losses coincided with waits for close capacity. Query 41 found the sample on the first pass and missed it on the second. Check the exact frozen segment list for a missing sample before attributing it to eviction.

The bounds probe saw query 32 miss between the oldest and newest segment start times, with 154,002 of 158,621 losses during capacity waits. A sequence probe then matched the only rejected sampled frame (sequence 5,100,000) to the first missing history query (68, first pass). Its frozen segment starts ranged from 544 ms before to 228 ms after the sample. That miss was an ingestion loss. This does not explain the earlier second-pass miss. The sequence run acknowledged 5,973,343 records at 104,430/s, with 26,565 of 26,657 losses during capacity waits. All probes used temporary builds of 5641264 on the same rotational disk. No production policy changed.

- [ ] Decide whether to adopt default-only pre-rotation. Validate again without instrumentation and keep explicit history limits in the acceptance run.

### Backlog drain experiment

- [x] Compare 128 and 512 records per write on six million history frames using temporary overlays. Enforce both the 50,000 channel capacity and the 50,128 total pending record limit. Keep 64 MiB of payload, the two-file and 64 MiB close limits, rotation, retention and timing gates unchanged.
- [x] Compare batch count, scan cost, rejection phases, throughput and latency. Check the larger writer against the pipeline race suite before measuring.

Only already-queued packets may join a batch. A larger batch temporarily copies extra metadata into the writer and increases how many records a failed write can affect. No production change until the tradeoff is measured.

At 075a0e8 the pipeline race suite passed with the temporary 512-record writer. On the workspace ext4 HDD, both sequential trials received six million numbered frames, recorded 285 transitions per view, and ended with zero failed writes and zero pending packets.

| Batch limit | Writes | Scan time | Wait for closes | Acknowledged/s | Queue losses | Losses during close waits | Worst p95 |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 128 | 80,531 | 13.68 s | 10.79 s | 102,066 | 147,146 | 135,183 | 17.70 ms |
| 512 | 71,767 | 11.78 s | 12.46 s | 100,893 | 219,175 | 144,968 | 16.81 ms |

The larger batch reduced scan time but still failed lossless acceptance. Its slowest append phase took 1.055 s, over twice the nominal queue window. Disk contention varied, so the difference in losses cannot be attributed to batching alone. Keep 128 and the existing memory and error bounds. A persistent reference storage decision is outstanding. Volatile controls remain diagnostic only.

### Preserve readback evidence after shutdown failure

- [x] Inject a terminal shutdown failure and verify whether a fresh archive reader still checks retained UDP payloads and rotation.
- [x] Keep all failure gates and report the observed and expected sequence at a mismatch, including body-only damage.
- [x] Run isolated sequence cases, actual segment reads, corrupted-file recovery, a million-frame fault trial, sustained disk load, mutation and make check.

Run post-shutdown checks outside the measured interval and only after the terminal returns. A retained suffix can pass even if an earlier packet was lost. The full acknowledgment count remains mandatory.

At 8abd3cd an injected exit failure prevented both disk checks despite one million acknowledged packets. With deferred verification it still failed and reported sequences 892,407 through 999,999 in 32 segments. Removing the fault passed on tmpfs at 104,085/s. Tagged lint, race-enabled segment tests including malformed data and repair, and make check passed (96.5% aggregate). Gremlins selected zero test-only mutations. Three direct overlays changing sequence comparison, body comparison and diagnostic ordering all failed the expected tests.

The HDD run still failed lossless acceptance. Each trial consumed six million frames. Every rejection was queue saturation. The last sampled interface and kernel counts were zero. All three disk size checks passed. Sequence gaps alone cannot distinguish an omitted write from a dropped input.

| Trial | Acknowledged/s | Dropped | Worst p95 | Retained payload verification |
|---|---:|---:|---:|---|
| History | 104,701 | 1,331 | 17.27 ms | Contiguous from 5,892,509 through 5,999,999 |
| JSONL detail | 88,905 | 793,434 | 18.65 ms | Expected 5,630,203, observed 5,651,725 |
| Binary detail | 104,691 | 10,540 | 17.38 ms | Contiguous from 5,125,364 through 5,999,999 |

### Reconcile retained sequence gaps

- [x] Record every rejected and acknowledged synthetic sequence independently in a temporary Go overlay. Verify disjoint sets and full input coverage after shutdown.
- [x] Reopen the archive independently, verify every retained body, and compare the suffix against the acknowledged sequence set, preserving the original lossless gate.
- [x] Run private loopback with all three disk workloads. Record missing accepted records separately from rejected inputs.

Use one byte per sequence per stage only in the experiment. The earliest retained record defines the suffix boundary. This cannot prove historical payload integrity for evicted records.

At 3236349 the temporary build counted each synthetic payload ID at queue rejection or successful batch completion. The consumer independently checked suffix order, protocol, all 1,024 payload bytes and every intervening or trailing ID through 5,999,999. Across 18 million frames every ID appeared exactly once in one of the two sets. All three runs still failed the original zero-loss gate. No writes failed or remained pending and the last sampled libpcap counters were zero.

| Workspace HDD | Acknowledged/s | Queue losses | First retained ID | Intact retained | Rejected within suffix | Missing acknowledged within suffix | Worst p95 |
|---|---:|---:|---:|---:|---:|---:|---:|
| History | 104,242 | 29,777 | 5,893,592 | 106,408 | 0 | 0 | 18.09 ms |
| JSONL detail | 87,591 | 910,128 | 5,100,783 | 615,222 | 283,995 | 0 | 17.33 ms |
| Binary detail | 100,462 | 95,596 | 5,087,724 | 871,636 | 40,640 | 0 | 16.93 ms |

A negative control on tmpfs omitted only ID 999,998 from the independent verifier after a million successful acknowledgments. It failed with one missing accepted record while the unmodified reader verified the intact suffix. These results identify queue rejection as the source of all observed gaps in these runs. They do not establish power-loss durability or rule out other failure modes. Production code and benchmark limits are unchanged.

### Repeat default rotation experiment without instrumentation

- [x] Use a temporary overlay to rotate before crossing default segment sizes. Retain the explicit history threshold, every queue and close bound, and all acceptance checks.
- [x] Compare the three sustained HDD trials with the instrumented results before deciding whether a production change is justified.

At 8e844a2 a temporary Go overlay recorded whether MaxFileBytes was originally unset or nonpositive. After encoding, it rotated a nonempty default segment if the record would exceed the remaining bytes. Explicit limits kept their original behavior. No timing probes were added. Each workspace HDD trial received six million 1 KiB payloads with 285 transitions per view.

| Trial | Acknowledged/s | Full queue losses | Worst p95 | Gate |
|---|---:|---:|---:|---|
| History | 95,408 | 542,385 | 21.47 ms | Failed |
| JSONL detail | 104,105 | 43,862 | 19.71 ms | Failed |
| Binary detail | 104,890 | 0 | 16.32 ms | Passed |

All trials drained with zero failed writes. History query 18 missed its sample on the first pass. Binary reopened sequences 5,141,988 through 5,999,999. JSONL readback expected sequence 5,490,315 and found 5,490,659. It failed to repeat its lossless result. The experiment does not justify shipping a rotation change alone. Keep the current behavior and require a repeatable persistent-storage run across all three workloads.

### Historical queries across writer restarts

- [x] Reproduce a lost exact-time lookup when a new writer starts before the previous writer's peak timestamp.
- [x] Use decoded time bounds for numbered segments, retaining filename pruning for legacy pairs.
- [x] Check unit bounds, real files in both formats, exact and broad reads, invalid data, restart recovery, stress and load, mutation and make check.

The first fix passed the restart regression but took 6.59 s for the 100,000-record query (2 s limit). Add an opaque writer suffix to new directory-wide segments. Use a subsequent timestamp as an upper bound only within that writer or between legacy timestamp-only neighbors. Older numbered files lack writer provenance and need decoded bounds.

At 0e8141f both JSONL and binary lost the first writer's 10-second packet on two consecutive queries after restart at second 5. The writer-specific fix passed both exact and broad reads, mixed and invalid bounds, eviction and recovery checks, the 100,000-record query under 2 s, and 64 concurrent windows over 32,768 packets in both naming modes. An initially surviving bound mutation led to explicit invalid and nonadvancing cases. All 13 selected mutations died. Linux make check passed at 96.6% aggregate coverage.

### Mandatory lossless HDD performance

The reference storage must include a rotational HDD. SSD and memory-backed results are supplemental. Keep all three sustained trials, 1 KiB payloads, 100,000 acknowledged frames/s including shutdown, zero losses and p95 below 100 ms.

- [x] Measure uninterrupted queue pressure episodes on the workspace HDD. Count an episode from the first dropped frame until the writer observes an empty queue. Report duration, losses and successful records during pressure alongside the maximum single batch time.
- [x] Separate isolated stalls from extended throughput deficits before choosing the next change. Use a diagnostic overlay only and keep all production limits intact.

At f6cd9cd the diagnostic Go overlay passed the capture pipeline race tests. The workspace ext4 device sda reported rotational=1. A pressure period begins at the first queue rejection and ends when a batch completion leaves zero pending records. Writes count completed records during that period including preexisting backlog. A batch timer covers the commit lock, storage call and pending accounting. These observations measure pipeline delay, not device bandwidth in isolation.

| Trial | Periods | Longest period | Lost during longest | Written during longest | Max batch | Total dropped | Acknowledged/s | Worst p95 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| History | 1 | 3.792 s | 198,098 | 250,032 | 476.26 ms | 198,098 | 101,168 | 16.08 ms |
| JSONL | 3 | 18.057 s | 1,279,045 | 666,918 | 893.63 ms | 2,272,156 | 64,990 | 16.86 ms |
| Binary | 4 | 16.154 s | 354,503 | 1,391,773 | 1,051.18 ms | 1,025,604 | 85,652 | 16.90 ms |

All three live tests failed the zero-loss gate with six million frames each and zero failed or pending writes at shutdown. History query 12 missed its sample. The longest periods span many batches. The 50,000-slot queue covers about 476 ms at 105,000 offered frames/s. Holding just the 1,279,045 rejected JSONL payloads from one period would require over 1.2 GiB excluding packet metadata. Keep the memory limits. Prioritize reducing physical write and eviction work under sustained HDD contention and measure device traffic alongside pipeline service before choosing a storage change.

- [x] Repeat the three pressure measurements with Linux process write accounting and whole-device counters at pipeline start and drain. Separate process data dirtied and canceled from shared disk traffic.

The second overlay sampled /proc/self/io and /sys/block/sda/stat at pipeline entry and after the last queued write. GB are decimal. Process write_bytes counts bytes charged for writeback. Cancellation can include truncation or deletion. Device write sectors and busy time cover the entire shared disk, including unrelated activity. The sample ends before readback and cleanup. It cannot establish physical durability or isolate the archive's disk bandwidth.

| Trial | Process GB | Canceled GB | Canceled share | Device GB written | Device busy seconds | Longest pressure | Drops | Acknowledged/s | Worst p95 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| History | 7.249 | 5.848 | 80.7% | 6.378 | 54.913 | 1.895 s | 95,260 | 103,213 | 15.86 ms |
| JSONL | 8.892 | 0.436 | 4.9% | 7.486 | 56.965 | 38.916 s | 844,092 | 89,865 | 16.36 ms |
| Binary | 4.961 | 1.196 | 24.1% | 4.192 | 55.980 | 36.549 s | 1,955,491 | 69,118 | 16.09 ms |

All three sustained trials failed. The low cancellation fraction for JSONL and long pressure periods in both detail modes justify measuring sustained encoded byte volume independently of close delays. History needs a separate check of eviction cost under contention. Both diagnostic overlays were temporary. Strict docs and make check passed on the normal build (96.6% aggregate). Material for MkDocs reported its May 2027 end of life.

### Encoding cost and payload entropy

- [x] Measure both real archive encoders with 1 KiB numbered zero-filled and deterministic high-entropy payloads plus 42 header bytes. Compare plain output to independent 128-record DEFLATE blocks and verify decompression byte for byte.
- [x] Separate codec throughput from disk and capture measurements. Keep the file formats and the live acceptance workloads unchanged.

- [x] Keep the original encoder microbenchmark and add a reproducible block comparison. Verify both formats and payload distributions, equal sizes, distinct sequences, decompression, bounded 128-record blocks and sustained encoding. Test-only benchmark code has no external service, time-dependent behavior or production mutation target.

At e8675c5 the temporary prototype passed byte comparisons. The reproducible make benchmark-archive-blocks fixture uses fixed endpoints, 42 placeholder header bytes, changing timestamps and the same 1,024-byte UDP payload shape as the live sender. Its random variant replaces the first 1,016 payload bytes with deterministic pseudorandom data. Each rate includes encoding, excludes disk operations and uses one writer. Values below are bytes per frame and frames/s on the workspace Ryzen 7 3800X.

| Format | Payload | Plain | Fast DEFLATE | Huffman only |
|---|---|---:|---:|---:|
| JSONL | Numbered | 1,644 / 509,423 | 22.57 / 381,950 | 345 / 157,961 |
| JSONL | Random | 1,644 / 518,100 | 1,039 / 119,371 | 1,250 / 226,927 |
| Binary | Numbered | 1,156 / 4,305,190 | 25.55 / 955,086 | 203.7 / 240,041 |
| Binary | Random | 1,156 / 4,493,406 | 1,047 / 181,219 | 1,139 / 310,579 |

Unit fixture and positive encoder comparisons passed. Two temporary mutations removed entropy and damaged a decoded block. Both failed as expected. The 128-frame block and repeated encoding tests passed. Service chaos and external integration are inapplicable to this isolated in-memory measurement. No production changes. Strict docs and make check passed at 96.6% aggregate coverage. Material for MkDocs announced its May 2027 end of life.

Fast DEFLATE still requires about 104 MB/s at target for either random fixture. A compressed run with the numbered payload alone would underestimate write demand by over 40 times. Keep production encodings unchanged. Future storage prototypes should verify high-entropy readback alongside the original workloads.

### High-entropy live HDD control

- [x] Add a separate make target using the same private loopback, live libpcap, deadlines, retained suffix and PTY gates for all three workloads.
- [x] Generate deterministic bodies by sequence so archived suffixes can be verified without regenerating the evicted prefix.
- [x] Check unit reproducibility, real segment readback, positive and corrupted payloads, chaos recovery, six-million-frame stress and load, injected generator failures and make check.
- [x] Pass all three lossless high-entropy HDD trials.

At 26975b0 plus the test changes, make performance-entropy sent six million 1 KiB UDP datagrams per trial with 1,016 pseudorandom bytes and an eight-byte sequence. Every input arrived in order. All losses were full archive queue rejections. No failed or pending writes remained. The last libpcap samples reported zero kernel and device drops.

| Workload | Acknowledged/s | Drops | Worst p95 | Readback |
|---|---:|---:|---:|---|
| History | 103,458 | 39,296 | 17.19 ms | Intact from 5,892,844. Live query 17 missed. |
| JSONL | 75,888 | 1,604,097 | 15.84 ms | Expected 5,217,995 and found 5,220,872 |
| Binary | 99,990 | 259,575 | 16.06 ms | Expected 5,101,163 and found 5,101,537 |

Unit, segment integration, valid suffix, corrupt body, missing records and shared chaos repair checks passed with both distributions under the race detector. Three temporary test mutations were caught (constant seed, partial clearing, constant sequence). Production code was unchanged. Stress and sustained load failed all three live workloads. Strict docs and make check passed at 96.6% aggregate. Material for MkDocs announced its May 2027 end of life. HDD contention varies, so these trials alone cannot establish an entropy effect.

### Recheck retirement bytes after waiting

- [x] Reproduce stale reservations when an external writer resizes a segment while a close is stalled.
- [x] Reuse the inode identity check's file metadata at admission and after each wait.
- [x] Verify accounting, real file sizes, exact and over-limit admission, replacement errors, fault recovery, concurrent load, changed-line mutation and make check.

At 5b66244 a one-byte file enlarged to 64 MiB or 64 MiB plus one byte during a blocked close still reserved one byte. Shrinking an oversized file to one byte kept it synchronous. The writer now takes the size from the same stat used to verify identity, including after each wait. This removes a redundant stat and avoids repeating flock on a lock already held. The limit applies to observed logical size at admission. Advisory locking cannot prevent unrelated processes from writing later through another descriptor.

Linux unit accounting, real file integration, exact boundaries, replacement, resize, saturated close slots, injected close errors and recovery passed under race detection. Both selected mutants were killed. Make check passed with 96.6% aggregate coverage. The synthetic retention control on tmpfs acknowledged one million frames at 104,983/s with model p95 4.27 ms.

The live HDD load gate remains failed. The workspace ext4 disk reported 21% utilization by space at the start of the run. History passed all six million at 104,728/s, worst terminal p95 17.51 ms. Binary acknowledged 5,968,862 at 103,741/s with 31,138 full queue rejections and p95 17.08 ms. JSONL verified 5,455,197 inputs before observing sequence 5,455,208 instead of 5,455,197. It acknowledged 4,623,867 at 80,980/s with 831,330 queue rejections and p95 17.48 ms. The final libpcap sample reported 2,650 kernel drops for JSONL and zero for the other workloads. The sender runs independently, so the number transmitted after verification stopped is unknown. No causal speedup can be inferred from these trials.

### Live sender and capture timing

- [x] Measure sender lateness, longest consecutive groups starting behind schedule, capture delivery stalls and capture timestamp lag in the JSONL workload with a temporary overlay.
- [x] Compare these with kernel and queue counters, keeping all timing and readback checks intact. No production change.

- [x] Compare sender timing with a temporary Linux sendmmsg overlay, preserving groups of 250, all datagrams, deadlines, queues and retention.

At 90ca01c the two temporary Linux overlays measured time from each scheduled release to starting its group, consecutive groups already overdue before scheduling, interarrival at the verifier and capture timestamp to verifier delay. The second overlay submitted the same 250 datagrams per group through the pinned ipv4.WriteBatch, advancing by the number actually sent. Both trials generated and received six million frames, with zero kernel and device drops in the last sample and zero failed or pending writes.

| JSONL sender | Max delay | Consecutive overdue groups | Max interarrival | Max capture lag | Queue rejections | Acknowledged/s | Worst p95 |
|---|---:|---:|---:|---:|---:|---:|---:|
| Individual | 1,794 ms | 10,099 | 17.81 ms | 42.70 ms | 1,377,020 | 79,809 | 22.70 ms |
| Batched | 240 ms | 844 | 16.15 ms | 27.34 ms | 1,495,334 | 76,679 | 15.87 ms |

Both failed retention readback and lossless acceptance. Neither reproduced the earlier libpcap drops. A smaller observed scheduling delay coincided with substantial archive losses. The trials did not control shared disk activity and cannot identify the cause of the previous kernel drops. Keep the existing sender. No production or benchmark code changed.

### Circular segment experiment

- [x] In a temporary Linux build, preallocate private segments on first use and cycle through the writer's own files. Rotate before exceeding the file size, preserve total disk limits, trim tails at rotation and shutdown, and expose the current logical length to history queries.
- [x] Verify multiple wraps, current history and fresh readback in both encodings. Run the original live gate on the HDD and record failures without changing acceptance.
- [x] Assess recovery, shared directories, stale readers and compatibility before considering production use.

At 8e40a87 two temporary Go overlays used the same 32-slot budget and original JSONL and binary encoders on the workspace ext4 HDD. The private writer reserved each slot with FALLOC_FL_KEEP_SIZE on first use. It rotated before crossing the slot size and renamed the oldest slot with RENAME_NOREPLACE on wrap. It exposed the current logical length to the writer's history reader and trimmed the final tail on rotation and shutdown. The second overlay also truncated to zero and reserved space again before renaming. Both kept directory checks, acknowledgment, six million frames per workload, and all make performance-sustained gates. No production code changed.

| Reuse | Trial | Acknowledged/s | Queue losses | Worst p95 | Result |
|---|---|---:|---:|---:|---|
| Overwrite | History | 103,876 | 44,925 | 16.27 ms | Failed |
| Overwrite | JSONL | 104,833 | 0 | 16.11 ms | Passed |
| Overwrite | Binary | 104,845 | 0 | 16.27 ms | Passed |
| Truncate first | History | 104,305 | 30,741 | 15.94 ms | Failed |
| Truncate first | JSONL | 99,332 | 317,158 | 16.45 ms | Failed |
| Truncate first | Binary | 104,869 | 0 | 16.43 ms | Passed |

Both encodings passed race tests with four 8 KiB slots, 1,000 varying records, more than 100 rotations, live reads every 17 records and cold suffix verification. Closing the descriptor without final trim after writing the first record on the third rotation of a two-slot pool exposed expired data in the overwrite prototype. JSONL returned 10 instead of 6 records and binary returned 14 instead of 8. Truncating before reuse fixed those two regressions but gives up extent reuse. Neither experiment establishes a causal speedup under variable contention.

Reject both designs for production. A reader holding an open descriptor can observe new data in an old generation. Shared directories and external hard links make in-place rewriting unsafe. Empty private trial directories avoid these hazards. Reusing a live inode would need generation isolation and a crash-safe committed length before public use. The live trials did not test power loss or high-entropy bodies.

The second history trial missed query 38 on its second pass. Both builds reopened intact retained suffixes across all three workloads and reported zero kernel and device drops in the last samples. The normal build passed make check at 96.6% aggregate coverage.

### Session index ownership before snapshot

- [x] Reproduce replacement of a closed segment before a fresh query, including identical lengths and timestamps outside cached bounds.
- [x] Bind offsets to the writer's file identity. Reject substitutions before timestamp pruning. Preserve directory-wide historical reads and release ownership metadata on eviction.
- [x] Verify index lifecycle, real JSONL and binary substitutions, repair, eviction, corruption and recovery, concurrent queries, load, mutation and make check.

At 63e556a a foreign file renamed onto a session path returned a foreign packet for a broad query and silently missed an exact query in both encodings. A copied session suffix also admitted an unregistered record. The index now records file identity from the pinned handle before writing, checks ownership before pruning query ranges and drops ownership metadata with the corresponding index. Directory-wide history retains its existing behavior. File identity cannot detect in-place modification or guarantee detection of a reused inode.

Linux tests passed for ownership accounting, real binary and JSONL files, valid reads, substituted and unregistered paths, injected replacement and restoration, rotation and concurrent queries over 65,536 records under ten seconds. All 3 selected mutations died. Make check passed at 96.6% aggregate coverage. Windows amd64 and macOS arm64 storage tests cross-compiled. Native execution remains pending. The directory-wide second-pass history miss is a separate open investigation.

### Trace retained history samples

- [x] In a temporary Linux overlay, associate sampled sequence numbers with actual segment names and compare them with the exact files selected at both passes. Record missing files, cache state and latency.
- [x] Compare the live HDD result with the retention window. Keep all original gates and record any inconclusive result.

At 25f98e8 the first eight sample pairs found the correct segment and packet. Query 8 missed on its first pass after 187 ms. The sampled timestamp had no logged append at the start of that read. The run rejected 517,042 records at the full queue and acknowledged 95,750/s. The last sampled kernel and device counters were zero. This run does not explain the separate second-pass miss.

### Narrow history decoding

- [x] Reproduce segment reads materializing out-of-window packets on both cold and warm queries. Measure time and allocation costs for one matching binary packet.
- [x] Validate and index every record but retain only matching packets. Ensure raw frame bytes remain independent and full-segment reads are unchanged.
- [x] Check inclusive boundaries, cold and warm lookups, corrupt records outside the window, repaired segments, concurrent history load, mutation, make check and live HDD history.
- [ ] Achieve repeatable lossless HDD results and determine the cause of the earlier second-pass miss.

At 25f98e8 an inclusive two-record query returned all four records from the internal segment decoder in both formats. The archive reader filtered them later. The decoder now validates and indexes records before filtering, and reuses the binary body buffer only for discarded records. On a cold exact lookup of one of 3,500 binary packets, make benchmark-history measured 7.165 ms and 7,289,927 allocated bytes before and 3.190 ms and 392,582 bytes after. This microbenchmark uses a fresh reader with an OS-cached file.

Linux unit and integration tests passed for both formats, exact boundaries, out-of-window corruption and repair, concurrent queries and stress. Four selected Gremlins mutants died. A separate temporary mutation that reused the raw buffer after returning a packet failed TestSegmentWindow. Make check passed at 96.6% aggregate. The two isolated history trials and subsequent full suites each used six million frames per workload on the workspace HDD.

| Trial | Acknowledged/s | Queue drops | Worst p95 |
|---|---:|---:|---:|
| Isolated history | 104,779 | 0 | 16.55 ms |
| Isolated entropy history | 104,813 | 0 | 16.83 ms |
| Sustained history | 104,749 | 0 | 20.96 ms |
| Sustained JSONL | 72,929 | 1,785,543 | 17.31 ms |
| Sustained binary | 104,880 | 0 | 16.19 ms |
| Entropy history | 102,006 | 129,593 | 15.95 ms |
| Entropy JSONL | 104,881 | 0 | 16.73 ms |
| Entropy binary | 87,347 | 943,473 | 16.29 ms |

All eight trials received every input and ended with no pending or failed writes. Last sampled kernel and device counters were zero. Both full suites failed the zero-loss gate. The repeated entropy history trial missed query 62 on pass zero. Neither these trials nor the diagnostic trace reproduced a second-pass miss. Disk contention varies, so the lookup microbenchmark is the direct evidence of the optimization.

### Binary codec allocations

- [x] Profile cold reads and benchmark the encoder at 85e207d.
- [x] Reduce measured allocations without changing serialized bytes. Check invalid and truncated fields, exact wire layout, large records, disk recovery, concurrent load, mutation and make check.
- [ ] Resolve the separate sustained archive queue losses.

At 85e207d both encoder microbenchmarks reported zero allocations per record. A cold query profile attributed allocations to the bytes buffer, fixed field decoding and conversion of interface, protocol and summary to strings. Decode the ports directly from the input slice, check the signed length and required flags byte, then copy text only for matching packets. An unmatched valid packet still supplies its timestamp to the index. No change to encoding.

For the same cold exact query of 3,500 records, make benchmark-history changed from 3.190 ms, 392,582 bytes and 17,554 allocations to 2.190 ms, 140,018 bytes and 57 allocations. Linux tests passed for unit wire layout, integrated readback, matching and nonmatching timestamps, malformed trailers, large records, corruption recovery and concurrent reads. All 5 selected mutations died. Make check passed at 96.6% aggregate coverage.

Both six-million-frame live HDD history trials failed load acceptance. Numbered input acknowledged 52,242/s with 2,988,403 queue drops and 16.90 ms worst p95. High-entropy input acknowledged 92,540/s with 705,265 queue drops and 16.20 ms worst p95. Both reported first-pass history misses and retained sequence gaps. No failed or pending writes remained and the last sampled kernel and device counters were zero. The decoder optimization does not establish lossless capture.

### Sequential HDD service measurements

- [x] Measure sustained buffered sequential writes plus final fdatasync and direct sequential writes on private temporary workspace files. Compare measured rates with existing archive output volumes and observed queue coverage.
- [x] Distinguish the physical write test from the application gate. Keep retention, capture and queue requirements unchanged.

- [x] Compare paced writes to a fixed 1 GiB temporary file using position-based writes and shared mappings. Match the actual archive fixture sizes, the 128-record batch limit and the 105,000/s offered rate. Track accumulated schedule lag and read back the final ring after reopening. This synthetic control excludes the live capture, index and recovery code.

At 9f4ce3f the shared WDC WD6003FZBX rotational disk on ext4 accepted 6,144 MiB of buffered 1 MiB writes to a temporary file in 2.790 s. Final fdatasync took 46.659 s (130.28 MB/s including sync). A separate 2,048 MiB single-outstanding O_DIRECT trial took 21.624 s plus 3.660 s for fdatasync (84.93 MB/s including sync). The slowest direct write took 1.583 s. Neither rate is a hardware maximum. They include shared host contention. Live acceptance flushes to the OS, without fdatasync per trial, and expired pages may never reach the disk.

A temporary Go control preallocated a private file with as many complete 128-record batches as fit in 1 GiB. It offered six million records at 105,000/s with synthetic incompressible bytes and a sequence per batch, overwriting the oldest slot on wrap. Rates correspond to 1,156 or 1,644 bytes per record measured by the encoder benchmark. Every final retained batch matched byte for byte after unmap, close and reopen. The control continued after delays to measure accumulated lag without actually allocating a pending queue. It excludes capture, directory scans, decoding, index, generation safety and terminal work.

| Method | Bytes/record | Elapsed | Slowest write | Peak schedule lag | Batches beyond 476.19 ms |
|---|---:|---:|---:|---:|---:|
| WriteAt | 1,156 | 92.585 s | 982.83 ms | 71.554 s | 46,090 |
| WriteAt | 1,644 | 57.142 s | 732.06 ms | 733.28 ms | 1,167 |
| Shared mapping | 1,644 | 57.157 s | 583.25 ms | 583.79 ms | 119 |
| Shared mapping | 1,156 | 57.163 s | 301.75 ms | 301.96 ms | 0 |

The order was sequential and contention changed. This does not rank the methods. Three of four exceeded the nominal queue interval even with a single preallocated file. Neither mapping nor a larger queue alone establishes sufficient sustained bandwidth. Retain current production defaults and acceptance gates pending a storage or memory decision. Any larger queue trial must still include shutdown, retain the historical query stride, and report unavailable samples as failures.

### HDD queue sensitivity

- [x] Compare the production queue with a temporary fourfold queue overlay on high-entropy history and binary inspection. Keep all six million frames, historical reads, latency and drain assertions. Leave shipped settings and the independent retired-file limits unchanged.

At bb099c5 on rotational sda4, the Go overlay changed only ArchiveQueueCapacity (50,000 to 200,000) and pendingPayloadLimit (64 to 256 MiB) in internal/capture/pipeline.go. At the offered 105,000/s this extends nominal buffering from 476 ms to 1.905 s. The payload cap excludes metadata and queue storage. Both builds retain 128 records per batch, two pending closes and the 64 MiB retired-file ceiling. The high-entropy Linux loopback tests ran sequentially with workspace temporary files, in table order. Each offered six million frames. Rates include shutdown. History checks both reads every 75,000 frames even when a larger queue could still hold the packet.

| Workload | Slots | Acknowledged/s | Dropped | Worst UI p95 ms | Result |
|---|---:|---:|---:|---:|---|
| History | 50,000 | 104,011 | 48,594 | 17.10 | Failed, query 27 missed |
| History | 200,000 | 104,601 | 0 | 17.13 | Passed |
| Binary inspection | 50,000 | 101,467 | 7,873 | 19.68 | Failed |
| Binary inspection | 200,000 | 104,878 | 0 | 20.12 | Passed |
| Binary inspection | 200,000 | 104,879 | 0 | 16.65 | Passed |
| Binary inspection | 50,000 | 104,885 | 0 | 15.80 | Passed |
| History | 200,000 | 104,828 | 0 | 15.36 | Passed |
| History | 50,000 | 104,782 | 0 | 16.15 | Passed |

All four overlay trials passed, as did both default repeats. Both initial default failures were full queue rejections with zero payload limit rejections. These samples cannot isolate the contribution of extra capacity from varying shared disk contention. Measure peak outstanding records and queue age under contention before changing the default. A backlog exceeding one history stride risks unavailable reads. This experiment does not qualify JSONL, numbered payloads or physical NIC capture.

### Time in the archive queue

- [x] Measure peak pending frames, payload capacity and elapsed time from acceptance through batch completion with a diagnostic fourfold queue overlay. Run both sustained suites unchanged against the workspace HDD and check historical availability.

- [x] Reproduce the retained suffix verifier cutting off late frames on an overrun. Check through actual terminal completion while preserving the full planned window and independent deadline failure. Test valid, missing and damaged late frames against a real archive.

At 799687f a temporary Go overlay kept the previous 200,000 slots and 256 MiB pending payload budget. It timestamped each admitted eviction with the monotonic clock and measured the oldest slot at batch completion under the pipeline mutex. The maxima include in-flight writes. Instrumentation adds overhead. The private Linux loopback suites ran on rotational sda4 with six million 1 KiB payloads per row in the order below. The final sampled kernel and device counters were zero. Acknowledgment rates include shutdown.

| Payload and workload | Peak frames | Peak payload bytes | Max age ms | Acknowledged/s | Drops | Worst UI p95 ms | Result |
|---|---:|---:|---:|---:|---:|---:|---|
| Entropy history | 632 | 673712 | 3.47 | 104726 | 0 | 15.83 | Passed |
| Entropy JSONL | 5345 | 5697770 | 88.54 | 99173 | 0 | 17.70 | Deadline and suffix failed |
| Entropy binary | 45973 | 49007218 | 438.05 | 104850 | 0 | 16.63 | Passed |
| Numbered history | 111181 | 118518946 | 1058.26 | 104897 | 0 | 16.68 | Query 68 missed |
| Numbered JSONL | 200128 | 213336448 | 11257.03 | 57857 | 2531554 | 16.57 | Full queue and retained gap |
| Numbered binary | 200128 | 213336448 | 6295.34 | 60113 | 2243219 | 15.96 | Full queue |

Both successful trials fit the existing queue. Numbered history reopened the full retained suffix but missed a disk sample during capture. The history test reads the archive directly, whereas interactive rewind also reads pending records. Preserve the disk gate. Contention varied across runs and the comparison cannot attribute stalls to the payload pattern. Extra buffering alone failed qualification. Keep the production limits unchanged.

The entropy JSONL input ran for 60.424 seconds. The verifier stopped reading at 60 seconds. The original temporary files are gone so the specific tail cannot be rechecked. A real archive fixture reproduced the same missing-tail error for intact and corrupted final packets one nanosecond after the planned cutoff. Readback now spans the longer of the planned window and actual elapsed time. The independent deadline remains unchanged. The normal binary inspection run at 95,096/s failed its ten-second gate after 10.516 seconds with no loss and successfully reopened sequences 136760 through 999999.

Retained unit, real archive integration, valid, corrupt, missing and fault recovery tests passed under the race detector. Live HDD stress and load qualification remains failed. make check passed with 96.6% aggregate coverage. make mutation passed its metadata checks and selected no Gremlins mutants for test-only changes. Three additional Go overlays using planned duration alone, elapsed duration alone and the shorter duration all failed the expected boundary assertions.

### Compression at actual flush boundaries

- [x] Measure submission sizes in the live writer without delaying any flush. Assess whether full-block results represent normal operation.
- [x] Replay the observed distribution with independent lossless compression, count expansion and verify decoded bytes. Keep existing on-disk formats and all acceptance gates.
- [x] Add a repeatable partial-batch benchmark for 1, 32 and 64 frames with correct per-frame accounting, bounded inputs and byte-for-byte readback. Keep the original 128-frame benchmark for comparison.

At c5fccd7 a temporary counter recorded submissions by size before pipeline persistence. The one-million-frame numbered loopback JSONL inspection failed with 73,442 drops and 83,180 acknowledgments/s. Its 10,825 submissions carried 925,558 evictions, averaging 85.50 frames with 37.24% of frames in full batches. Binary passed at 104,197/s with 21,795 submissions carrying 999,000 evictions, averaging 45.84 frames and 2.34% in full batches. Each run also retained 1,000 live frames for shutdown.

A temporary replay shuffled each histogram with a fixed seed and cycled through the existing 128-frame fixture. It used the corresponding real encoder and reset fast DEFLATE at each eligible submission. Stored size used the smaller of plain and compressed data, before any new container framing. One block of each eligible size was decoded and compared byte for byte during timing. All matched. The same observed numbered batch sizes were used for both payload distributions. These are in-memory rates, excluding disk, index, rotation and capture. They cannot predict the changed submission distribution of a slower writer.

| Format and body | Plain bytes/frame | All compressed bytes/frame and frames/s | Compress 32+ | Compress 64+ |
|---|---:|---:|---:|---:|
| JSONL numbered | 1643.59 | 23.38 / 363118 | 65.37 / 379546 | 265.98 / 390194 |
| JSONL random | 1643.59 | 1038.74 / 120682 | 1054.33 / 120579 | 1129.15 / 135765 |
| Binary numbered | 1155.59 | 27.39 / 770089 | 187.08 / 823832 | 678.27 / 1423319 |
| Binary random | 1155.59 | 1048.94 / 161105 | 1063.60 / 193156 | 1110.02 / 371104 |

Only random binary expanded on some submissions (69 when compressing every batch). Independent compression still needs about 104 to 105 MB/s for random payloads at the target rate. Compression would require a distinct format, bounded decompression and index ranges aligned to blocks. Existing JSONL and binary files remain unchanged.

The new make benchmark-archive-partial target and original benchmark passed all 48 cases. Fast DEFLATE on random single frames reached 56,084/s JSONL and 34,984/s binary. At 32 frames the corresponding rates were 125,277/s and 159,615/s. Fixture tests and positive byte comparisons passed. An independent check reconciled reported rates with batch sizes and input bytes for every row. Temporary overlays damaged decoded bytes and substituted 128 frames for 32. Readback rejected the first and the external rate check detected the second. Integration and chaos are inapplicable to this isolated encoder benchmark. Sustained in-memory encoding passed through the 128-frame bound. Live HDD JSONL load remains failed. make check passed at 96.6% aggregate coverage. make mutation passed metadata checks with no Gremlins targets in test-only code.

### Archive batch writes

- [x] Count underlying file writes for a full 128-frame UDP fixture in each format. Check reuse across rotation and read back both segments.
- [x] Keep flush, retention and error handling intact. Check unit, integration, positive, negative, stress, chaos, live load and mutation coverage.

At 0a578ee a counted file writer observed two writes per 128-frame fixture and a new buffer after rotation in both formats. A reusable 256 KiB buffer now handles each fixture in one file write with 128 KiB extra capacity per initialized writer. This changes neither encoded size nor flush frequency. Larger batches or rotation can still cause multiple writes. The race suite passed real two-segment readback, timestamp and payload comparisons, retention stress and rotation fault recovery. The selected Gremlins mutation died.

Both Linux private loopback suites ran on the shared workspace HDD with unchanged queue limits. Six million inputs per trial. Rates include shutdown.

| Trial | Acknowledged/s | Queue drops | Worst UI p95 ms | Result |
|---|---:|---:|---:|---|
| Numbered history | 104835 | 0 | 16.06 | Passed |
| Numbered JSONL | 97180 | 440146 | 16.51 | Failed |
| Numbered binary | 104861 | 0 | 16.10 | Passed |
| Entropy history | 104788 | 0 | 16.14 | Passed |
| Entropy JSONL | 86708 | 1007361 | 15.79 | Failed |
| Entropy binary | 104849 | 0 | 16.70 | Passed |

Both JSONL trials hit the slot ceiling with zero payload-limit rejections. Numbered JSONL reopened an intact suffix despite earlier losses. Entropy JSONL also had a retained gap. No failed or pending writes remained. Load coverage remains incomplete. Contention varied and a single pass per binary workload cannot establish a sustained speedup or repeatability.

make check passed with 96.6% aggregate coverage.

### Sequential JSONL storage control

- [x] Compare actual JSONL bytes and independent gzip members on high-entropy frames at 105,000/s with an isolated temporary Go overlay. Include final sync, reopened verification and lag relative to current queue capacity. Keep the live gate independent.

At b46b2df a 1,066-byte capture uses 1,424 base64 characters for Raw alone, or 142.4 MB/s at 100,000 frames/s before metadata. The measured 130.28 MB/s including sync was one shared HDD observation, not a device ceiling. The current retention writer flushes to the OS and can retire files before writeback. This separate control forces all data to disk via a final file sync.

A temporary overlay used the production JSONL encoder with blockFrames(true), cycling through 128 deterministic high-entropy bodies, replacing the final eight bytes with the frame number and setting timestamps at the offered rate. Each 64-frame batch used one file write at a scheduled 105,000 frames/s. Independent gzip members reset the fast compressor at each batch. Both variants hashed the uncompressed bytes before writing. Readback reopened the file, read each recorded byte range independently, and checked decoded length, end of stream and digest. This control excludes live capture, UI, index, segment rotation, retention and concurrent history. It continues after a missed deadline to count accumulated lag relative to the 50,000-slot queue. It never buffers the entire input. Each run writes six million records to its own temporary file on the shared ext4 HDD.

| Format | Bytes | Frames/s before sync | Frames/s through sync | Slowest write | Peak schedule lag | Batches over 476.19 ms |
|---|---:|---:|---:|---:|---:|---:|
| Plain JSONL | 9861936451 | 82746 | 39220 | 612.60 ms | 15.379 s | 40044 |
| Independent gzip JSONL | 6238731807 | 94179 | 88852 | 467.08 ms | 6.566 s | 78427 |

Both reopened all 93,750 batches correctly and failed the rate and backlog requirements. Plain elapsed time was 72.511 s before sync and 152.982 s through close. Compressed elapsed time was 63.709 s and 67.528 s respectively. The second file was 36.74% smaller. Disk contention changed between these sequential runs, so the timing difference cannot be attributed to compression alone. Even though no compressed write exceeded the nominal queue interval, accumulated lag greatly exceeded it. Do not adopt gzip as a standalone fix. Further experiments should separate compression CPU time from writer backpressure and keep the same ordered verification. No production settings or archive formats changed.

### Portable TCP payload identity

- [x] Inject stale raw bytes while preserving timestamps in a temporary overlay. Confirm the existing constant-body test cannot detect the substitution.
- [x] Add an independent high-entropy retention workload with unique payloads, TCP checksum generation and exact reopened suffix checks. Keep the original workload and budgets across Linux, macOS and Windows CI.
- [x] Verify fixture correctness, positive and negative archive integration, rotation stress, failure recovery, throughput, UI latency, mutation controls and repository checks.

At 0396669 a temporary overlay substituted the first submitted raw frame for every subsequent archive write while keeping timestamps intact. The constant-body test passed at 104,989/s. The added entropy workload rejected the identical fault at retained sequence 974078 even though the writer acknowledged 1,000,000 records at 104,977/s. The portable workload generates fresh TCP checksums from a deterministic 1 KiB body with a sequence suffix. A separate generator reconstructs expected frames for reopened readback. The old fixed-body test remains in the same make target. CI also runs the new case explicitly on Windows.

Linux checks passed for checksum validity, distinct sequence markers, fixed zero payloads and regeneration from retained sequence numbers. On tmpfs both million-frame runs passed. On workspace ext4 HDD storage the fixed and entropy runs acknowledged 104,983 and 104,980 frames/s respectively, with model p95 of 4.38 and 4.06 ms. Both reopened sequences 974078 through 999999. The separate fixed TCP terminal workload reached 104,842/s with 16.88 ms worst p95. The six-million-frame entropy run on the HDD reached 104,996/s with 4.05 ms model p95 and verified sequences 5975200 through 5999999. All these runs had zero losses. The 32 MiB rotating archive can expire pages before physical writeback. These are generated TCP workloads without a NIC. They do not qualify the 1 GiB live workloads.

The repeat through make performance-retention-entropy failed. The queue dropped 9,336 frames and the archive acknowledged 5,990,664 records at 104,631/s. The slowest batch took 336.17 ms. Model p95 was 4.16 ms. The throughput gate stopped before retained readback. Sustained load qualification remains incomplete. Linux make check passed with 96.7% aggregate coverage, including the existing fault recovery suite. The performance-tagged linter passed. make mutation passed the metadata checks with no Gremlins production targets. The explicit stale-data control above exercised the test change. Windows amd64 cross-compilation passed. Native Windows and macOS results await CI.

### Retained suffix after a failed performance gate

- [x] Inject a reported queue loss and stale payload together. Require the portable workload to report both the capture failure and the independently detected retained mismatch.
- [x] Preserve all thresholds and measure before verification. Run the original and high-entropy workloads, failure controls, rotation stress, mutation and repository checks.

At f69ff40 a temporary overlay reported one queue rejection and substituted stale raw bytes for every archive submission. The test reported only the capture failure. After recording elapsed time, the portable workload now schedules readback before evaluating capture results. The identical injection produced both the capture failure and a mismatch at retained sequence 974078. The independent acknowledgment, loss, drain, UI latency and elapsed time requirements remain unchanged.

The performance-tagged linter passed. On the workspace HDD the original and entropy million-frame TCP runs acknowledged 105,000 and 102,394 frames/s with zero drops and reopened sequences 974078 through 999999. The six-million-frame entropy test acknowledged 104,993/s with 4.64 ms model p95 and zero drops. It reopened sequences 5975200 through 5999999. This test-only change does not resolve earlier queue loss or qualify sustained live capture.

Linux make check passed at 96.7% aggregate coverage including rotation and fault recovery. make mutation passed metadata checks with no Gremlins targets in test-only code. The combined overlay served as a negative control.

### Mixed archive directory scans

- [x] Measure a 32-segment archive alongside 4,096 unrelated files. Reproduce needless retention metadata capacity for unrelated names.
- [x] Filter before sorting and allocating file metadata while retaining fresh checks for every candidate. Validate unit, integration, positive, negative, stress, directory fault recovery, load, mutation and repository checks.

At 4bcd976 a 32-segment directory with 4,096 other entries allocated a metadata slice for 4,128 files. Filtering the bare names before sorting reduced capacity to 32. The selection predicate is unchanged and every candidate still receives a fresh Lstat. This avoids sorting unrelated outputs and reserving file metadata for them, but directory enumeration still creates their names.

| Entries | Before µs/scan | After µs/scan | Before bytes/scan | After bytes/scan |
|---|---:|---:|---:|---:|
| 32 archives | 92.12 | 88.39 | 17662 | 17658 |
| 1024 archives | 2792.08 | 2737.78 | 569515 | 569555 |
| 32 archives and 4096 unrelated files | 1975.86 | 1282.71 | 777933 | 345936 |

An HDD overlay generated 4,096 empty PCAPNG outputs beside the 32 MiB rotating archive before the portable million-frame entropy workload. Both versions failed. The original acknowledged 55,076/s with 425,214 drops. The filtered version acknowledged 72,769/s with 262,653 drops. Both detected gaps on readback. Separate trials on a shared disk cannot isolate time savings. The mixed-directory load gap remains open. Race checks for candidate ordering, mixed extensions, invalid paths, disappearing directories and replacement recovery passed. Both selected mutations were killed.

Ordinary workspace HDD retention passed both million-frame workloads with 104,993 and 104,979 acknowledgments/s and zero drops. make check passed at 96.7% aggregate coverage.

### Linux directory enumeration control

- [x] Compare the existing directory reader with a temporary Linux overlay that filters raw directory entries before allocating candidate strings. Preserve all candidate metadata, sort, rotation, queue and retention checks.
- [x] Measure ordinary and mixed-directory costs and repeat the mixed live workload before deciding whether platform-specific parsing is justified.

At 2927b44 a Linux amd64 Go overlay read directory records into a 32 KiB buffer, bounded each record and name, and converted only candidate filenames to strings. It kept rooted enumeration, sorted candidate order, fresh Lstat checks and the existing eviction logic. Linux race checks passed for candidate filtering, invalid handles, moved directories and replacement recovery. The mixed stress run still failed, so the platform-specific reader remains outside production.

| Workspace ext4 directory | Portable µs/scan | Overlay µs/scan | Portable bytes/scan | Overlay bytes/scan |
|---|---:|---:|---:|---:|
| 32 segments | 128.69 | 111.78 | 21974 | 21874 |
| 1024 segments | 3331.59 | 3747.54 | 701114 | 699513 |
| 32 segments and 4096 unrelated files | 1912.98 | 1664.27 | 351068 | 21570 |

On tmpfs the mixed benchmark measured 703.00 µs and 145 allocations per scan with the overlay. The workspace ext4 scan alone exceeded both 1.219 ms between full batches at 105,000/s and 1.280 ms at 100,000/s. The workspace HDD million-frame high-entropy TCP overlay with 4,096 unrelated PCAPNG files acknowledged 840,271 records at 83,111/s with 159,729 queue drops and 3.96 ms model p95. Reopened frames disagreed at sequence 974289. These sequential trials are sensitive to contention. Reducing allocation alone does not address the cost of visiting every unrelated entry. Keep the portable implementation and fresh per-batch checks. Run make benchmark-retention on the intended filesystem when estimating the scan budget.

- [x] Expose a workspace-backed retention benchmark next to the default temporary directory control and verify both.

Both benchmark targets passed candidate checks. The portable mixed scan measured 1.318 ms with make benchmark-retention on tmpfs and 2.349 ms with make benchmark-retention-workspace on ext4. make check passed at 96.7% coverage. No production code changed.

### Event-invalidated Linux retention listings

- [x] Prototype per-writer reuse of sorted names on local ext4 between directory events. Verify current directory identity and fresh metadata on each scan. Fall back on watch errors and discard the list on any event, including overflow.
- [x] Compare the mixed HDD workload and ordinary retention. Exercise competing writers, external growth, create, rename, replacement, removal and close before considering production use.

- [x] Verify stable batches do not enumerate the directory anew using Linux directory access events. Require identity checks, fresh file sizes, exact eviction order, notification loss recovery, read failures, clean shutdown, unsupported filesystem fallback, stress, race, load and mutation checks before shipping.

- [x] Retain the temporary mixed-directory workload as an explicit workspace performance target, including a check that unrelated PCAPNG outputs survive archive rotation.
- [x] Document notification scope, resource limits, fallback behavior and reproducible measurements in the performance guide and decision record.

At 93b2ce5 an independent Linux IN_ACCESS observer detected a new directory enumeration even for an unchanged batch. An ext4-only temporary overlay passed the workspace mixed-directory workload at 104,972/s. The implementation uses a nonblocking inotify descriptor per active Linux writer on the ext filesystem family and tmpfs. The writer checks current directory identity and opens the directory every time. A notification of any kind, including queue overflow, invalidates the list. The watch attaches to the descriptor before enumeration. Every batch rechecks file metadata. The existing full enumeration path handles unsupported platforms and filesystems. No queue, batch, file cap, retention ordering or acknowledgment changes.

The same 4,096-file stress fixture passed twice with the new implementation, acknowledging 104,991 and 103,076 records/s. The permanent make performance-retention-mixed target verified all neighboring files were still present as empty regular files, checked the retained suffix and passed at 104,977/s and 4.34 ms model p95. Ordinary workspace make performance-retention-entropy passed at 104,994/s with six million frames. These workloads use a 32 MiB rotating archive.

Linux race tests passed stable listing reuse, real competing writers, creation, growth, rename, removal, directory replacement, fresh metadata, readback, a 256-event burst, watch removal, injected descriptor failure, recovery and procfs fallback. Store tests cross-compiled for Windows amd64 and macOS arm64. Gremlins killed all 12 selected mutations. These checks do not establish native non-Linux behavior.

The production queue and unmodified six-million-frame live loopback workloads on the shared ext4 HDD yielded the following results. All sampled final kernel and device counters were zero. No failed writes or pending records remained.

| Workload | Acknowledged/s including shutdown | Dropped | Worst terminal p95 ms |
|---|---:|---:|---:|
| Numbered history | 104726 | 0 | 16.37 |
| Numbered JSONL | 104870 | 0 | 17.49 |
| Numbered binary | 104885 | 0 | 16.19 |
| Entropy history | 104719 | 0 | 16.28 |
| Entropy JSONL | 104284 | 31494 | 16.06 |
| Entropy binary | 104833 | 0 | 15.89 |

Only entropy JSONL failed in these runs. All rejections were full slots despite a contiguous retained suffix. Variable shared HDD contention prevents attributing the live rates to one change. Lossless load qualification remains incomplete.

Final make check passed at 96.6% aggregate coverage and the tagged UI linter passed. Strict documentation built with the existing Material for MkDocs lifecycle notice.

### JSONL staging cost

- [x] Compare current append and a direct JSONL writer using the same real encoder and buffered output. Measure ordinary, batch-sized and large frames. Compare counts and decide whether to pursue byte and recovery testing before changing production.

At 6d7c927 a temporary append microbenchmark compared the existing encoder and buffer copy against a JSON encoder writing directly to a counted 256 KiB buffered discard sink. It checked encoded lengths each iteration. Median ns/frame across three samples for staged versus direct paths were 1840 versus 1849 for 1,066 bytes, 13215 versus 12825 for 16 KiB, and 193118 versus 178217 for 256 KiB. All six cases reported zero allocations per frame. No benefit for the target payload warrants changing encoder ownership and error handling.

### Retirement waits after directory changes

- [x] Measure close-capacity wait duration and coincident queue rejections with the event-invalidated directory listing in high-entropy JSONL inspection.
- [x] Compare a default-only pre-rotation overlay with unchanged storage, queue, readback and terminal gates before recommending a policy.

At 6d7c927 temporary Go overlays measured close capacity waits and simultaneous pipeline drops on six million high-entropy JSONL frames each. The current threshold reached 104,863 acknowledgments/s at 15.86 ms worst terminal p95, and the default-only early rotation reached 104,896/s at 16.52 ms. Neither waited for close capacity or rejected frames. Early rotation reached two outstanding closes compared to one. These trials cannot attribute prior losses to retirement. Keep the current policy.

### Peak queue usage

- [x] Preserve separate maximum pending frames and payload capacity across drain and failed writes. Measure only accepted evictions including batches in flight. Report both in the portable and terminal tests.
- [x] Check unit, real archive integration, positive, negative, stress, chaos recovery, load and mutation. Verify the counters require no extra allocation.

The new progress fields initially reported zero in the independent maximum test. Accepted evictions now update the two maxima under the existing pipeline mutex. Fixed tests verify raw capacity rather than slice length, separate peak times, no archive, a blocked in-flight record, excess submissions, failed writes and recovery. make test-pipeline passed under the race detector. make benchmark measured zero allocations for acceptance and half-full backlog. Two explicit make mutation controls that forgot earlier peaks failed as intended. Gremlins selected no mutations for the max expressions.

A high-entropy live JSONL run on the workspace HDD with the new measurements received six million frames at 102,112/s through shutdown. It acknowledged 3,388,609 records at 57,670/s. Peak pending was 50,128 frames, including 128 in flight, and peak payload capacity was 53,436,448 bytes. All 2,611,391 drops were full-slot rejections. Retained readback found a gap. No failed or pending writes remained. Worst UI p95 was 16.20 ms. The last sampled kernel and device counters were zero. This trial failed load acceptance. Different host contention between sequential runs prevents isolating a performance effect from the counters.

Linux make check passed at 96.5% aggregate coverage. Strict documentation built with the existing Material for MkDocs lifecycle notice.

### Operator visibility of queue pressure

- [x] Show current pending frames and independent frame and payload peaks in live archive help, preserving the packet table and offline views.
- [x] Verify real ingestion and drain, unarchived help, boundary values, fault handling, load and mutation coverage.

Both tests failed before rendering was added. Live archive help now shows pending frames and the separate maxima after drain. The Linux suite passed including ingestion, source errors, existing queue stress and writer fault tests. Coverage was 96.5% overall and the changed-line mutation gate killed 1/1. The binary terminal test acknowledged one million frames at 104,857/s through shutdown with zero drops or failures and p95 below 17 ms in both views. This short test does not establish sustained lossless HDD performance.

### High-entropy HDD repeat at e9de713

- [x] Repeat make performance-entropy on the shared rotational workspace drive. Compare whole-stream acknowledgments with reopened suffixes and terminal latency.
- [x] Correlate writer stalls with device activity and writeback during the same run before changing storage defaults.

Each Linux loopback trial received six million frames. All three failed. Each reached 50,128 pending frames and 53,436,448 payload bytes. Queue slots accounted for every rejection. No write failures occurred and the last sampled kernel and device drops were zero.

| Trial | Acknowledged/s through shutdown | Rejected | Worse UI p95 (ms) | Reopened suffix |
| --- | ---: | ---: | ---: | --- |
| Binary history | 100,946 | 224,096 | 16.69 | Contiguous from 5,893,011 |
| JSONL detail | 16,487 | 4,909,463 | 16.78 | Expected 884,097 and got 895,406 |
| Binary detail | 44,026 | 3,448,413 | 16.63 | Contiguous from 5,144,237 |

A contiguous retained suffix and even an average above 100,000 acknowledgments/s can coexist with earlier loss. Keep independent full-stream counts, sequence checks and the zero-loss gate. The trials ran sequentially under uncontrolled shared disk load, so their differences cannot isolate format overhead.

Use a temporary Go overlay on the existing entropy binary detail test. At writer completion checkpoints and slow writes, snapshot pending and rejected counts, sda sector and busy counters, and host dirty and writeback pages. Keep instrumentation out of the release build and treat shared disk activity as correlation only.

At 3ea4414, a temporary overlay sampled after each 10,000 records or batch taking at least 50 ms. Across 58,658 ms, sda reported 58,654 ms busy, 63.33 MB/s writes and 819 MB reads. Host dirty pages grew by 295,551. Intervals ending with a slow batch included 2,638,377 of 2,639,363 queue drops and had 2,126 to 18,611 pages in writeback at the endpoint. The longest batch took 1,555 ms. Busy time was near 100% even during lossless intervals. The shared device counters do not isolate application writes or prove throttling.

A second overlay timed WriteBatch phases. Among 115 slow batches the summed whole milliseconds were 82 for append including rotation, 496 for flush and 38,403 for retention including retirement reporting. Intervals ending with retention of at least 50 ms contained 1,772,650 of 1,780,014 drops. Both runs failed retained sequence verification. Intervals include earlier operations between samples, so the drop counts indicate association only.

The third overlay timed capacity waits and unlink separately. All 14 waits concerned files larger than 32 MiB. Waits totaled 5,593 ms with a maximum of 774 ms. All 177 unlink calls individually took under 1 ms. Intervals containing a wait of at least 50 ms included 307,798 of 308,025 drops. The retained suffix passed but throughput was 99,463 acknowledgments/s. The two-file and 64 MiB limits remain unchanged. Next compare a segment threshold below half the byte limit under measured device contention, without changing release defaults.

### Segment threshold comparison

- [x] Compare 31, 32, 32 and 31 MiB thresholds in that order using the same six-million-frame binary detail workload and temporary phase instrumentation. Record device busy time, queue drops, close waits, UI latency and retained suffix integrity. Leave production defaults unchanged.

All four binary detail runs at 7d41154 acknowledged six million records, dropped none and verified contiguous retained suffixes. The instrumentation recorded elapsed whole milliseconds per capacity wait and sampled device counters at writer checkpoints. Device busy time varied considerably. Lower wait times in this sample do not establish that reducing segment size fixes loss.

| Threshold (MiB) | Busy % | Peak pending | Capacity waits | Longest wait (ms) | Acknowledged/s | Worst p95 (ms, rounded up) |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 31 | 99.3 | 49,183 | 2 | 22 | 104,762 | 16.11 |
| 32 | 27.3 | 2,181 | 1 | 6 | 104,879 | 16.19 |
| 32 | 24.2 | 21,639 | 6 | 198 | 104,839 | 16.32 |
| 31 | 16.3 | 20,618 | 0 | 0 | 104,890 | 17.05 |

- [x] Repeat make performance-entropy without instrumentation, overriding only the two detail tests' MaxFileBytes to 31 MiB. Keep the explicit 4 MiB history workload.

The uninstrumented comparison failed overall. The 4 MiB history workload missed query 73 and dropped 86,775 records because the queue filled, despite acknowledging 102,305/s. Both 31 MiB detail trials passed with all six million records and retained suffix checks. JSONL acknowledged 104,303/s and binary 104,217/s. Worst UI p95 across the three runs was below 17 ms. Keep the default unchanged while the smaller history workload still loses records and the 32 MiB controls also pass intermittently.

### History writer contention

- [x] Profile writer mutex acquisition, rotation, flush, retention and history reads during the original six-million-frame entropy history gate. Retain the full-stream, history and suffix checks.
- [x] Compare against a separate temporary file on the same HDD receiving a 16 MiB synced write per 75,000 source frames via an independent worker. Keep this stress probe distinct from acceptance results.

At f99ca0b the instrumented history test passed all 158 lookups and six million acknowledgments at 104,800/s. Device busy time was 53%. No writer mutex acquisition reached 1 ms. The slowest range read took 89.655 ms.

Two temporary stress overlays added an independent file on the workspace HDD. Each of 80 frame milestones queued one 16 MiB write and sync. The worker drained on cleanup. These are stress results, separate from the baseline. Device busy time spans sampled writer checkpoints only.

| Stress probe | Device busy | Acknowledged/s | Dropped | Missed query | Worst p95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Phase sampling | 99.99% | 101,478 | 195,229 | 40 | 16.42 ms |
| Direct drop counter | 62.36% | 104,171 | 41,593 | 66 | 16.46 ms |

In the first probe 191,126 drops fell in intervals containing a close capacity wait of at least 50 ms. The longest writer mutex acquisition was 2 ms. In the second probe an atomic count of rejections immediately before and after each retirement.collect(1) showed 41,453 drops during five waits. The longest wait took 524 ms and accounted for 28,049 drops. With approximately 4 MiB segments, two outstanding closes fill the file allowance well before the 64 MiB limit. Both probes reopened contiguous retained suffixes despite loss. Neither safety limit changed.

### Repeatable shared HDD stress test

- [x] Add an opt-in Linux target for the separate synced writer, keyed to verified source frames. Check all writes and syncs, join before shutdown and verify the exact file size independently. Preserve original workloads.
- [x] Check event counts, failure handling and recovery, concurrent capture and real shared disk load. Run mutation and standard checks. Document the extra space requirement and record any failed gates.

Two Linux runs of make performance-shared-hdd passed with 104,838 and 104,757 acknowledgments/s, all 12 million records, peak pending counts of 1,135 and 780 and worst UI p95 below 17 ms. Earlier instrumented losses remain unresolved. The test changes no production behavior. Unlike the temporary probe it joins the competing worker inside the deadline.

The real file integration and positive, stress and load gates passed. Race-enabled negative and chaos checks surfaced closed writes and pipe sync failures, then drained remaining events on a healthy file. The isolated queue assertions passed. Linux make check passed at 96.5% and strict documentation built with the existing Material lifecycle warning. Gremlins selected no production mutants on this test-only change. Two temporary overlays independently removed the write and sync and both failed the focused test.

### Retention scan storage

- [x] Measure repeated writer retention checks with the default segment count and an oversized directory. Bound reusable storage to a normal rotation window and retain fresh metadata checks.
- [x] Keep reader snapshots independent. Check real file changes, scan failures, recovery, stress, live shared disk load, mutation and repository checks.

The writer reuses 33 entries under its mutex for a default rotation window. Matching names reuse the joined path. Every candidate is inspected again and snapshots own their metadata. Larger scans allocate independently. Retiring earlier would discard visible history before the cap was reached, so eviction timing is unchanged.

At 448b444 make benchmark-retention-workspace measured 116,819 ns, 20,434 bytes and 108 allocations per 32-file writer scan. With reuse it measured 94,052 ns, 12,274 bytes and 75 allocations. The 1,024-file case kept 3,084 allocations. Linux unit and real-file tests passed for exact capacity, overflow, resized files, independent snapshots, scan faults and recovery. Mutation killed 6/6 changes. make check passed at 96.6%. A shared HDD stress run acknowledged six million records at 104,806/s with no loss, 9,333 peak pending and worst p95 16.59 ms. Intermittent stalls during close remain unproven under heavier contention.

### Full HDD gate after writer scan reuse

- [x] Run both sustained suites sequentially at af7c6b3 on the rotational workspace filesystem with release defaults and no instrumentation.
- [ ] Resolve full-queue losses in history and JSONL before claiming lossless capture.

Each run received six million ordered inputs with zero sampled kernel and device drops. Numbered and high-entropy runs shared a host with varying competing I/O, so payload content alone cannot explain the different results. Only four of six trials passed. Both failures filled the queue with 53,436,448 payload bytes. Neither reported a failed write. History query 14 missed its sample. Both failed trials also had sequence gaps on retained readback.

| Trial | Acknowledged/s | Peak pending | Queue drops | Worst UI p95 (ms, rounded up) |
| --- | ---: | ---: | ---: | ---: |
| History | 104,825 | 2,329 | 0 | 16.83 |
| Detail | 104,853 | 3,330 | 0 | 16.03 |
| BinaryDetail | 104,861 | 12,839 | 0 | 16.72 |
| EntropyHistory | 93,580 | 50,128 | 597,997 | 17.41 |
| EntropyDetail | 57,878 | 50,128 | 2,610,576 | 16.26 |
| EntropyBinaryDetail | 104,592 | 41,117 | 0 | 16.18 |

### Packet summary allocation

- [x] Benchmark summary formatting during decode, checking exact output across missing endpoints, zero ports, scoped and mapped addresses, long zones, timestamp offsets and negative lengths.
- [x] Reduce intermediate allocations without changing stored or displayed text. Check unit, integration, negative, positive, stress, chaos, load, mutation and repository gates.

Compared with 3679bee, make benchmark-summary reduced ordinary IPv4 formatting from 1,330 ns and 288 bytes to 305 ns and 80 bytes. Scoped IPv6 went from 1,457 ns and 296 bytes to 590 ns and 80 bytes. Both fell from 15 allocations to one. Long zones can grow beyond the stack buffer. Exact-output tests passed before and after, including missing addresses and maximum port values.

Linux unit, integration, positive, negative, concurrent decode, malformed traffic, stress and load checks passed. make check reached 96.6%. Gremlins killed the zero-port mutation and temporary overlays independently substituting the wrong address, port, timestamp and address validity all failed the exact-output test.

One make performance-entropy run acknowledged all 18 million records including shutdown. History, JSONL detail and binary detail reached 104,201, 104,886 and 104,821 records/s, with peaks of 4,535, 7,438 and 659 pending frames. Worst PTY p95 was below 16.26 ms. The shared HDD load varies, so repeatability and the effect on storage stalls remain open.

### Live source payload coverage

- [x] Record the shared disk, numbered and high-entropy suites at b472225 before changing the workload verifier.
- [x] Verify the full body of every incoming live datagram, including frames that expire before suffix validation. Preserve separate sequence, drop and retained-data checks.
- [x] Exercise numbered and high-entropy patterns, damaged bodies with unchanged sequence numbers, malformed lengths, real capture, load, stress, recovery and mutation controls.

At b472225 the unmodified suite received 42 million frames in seven separate private-loopback workloads on the rotational workspace drive. The table includes whole-device busy time over the test through retained readback. This includes unrelated activity and does not measure the writer alone.

| Workload | Acknowledged/s | Peak pending | Queue drops | Worst p95 ms, rounded up | Drive busy % |
| --- | ---: | ---: | ---: | ---: | ---: |
| Shared HDD history | 104,817 | 3,767 | 0 | 16.12 | 23.6 |
| Numbered history | 104,776 | 6,374 | 0 | 16.54 | 6.1 |
| Numbered JSONL | 104,879 | 1,369 | 0 | 16.68 | 3.5 |
| Numbered binary | 104,889 | 1,938 | 0 | 16.16 | 7.4 |
| Entropy history | 104,784 | 1,702 | 0 | 16.30 | 4.5 |
| Entropy JSONL | 104,867 | 2,517 | 0 | 16.13 | 15.7 |
| Entropy binary | 104,426 | 50,066 | 2,706 | 16.00 | 79.2 |

The final run failed despite a contiguous suffix from sequence 5,144,882 onward. The previous high-entropy suite passed all three trials. Keep the lossless HDD goal open.

A temporary sender overlay flipped the first byte of sequence zero in make performance-loopback. The old test passed because the sequence was intact and the suffix started at 136,760. The new verifier reported the damaged payload at sequence zero after processing all one million frames. This additional check verifies the live input. Only the retained suffix and historical samples can be read back from the rotating archive.

With full input checks, make performance-loopback and make performance-shared-hdd passed at 104,212 and 104,832 acknowledgments/s respectively with zero loss and worst p95 below 16.16 ms. Unit checks damaged each of the 1,024 bytes independently for both patterns and checked restoration, wrong sequences and short input. Real capture, independent archive readback and fault recovery passed. Both targeted payload mutations were caught after updating the moved comparison site. Gremlins selected no production changes. make check passed at 96.6% and strict docs built with the existing Material lifecycle warning.

### Rewind during archive backlog

- [x] Benchmark a full pending window and a narrow search, preserving exact order and inclusive bounds.
- [x] Release the producer lock after capturing the ring view and pending count. Keep the commit lock until all pending reads and the archive snapshot finish. Test concurrent acceptance, wrap, clock jumps, failed reads, recovery, load, mutation and live capture.

At 97dafc8 a saturated 50,000-frame pending queue took 21.65 ms and 62.36 MB allocated per full lookup in make benchmark. The revised implementation measured 5.50 ms and 11.38 MB. Single-frame lookup went from 448 to 287 µs. The commit lock keeps existing pending slots stable while ingestion appends beyond the frozen count. The producer lock now covers the live snapshot and count only. The pending slots and payload limits are unchanged.

Unit, real archive integration, inclusive ranges, concurrent acceptance, wraparound, equal timestamps, a backward clock jump, unavailable directory and recovery passed under the race detector. The ordering fault and all 3 Gremlins mutations were killed. Linux make check passed with 96.6% coverage.

- [ ] Resolve the shared disk load failure. The six-million-frame run acknowledged 5,981,921 at 101,700/s and dropped 18,079 at full queue capacity. Worst PTY p95 was 16.20 ms. Reopened data was contiguous from 5,892,114 onward and last sampled libpcap counters were zero. This workload uses direct historical queries and help transitions. It does not measure the changed interactive rewind path.

### Fixed rewind rendering under ingestion

- [x] Reproduce redundant table formatting when a completed pipeline snapshot receives new live traffic. Measure 50,000-row refresh costs separately from initial query time.
- [x] Preserve progress, filtering, loading and live updates. Check valid, stale and failed reads, unit, integration, stress, chaos, latency and mutation coverage.

At a87e518 both archive formats rebuilt unchanged historical rows on a new arrival. A 50,000-row tick took 25.56 ms and allocated 17.67 MB. A completed pipeline snapshot at the current rewind point now keeps its rendered rows on capture ticks while counters update. Filters, pending scrubs, non-snapshot windows and return to live still update the table. The revised benchmark measured 4.52 µs and 13,840 bytes per tick.

Linux unit, integration, positive, negative, stress, rapid scrub and archive outage recovery tests passed. A 100-step race-enabled model load test measured 5.55 ms p95 from capture tick through cursor movement and View. This excludes initial load and actual terminal delivery. Mutation killed 2/2 selected changes. make check passed at 96.6% overall and 99.0% UI coverage.

### Rewind keyboard latency

- [x] Seed an indexed binary session with 50,000 1 KiB historical frames before starting the measured writer. Drive 20 scheduled left and live key pairs in the first four seconds of a million-frame TCP workload. Require the complete PTY frame with the historical count, independent acknowledgment of new input and the original latency and drain budgets.
- [x] Check marker handling, failures, scheduling, real archive integration, stress, recovery, mutation and repository gates. Keep the existing live workloads intact.

At 2195789 opening rewind measured 166.92 ms p95. The indexed reader now reserves space for fully contained groups, packs records into reusable blocks and decodes fixed fields directly. Rewind formats the table viewport on demand while retaining packet positions for selection. On rotational /dev/sda4 two runs measured 83.84 and 83.26 ms p95 opening 50,000 recently written frames and about 17.1 ms returning to live. Both acknowledged one million packets. The cache may hold recent history. Cold reads and larger windows remain unverified.

Linux unit, integration, positive, negative, stress and chaos tests passed, including malformed records, marker boundaries, archive failures and navigation. Mutation killed 15/15 selected changes. make check passed with 96.7% aggregate coverage. The live shared HDD load test acknowledged six million records at 104,775 frames/s with no reported drops and 16.12 ms live p95. Rotation retained the final 108,867 records. This trial does not establish sustained reliability across disks or physical interfaces.

### HDD acceptance at 9d18bbd

- [x] Run make performance-entropy, make performance-sustained and make performance-shared-hdd sequentially on rotational /dev/sda4. All seven trials passed with 42 million acknowledged records, zero reported loss and a maximum queue peak of 15,066. Per-trial rates and p95 values are in docs/performance.md.
- [ ] Verify longer uninterrupted capture. The seven approximately 57-second streams restarted capture between trials. Previous losses remain relevant to repeatability.

- [ ] Extend the existing shared HDD test with a separate five-minute budget. Check unit and negative verifier cases, real loopback integration, positive drain, rotation stress, competing writes and archive recovery, uninterrupted load and mutation. Keep the shorter gates.

The first soak timed out at ten minutes with the competing file blocked in Sync and the verifier waiting for its result. No capture count was reported. Host full I/O pressure exceeded 87% over the following minute. The aborted process left its temporary test directory behind.
- [x] Reproduce a stalled worker with a canceled context. Bound worker waits by the original capture deadline and preserve the separate shutdown margin. Check normal completion, underlying failure and recovery.

The canceled-worker regression timed out before the fix. Race-enabled cancellation, successful completion, error propagation and recovery checks now pass. Two manual Go overlay faults in cancellation and completion were caught. The pinned mutation target selected no production edits. Strict docs and make check passed with 96.7% aggregate coverage. Load remains incomplete until a new uninterrupted run passes.

### Endurance diagnosis at 01b6ae0

- [x] Inspect the interrupted run's surviving binary segments read-only. Regenerate and compare the 1 KiB high-entropy body of each retained frame and check sequence numbers.
- [x] Run the existing 30-million-frame target after the worker deadline change. Compare an instrumented run under identical archive limits.
- [ ] Resolve rejections under prolonged HDD contention and verify the unchanged load and history gates.

The interrupted run left 107,587 valid payloads between sequences 29,890,632 and 29,998,999. Segment 5,792 jumped from 29,927,069 to 29,927,851, a gap of 781. The dropped total for that interrupted capture is unknown.

Both subsequent runs received all 30 million frames with zero sampled libpcap drops, failed writes and pending records after shutdown. All rejections were due to full queue slots. The peak was 50,128 pending frames and 53,436,448 payload bytes in both runs.

| Run | Acknowledged | Rejected | Worst p95 (ms, rounded up) | Missed history query |
| --- | ---: | ---: | ---: | ---: |
| Unmodified | 29,834,104 | 165,896 | 15.92 | 251 |
| Temporary Go overlay | 29,263,933 | 736,067 | 17.47 | 197 |

The overlay incremented an atomic counter at pipeline rejection and sampled its change around each retirement.collect(1) and batch write. Sixty waits overlapped 652,218 rejections (88.6%). The longest lasted 889.79 ms. There were 66,919 rejections during that wait. These observations measure overlap on a shared drive. They cannot attribute all loss to a single cause. Both acceptance runs failed even though average acknowledgment rates exceeded 100,000/s.

At the same commit make test-offline and make test-offline-terminal passed. The compiled Linux browser left the PCAP and both PCAPNG byte-order fixtures unchanged and created no siblings.

### Queue sizing and simultaneous worker completion

- [x] Compare temporary builds with 250,000 slots and 256 MiB pending payloads and 62,500 slots with 64 MiB. Keep every disk, latency, history, loss and close constraint.
- [x] Reproduce a worker failure masked by a simultaneous deadline. Signal both workers before collecting either status, identify each failure and retain completed results. Verify unit, integration, success, error, concurrent deadline stress, fault recovery, HDD load and mutation cases.

At 2cb6550 temporary Go overlays changed queue slots and pending payload bytes only for these comparisons. Each row includes 30 million frames, 400 competing sync requests and the unchanged history, terminal and shutdown gates. The diagnostic variants additionally recorded the number of acknowledged records at the history snapshot. The last row used the revised worker reporting.

| Slots | Pending payload limit | Peak frames pending | Acknowledged/s | Drops | Worst UI p95 (ms, rounded up) | Result |
| ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 250,000 | 256 MiB | 50,187 | 104,958 | 0 | 16.08 | Passed |
| 62,500 | 64 MiB | 62,628 | 102,160 | 637,260 | 16.30 | History query 30 missed |
| 250,000 | 256 MiB | 126,200 | 102,809 | 0 | 15.89 | History query 156 missed |
| 250,000 | 256 MiB | 250,128 | 96,380 | 1,079,256 | 15.94 | Diagnostic run exceeded deadline |
| 250,000 | 256 MiB | 90,508 | 104,964 | 0 | 7.71 | Diagnostic run passed |

The first three runs reported maximum child RSS of 323,172, 259,724 and 461,120 KiB respectively across the build and test command. A 75,000-frame stride can be shorter than a backlog with the larger queue. The diagnostics did not conclusively locate query 156 at the time of its miss. Neither of the two diagnostic trials supplied that failure. Retain the existing defaults and the disk-only history requirement.

With a canceled context and a completed result, the old helper sometimes returned cancellation for success and disk failure alike. The new test reproduced both. Workers now receive end-of-input before either wait. A completed result takes precedence over cancellation. Ten race-enabled repetitions passed, including the blocked worker, normal completion, error and recovery cases. Temporary mutations removing cancellation, adding cancellation to a ready result and swallowing a ready error all failed the focused test.

Under default settings the six-million-frame shared HDD test reported history query 15 and 118,539 queue rejections. It acknowledged 5,881,461 frames at 102,816/s, with 16.34 ms worst p95 and zero sampled libpcap drops. Load coverage remains incomplete.

Linux make check passed with 96.7% aggregate coverage. The pinned mutation target selected no production changes for this test-only batch.

### Storage trials and offline model response at fcc3624

Six-million-frame shared HDD probes kept the queue, close and retention limits. Linux KEEP_SIZE preallocation rejected 198,573 frames. A private synthetic-only reuse probe synchronized same-process readers and recycled truncated files. A one-file pool also failed 9,234 writes and dropped 402,876 frames. Two vacant files removed write failures but still dropped 574,274 frames. Reuse cannot protect existing external readers. Early writeback via sync_file_range at rotation lost 3,237,611 and broke retained continuity. The unchanged build subsequently lost 98,103. Shared load varied. None of these experimental changes were adopted.

A temporary overlay sampled the writer and close threads' Linux wait channels on the first rejection and every 10,000 after that. All 29,017 rejections coincided with three close waits. Five close samples showed folio_wait_bit_common, one showed do_get_write_access and the writer waited on a futex in all three samples.

- [x] Measure filter application, clear and seek through model rendering on one, two and three million indexed 1 KiB TCP frames. Keep this independent of live PTY verification.
- [x] Verify unit, real-file integration, positive and negative filters, large selections, input corruption and recovery, latency and mutation coverage.

The one-million and two-million runs passed. With three million indexed PCAPNG frames, the original broad filter and clear exceeded 100 ms p95 at 101.99 and 107.17 ms. Preallocating positions brought those down to 80.76 and 14.17 ms. A repeat approached the limit at 97.24 ms for an empty result. Up to four workers now scan disjoint ranges, then compact offsets in file order. Clearing omits the packet metadata scan. Each selection reserves one integer per indexed frame even for sparse results, about 24 MB for three million frames on 64-bit hosts.

The final run measured 36.61 ms for all matches, 32.40 ms for no matches, 5.69 ms to clear and 29.23 ms to seek. These p95 values cover key handling through View after indexing. They exclude PTY delivery. Unit worker thresholds, parallel real-file order, positive and negative filters, stale input detection, restoration, race tests, compiled read-only PTY and model load passed. Worker-count assertions caught the surviving division mutation. Final mutation killed 10/10. Strict docs and make check passed at 96.7% aggregate coverage.

### Shared HDD service and loss visibility at 14a3648

A temporary Go control offered 128-record batches of 1,227 pseudorandom bytes per record at 105,000/s on /dev/sda4. A separate file received 16 MiB and Sync every 75,000 records. Six million sequential records took 57.14 s to submit, then 29.44 s to sync. Overwriting complete batches in 128 MiB of the same file in a separate trial gave 57.16 s plus 0.56 s to sync. During a 30-million-record circular run the longest WriteAt was 1.244 s. Maximum lag was 12.14 s and 14,488 batches exceeded the queue's 476.19 ms nominal buffer interval. These controls used neither capture nor archive rotation. They measure write service only and verify no retained packets.

- [x] Reproduce Help hiding losses under stalled disk writes. Keep aggregate totals on the main screen and identify each rejection cause during capture and after recovery.
- [x] Check unit counters, real terminal integration, zero and nonzero losses, stress beyond queue capacity, injected stalls and failures, sustained UI latency, mutation and repository checks.

At 14a3648 Help omitted two payload rejections or three full-queue rejections while the writer was stalled. Help now shares the shutdown counter breakdown and excludes raw storage errors. Race-enabled unit, integration, zero and nonzero counts, full-queue stress, blocked batch and failed write recovery checks passed. The one-million-frame synthetic TCP terminal run acknowledged 104,856/s with 17.2 ms worst p95 and zero reported loss. The mutation gate killed 1/1 selected change. Strict docs built with the existing Material lifecycle warning and make check passed at 96.7% aggregate coverage. No queue or storage behavior changed.

### Rewind during a blocked archive write

- [x] Reproduce missing queued packets during a blocked archive write. Preview buffered frames without waiting for storage. Preserve ordering, current filters, navigation, scrub cancellation and export gating.
- [x] Verify isolated window boundaries, real archive integration, positive and negative filters, full queue stress, blocked writer recovery, keyboard latency, mutation and repository checks.

At e275a4 a blocked first write left only the live ring visible in both JSONL and binary mode. Rewind now copies pending and resident rows while protecting queue slot reuse independently of the disk write. The preview is fixed for the outstanding request, may retain references to buffered payloads until replacement, and never authorizes export. The original disk snapshot still determines final rows.

Ten race-enabled blocked writer runs passed for both real archive formats. Unit window boundaries, filtering, tied timestamps, stale scrubs, return to live, concurrent queue wrap, injected stall recovery and load passed. With 50,001 buffered frames and a blocked first write, key through View measured 12.91 ms p95. The separate complete PTY measurement opened 50,000 historical frames in 83.54 ms p95 during one million synthetic TCP frames at 104,851/s with no reported loss. Mutation killed 6/6. Strict docs and make check passed with 96.7% aggregate coverage. Prolonged shared HDD loss remains unresolved.

### Rewind export after archive losses

- [x] Reproduce an omitted frame after a blocked writer fails and check the same window after revisiting. Verify unaffected windows remain exportable.
- [x] Cover queue and payload rejections, partial writes, bounded tracking, concurrent snapshots, real-file export, injected failure recovery, load, mutation and repository checks.

At cf3c690 a failed blocked write allowed a successful one-frame export from a two-frame preview on JSONL and binary. The session now tracks storage uncertainty by packet time across interface switches. A partial batch marks each submitted time uncertain because the writer reports only a count. Consecutive losses in one second share time bounds. At 1,024 intervals the oldest half merge conservatively, which may also block export between old losses. This does not recover dropped packets or infer timestamps for source drops.

Linux tests passed for interval boundaries, reversed time, separate complete windows, full queue and payload rejections, compaction under 4,096 loss intervals, real archive export rejection after revisiting, directory outage during switch and recovery. The first mutation run exposed missing failed-drain assertions. The final run killed 13/13. The one-million-frame terminal workload acknowledged 104,855/s with zero reported loss, 82.59 ms rewind p95 and 16.61 ms return p95. Strict docs and make check passed at 96.8% aggregate coverage. Long shared HDD endurance remains unresolved.

- [x] Maintain both history reads and retention checks after a miss during HDD load.

At e932b62, shared HDD capture dropped 87,444 of six million frames and stopped checking history at query 33. The verifier now drains every sample, reports each failed pass and checks the cap and eviction even after a miss. The next shared HDD trial passed with 6,000,000 acknowledgements, 104,817/s including drain, 16.57 ms worst p95 and 47,946 pending at peak. No writer change occurred between trials. Repeatable zero loss on rotational storage remains required.

### Shared HDD rotation and history comparisons at ed40c36

- [x] Compare 16 MiB and 4 MiB rotation in both orders at 128 MiB retention with the shared HDD workload.
- [x] Measure paired snapshot times and compare session index reuse with directory reads under competing writes.
- [ ] Demonstrate repeatable zero loss under shared HDD load. Preserve the two-file and 64 MiB retirement limits.

Temporary Go overlays kept the 1 KiB high-entropy payloads, 75,000-frame history stride and both reads. Each six-million-frame run issued 80 competing 16 MiB writes with sync. The two 4 MiB controls used the unmodified code.

| Rotation (MiB) | Peak pending | Drops | Misses / 158 reads | Worst UI p95 (ms) |
| ---: | ---: | ---: | ---: | ---: |
| 16 | 50,085 | 0 | 0 | 16.38 |
| 4 | 50,128 | 10,406 | 0 | 16.86 |
| 4 | 50,128 | 27,431 | 1 | 16.04 |
| 16 | 50,128 | 39,202 | 1 | 16.22 |

The 4 MiB miss at query 73 recovered on its second read. The second 16 MiB run found query 9 on its first pass only. Neither pattern proves permanent loss of that sample. Keep 4 MiB for the stress test.

Each endurance run used 30 million frames, 400 competing syncs and 4 MiB segments. Trace builds recorded the oldest and newest retained sequence at snapshot selection. Paired intervals include first-pass decoding and waiting for the second snapshot. They exclude second-pass decoding.

| Temporary build | Drops | Failed reads / 798 | Median paired interval (ms) | p95 interval (ms) | Worst UI p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Directory trace | 54,835 | 0 | 50.87 | 72.88 | 16.29 |
| Trace with writer bounds for closed segments | 14,123 | 0 | 2.14 | 4.43 | 16.04 |
| Session reader with writer lock during snapshot | 389,448 | 22 | Unmeasured | Unmeasured | 15.73 |

The bounds experiment matched file identity, size and modification time at rotation. Its shorter six-million-frame trial passed with 8,551 pending at peak. The UI already uses session bounds. Faster reads alone did not establish lossless endurance. Shared disk conditions varied between runs, so drop counts cannot establish causality.

A separate direct session reader experiment bypassed the commit boundary. It lost 2,131,186 frames and reported 78 corruption warnings, one replacement and 101 misses. Pipeline.Window serializes snapshot selection with persist. Repeating with the archive mutex around session snapshot selection yielded only missing samples and no corruption warnings. This approximation omits the UI's buffered tail. Keep the directory-wide history test and the live UI checks separate.

### Allocate pending records on demand

At 5f48719 five temporary shared HDD endurance trials each offered 30 million frames. The 1,000,000-slot, 1 GiB payload trials peaked at 47,129 and 66,590 pending with zero losses, but peak child RSS reached 574,380 KiB. A 75,000-slot, 80 MiB trial passed at 68,449 pending. A 50,000-slot control lost 284,408 frames and the 75,000-slot repeat lost 131,075. Keep the existing production budgets.

- [x] Allocate packet storage in bounded batches as backlog grows. Reuse cleared slots, keeping pointers stable during reads.
- [ ] Check idle storage, batch boundaries and reuse, ordered concurrent rewind, real archive reads, failure recovery, overload, mutation and sustained HDD load.

The initial idle-storage regression failed because the pipeline reserved every packet at construction. The queue now reserves pointer slots and allocates packet records 128 at a time up to 50,128, recycling cleared records after each write. The high-water metadata stays allocated until pipeline disposal. Packet backing buffers remain capped at 64 MiB.

On Linux amd64 make benchmark measured idle metadata falling from 9,626,352 to 803,554 bytes, and half-full from 9,626,326 to 5,620,453. At 50,000 waiting frames it rose from 9,626,327 to 10,412,772 bytes and initial fill rose from 7.66 to 11.05 ms. Steady half-full batches allocated zero bytes. Race-enabled pipeline tests passed, including full wrap, failed writes, recovery and preview during reclamation. All ten selected mutations were killed.

The 30-million-frame shared HDD trial with production limits dropped 119,924 frames, missed 8/798 reads and measured 16.56 ms worst p95. An overlay with a 1,000,000-slot ceiling and 1 GiB payload budget recorded all 30 million at 104,964/s with 16.16 ms worst p95 and 217,360 KiB peak child RSS. That run peaked at only 4,121 pending. It demonstrates low occupancy cost, not sustained stall tolerance.

### Compare bounded queue profiles without source overlays

- [x] Keep the default 50,000 slots plus one writer batch and 64 MiB payload limit. Enable a 1,000,000-slot and 1 GiB comparison through a separate performance target only.
- [ ] Verify profile bounds, disabled writers, partial failures, overflow, recovery, race safety, mutation and HDD endurance. Keep every capture, latency, history and retention assertion.

At bf79a05 the profile test initially observed only 50,000 slots for the large case. Default, large and unknown profiles now pass byte-boundary, drain and disabled-writer checks under the race detector. The five selected mutants died. The application keeps its default profile. Only the performance test exposes the larger queue.

| Large profile, 30 million frames | Acknowledged/s | Peak pending | Drops | Misses / 798 disk reads | Worst UI p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| First | 104,960 | 678,846 | 0 | 100 | 16.23 |
| With diagnostics | 104,734 | 71,433 | 0 | 0 | 16.90 |
| Repeat | 104,965 | 97,417 | 0 | 2 | 17.35 |

After a failed read the verifier now records the writer acknowledgment count. In the repeat, query 60 targeted zero-based sequence 4,500,000. After the first and second attempts the writer had acknowledged 4,486,897 and 4,489,713 records. Input was ordered and all 30 million were acknowledged at shutdown. Both snapshots preceded that record's commit. The first trial predates this diagnostic, so its misses remain unattributed.

- [x] Exercise live rewind of queued samples under the same HDD workload alongside the existing disk checks. Disk history load coverage remains incomplete.

### Check live rewind alongside disk snapshots

- [x] Send the same one-stride-old targets to an independent worker. Check the pipeline preview and the complete rewind command without delaying the capture producer.
- [x] Check exact bytes, duplicate and missing samples, errors and p95 time to first availability. Preserve disk, PTY and throughput gates. Exercise blocked writes and recovery under the race detector and run HDD endurance.

At cf77572 the harness now binds the model pipeline before the terminal starts for history trials. Capture still begins with the first frame. An independent worker times requests from enqueue through the first exact preview or completed match. It always verifies the complete result. Rendering is measured separately by the terminal checks. Five race-enabled runs passed including a blocked writer and subsequent real archive read. Seven manually injected verifier faults were detected, including accepting a duplicate across memory and disk. Gremlins selected no production changes.

| Profile | Frames | Queue drops | Live queries | Preview hits | Live p95 ms | Disk misses | Worst PTY p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Large | 30,000,000 | 0 | 399 | 0 | 2.59 | 0 | 16.41 |
| Large | 30,000,000 | 0 | 399 | 1 | 86.22 | 2 | 16.50 |
| Large | 30,000,000 | 0 | 399 | 0 | 77.87 | 0 | 16.36 |
| Default | 6,000,000 | 1,201 | 79 | 0 | 2.81 | 0 | 15.95 |

The second large run failed both disk reads at query 237. Sequence 17,775,000 was ahead of both acknowledgment counts (17,757,553 and 17,759,345). Every live query passed. This run recorded the number of preview hits only. Subsequent trials log query indices for direct attribution. The default run failed the loss gate. Neither queue profile has demonstrated repeatable full acceptance.

### Bound live ring query storage

- [x] Reproduce excess result capacity on a wrapped ring with tied and reversed timestamps. Measure empty, single and full queries against the original implementation.
- [x] Preserve inclusive filtering, arrival order and isolation from append and eviction. Run race, blocked writer, stress, mutation, HDD load and repository checks.

At 4898f52 the original Range allocated 376,833 to 376,834 bytes per lookup at 1,000 frames. Five wrapped-ring cases retained excess capacity. Counting under the read lock and copying only matches changed empty, single and full results from 86.40, 90.42 and 111.99 microseconds to 6.61, 12.69 and 57.85 microseconds with 0, 192 and 188,416 bytes allocated. Six selected mutants died.

The six-million-frame default shared HDD run passed at 104,778/s with 16.28 ms worst terminal p95. Large-queue endurance hit 1,000,128 pending, lost 1,080,473 frames, missed 265 disk reads, exceeded the competing sync deadline and recorded 138.11 ms live availability p95. Separate lookup work from disk waits before attributing latency.

- [x] Benchmark exact pending timestamps without disk. Avoid scanning ordered queue prefixes while preserving arrivals across tied and reversed clocks.

An exact timestamp lookup over a million pending frames originally took 17.89 ms. Ordered pending records now use binary search. Backward jumps and monotonic clock readings force scanning until the suspect prefix drains. The first candidate-bound test selected all five records for five narrow or empty cases. Tests now verify the boundaries, inclusive ties, chronology after partial and full drain, and concurrent ring wraps. The race-enabled ring, pipeline, blocked writer and live rewind tests passed. All 21 selected mutants died.

The follow-up make benchmark measured 297 ns per fixed target and 1.705 microseconds per moving target in the million-frame queue. Both exclude disk, terminal and the full live ring. A large-profile HDD endurance run acknowledged all 30 million records at 104,931/s and reached 895,374 pending. The worst PTY p95 was 16.22 ms. All 399 complete live results were correct. The 46 preview query indices matched exactly the 46 queries with 90 failed disk reads. Live first availability failed at 131.48 ms p95. The worker waits for each completed archive read before the next preview, so that measurement includes time spent waiting on earlier requests.

- [x] Distinguish delay behind earlier full reads from preview lookup and commit delay while preserving the scheduled response and disk gates.

### Preview while a prior archive lookup is blocked

- [x] Hold the writer through two requests and require both previews before release. Keep ordered complete reads and the independent disk gate.
- [x] Report p95 time from enqueue to preview, first availability and complete result. Verify missing and duplicate samples, injected stalls, recovery, load and mutations.

- [x] Reproduce slow full-window preview with one million records held through a stalled first write. Reduce temporary queue copies for ordered timestamp ranges and preserve the unordered fallback.

At 1ec69da the serial verifier supplied one of two previews before writer release. The UI already launches the archive command asynchronously. A bounded preview worker now measures both previews while all complete reads still run in request order. The timer includes queueing. Ten race-enabled repetitions passed and six injected timing, identity and integrity faults were detected. A large-profile run before optimizing rendering acknowledged all 30 million frames but missed nine disk reads. Its preview, first availability and completion p95 were 0.115, 68.01 and 69.19 ms respectively.

The million-frame blocked-writer test failed at 123.73 ms p95. Ordered queue intervals now copy directly and skip sorting when no live rows join them. Mixed or reversed clocks invalidate search until the uncertain prefix drains. The model clears references on cancellation and reuses one spare slice while stalled. A tick after drain releases the spare. Tests cover clock skew, timestamp ties, stale results, zero-time frames, scratch reuse and cleanup. All 28 initial production mutations died. Storing the clock type explicitly resolved two lint findings and all 25 final production mutations died. Blocked key-to-View p95 passed at 3.06 ms for 50,001 frames and 57.64 ms for 1,000,001 frames.

| Profile before clock type cleanup | Frames | Drops | Terminal p95 ms | Preview p95 ms | First availability p95 ms | Complete p95 ms | Disk misses |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Default | 6,000,000 | 0 | 16.10 | 0.107 | 2.03 | 2.03 | 0 |
| Large | 30,000,000 | 544,035 | 16.31 | 0.098 | 114.43 | 149.52 | 149 |

The large queue reached 1,000,128 pending frames. All rejections were due to full slots. No failed writes or sampled libpcap drops were reported. HDD endurance remains incomplete.

### Fit two default segments in the retirement budget

- [x] Reproduce a second retirement waiting for the first because both default 32 MiB segments exceed the threshold by the last record.
- [x] Split nonempty default segments before an encoded record crosses the threshold. Keep exact fits and oversized single records intact. Preserve explicit segment thresholds and both close limits.
- [x] Check real JSONL and binary retirement, boundary cases, ordered readback, rotation failure and recovery, race, mutation, load and repository checks.

At d72f03e a stalled first close blocked retirement of the second default segment. For a 4 KiB raw fixture the binary files were each 33,555,093 bytes and JSONL files were 33,557,376 bytes. The pair exceeded the 64 MiB limit by 1,322 and 5,888 bytes respectively. A smaller configured total also retained two records when the second crossed the clamped default by one byte. Default-sized rotation now considers the encoded length before appending. This changes eviction boundaries. Explicit limits still rotate after reaching the threshold. An oversized first record stays indivisible. The limits on outstanding closes and queue capacity are unchanged.

Both retirement cases and race-enabled tests passed for exact fits, explicit limits, oversized records, active retention, session readback and losing and restoring the directory at rotation. All nine changed-code mutants died.

| High-entropy workload | Queue drops before | Queue drops after | Acknowledged/s after | Worst terminal p95 after (ms) |
| --- | ---: | ---: | ---: | ---: |
| History | 3,820 | 0 | 104,836 | 17.13 |
| JSONL detail | 774,151 | 0 | 104,879 | 16.13 |
| Binary detail | 88,650 | 0 | 104,874 | 16.24 |

Each trial used six million 1 KiB UDP frames. The unchanged explicit 4 MiB history control also improved, so this comparison cannot isolate the effect of default rotation. A temporary comparison using the shared disk test with the default segment threshold and 1 GiB retention passed in binary at 104,824/s. JSONL lost 45,620 frames, missed one disk read and reached 236.98 ms first availability p95. The unmodified 30-million-frame shared HDD endurance target with explicit 4 MiB rotation lost 638,972 frames and missed 22 disk reads. Full endurance acceptance remains open.

## Shared HDD with default retention

- [x] Run both formats with default rotation and retention alongside synced writes. Keep the 4 MiB endurance control.
- [ ] Check history, retention and terminal latency under load. Require zero loss.

Measured on the workspace rotational disk against d1cf2b5 with the new test harness. Each trial sent six million high-entropy frames. The second pair reversed only the Makefile trial order using a temporary copy.

| Order | Format | Frames/s including shutdown | Queue drops | Worst terminal p95 (ms) | First rewind availability p95 (ms) |
| --- | --- | ---: | ---: | ---: | ---: |
| 1 | JSONL | 104,263 | 0 | 16.05 | 6.95 |
| 2 | Binary | 99,898 | 2,535 | 16.06 | 117.64 |
| 3 | Binary | 104,800 | 0 | 16.06 | 2.59 |
| 4 | JSONL | 104,336 | 0 | 17.24 | 7.49 |

Trial 2 also missed the competing sync deadline. All four reported zero kernel and device drops at the last sample. Order and format alone cannot explain the failures across these and the earlier temporary trials. Keep both the default comparison and the original frequent-eviction soak as acceptance gates.

### HDD endurance phase measurements at b4ce4f2

- [x] Compare frequent rotation, default retention and default rotation at the smaller retention cap over 30 million frames each.
- [ ] Eliminate loss during repeated write stalls and verify both retention profiles with the original history and latency budgets.

Temporary Go overlays counted queue rejections across individual writer operations. Each Linux binary run used the original 1 KiB high-entropy loopback workload and 400 competing 16 MiB sync requests. The first run used the unchanged soak settings. The second used TestSharedBinaryTargetRate with the soak build tag. The third omitted only MaxFileBytes from smallHistoryArchive. The two-file and 64 MiB retirement limits stayed in effect.

| Rotation / cap (MiB) | Acknowledged/s | Drops | During close wait | During flush | Missed reads / 798 | First rewind p95 (ms) | Worst terminal p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 4 / 128 | 85,873 | 4,234,861 | 3,958,791 | 73,425 | 185 | 199.71 | 15.87 |
| 32 / 1024 | 99,881 | 28,675 | 0 | 10,604 | 0 | 144.09 | 16.20 |
| 32 / 128 | 103,323 | 11,737 | 0 | 6,234 | 11 | 22.26 | 16.01 |

The first two runs missed the competing sync deadline. Their final file sizes accounted for 363 and 372 blocks respectively. The third completed all 400. No sampled kernel or device losses appeared. The first run spent at least 89.35 seconds waiting for close capacity, counting waits over 100 ms or overlapping a rejection. The third run's longest batch took 447.49 ms, shorter than the roughly 476 ms available with an empty queue at the offered rate. Measure residual backlog before successive stalls. The trials were sequential under variable contention. Overlap does not establish causation or justify changing the production limits.

All rejections in the third trial occurred in two batches. A 120.79 ms batch dominated by unlink ended 21.98 ms before a 438.84 ms batch lost 6,234 frames during flush. A 394.90 ms batch dominated by flush ended 5.46 ms before a 159.20 ms batch lost 5,503 frames. The second losing batch did not overlap any recorded flush, directory scan, lock acquisition, close capacity wait or unlink rejection. Its internal rotation steps were not individually timed.

### Linux writer retention scan

- [x] Keep reader identities intact and avoid retaining per-file stat objects after each writer batch.
- [ ] Check fresh sizes, special entries, missing files, directory faults, recovery, benchmarks, shared HDD load, mutations and repository checks.

At 1e19a0b the regression found retained stat objects for 1, 32 and 1,024 files. An initial Linux prototype used a directory-only descriptor and Fstatat without following symlinks for batch retention. Reader snapshots still receive fresh identities. A fault test caught the first implementation accepting a regular file in place of a directory for an empty listing. Directory loss, replacement and recovery now pass along with race-enabled retention checks. All five selected mutants were killed.

Three workspace samples per case gave median writer scan times of 102.13 µs before and 50.83 µs after for 32 files, and 3.75 ms before and 2.16 ms after for 1,024. The prototype measured 48.22 µs and 2.26 ms respectively in make benchmark-retention-workspace. Allocations dropped from 75 to 46 for 32 files.

| Prototype shared HDD trial | Acknowledged/s | Drops | Missed reads | Rewind first availability p95 (ms) | Worst terminal p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 30M binary, 4 MiB rotation | 92,804 | 2,155,025 | 91/798 | 94.04 | 15.80 |
| 6M default JSONL | 99,674 | 0 | 129/158 | 122.31 | 15.71 |
| 6M default binary | 104,783 | 0 | 0/158 | 16.84 | 16.98 |

Only default binary passed. The first two missed the competing sync deadline. The soak had a gap in the reopened suffix and 106.81 ms p95 to complete rewind. Lower scan costs do not establish improved sustained throughput on a shared drive.

The prototype failed depguard because store allows only standard library imports. Gosec also flagged its directory open. The implementation instead uses os.OpenRoot with a trailing separator so Linux rejects nondirectories before opening them. Root.Lstat checks each enumerated basename without following a final symlink. The writer keeps sizes only. Portable readers retain identities. The existing dependency rule stays in place. All four selected mutations were killed and race-enabled tests passed.

Before adding the trailing separator, the standard library prototype measured median scans of 88.23 µs with 110 allocations and 9,170 bytes for 32 files and 2.89 ms with 4,111 allocations and 509,221 bytes for 1,024. These scans allocate more objects but fewer bytes than the original full-path lookups.

The final standard library path measured 86.49 µs, 9,298 bytes and 111 allocations for 32 files and 2.60 ms, 509,348 bytes and 4,112 allocations for 1,024. The original full-path medians were 12,306 and 615,542 bytes respectively.

| Standard library shared HDD trial | Acknowledged/s | Drops | Missed reads | Rewind first availability p95 (ms) | Worst terminal p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 6M default JSONL | 95,872 | 241,878 | 142/158 | 227.92 | 16.16 |
| 6M default binary | 103,493 | 0 | 0/158 | 132.00 | 16.23 |
| 30M binary, 4 MiB rotation | 94,964 | 2,807,917 | 123/798 | 151.84 | 16.00 |

All three missed the rewind budget. The default JSONL trial also missed the competing sync deadline. Full HDD load coverage remains incomplete. These sequential trials cannot isolate changes in host contention.

### Reuse writer timestamp groups for rotated history

- [x] Prove narrow committed history has offsets before first decode. Keep active, legacy, unowned and changed files on the validated scan path.
- [ ] Verify both formats, rewrites, replacement, truncation, deferred reads, faults and real HDD workloads with race, mutation and repository checks.

At af58691 neither format had timestamp bounds on the first committed snapshot of a rotated segment. After the final rotation flush, the writer refreshes the indexed owner's metadata from its open handle. A writer-backed directory reader can share the completed groups if their last offset covers the whole file and identity, length and modification time match. Deferred reads recheck the same generation. These are metadata checks and cannot detect same-inode rewrites preserving size and modification time. Active segments and files without a matching index still take the full validation path. No change to session export checks.

The cold lookup benchmark uses a single timestamp in 4,096 1 KiB records and another active record. Fresh directory and writer-backed readers open the same files. JSONL took 30.59 and 1.82 ms respectively, binary 2.46 and 0.26 ms. Race-enabled rotation, concurrent retention, snapshot isolation, damage recovery and missing group checks passed. All nine selected mutations were killed.

| Shared HDD workload | Acknowledged/s | Queue drops | Missed reads | First rewind p95 (ms) | Worst terminal p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 6M default JSONL | 100,969 | 213,839 | 7/158 | 107.25 | 15.74 |
| 6M default binary | 99,921 | 0 | 0/158 | 133.01 | 15.90 |
| 30M binary, 4 MiB rotation | 101,444 | 998,742 | 34/798 | 174.54 | 15.95 |

All three failed the live rewind budget. Default binary missed the competing sync deadline. Contention varied between trials, so the lookup benchmark gives stronger evidence of the effect of sharing groups than the change in missed reads. Full load coverage remains incomplete.

### Rewind line navigation under concurrent coverage

- [x] Address duplicate viewport rendering on line moves and verify row boundaries, selection and the unchanged navigation budget under race and coverage.

The first full coverage run saw 134.89 ms p95 in TestRewindRefreshLoad and 10.34 seconds in TestCommittedRetention/JSONL. Under isolated profiling, navigation p95 was 9.82–9.88 ms and JSONL retention took 2.81 seconds in the last trial. The navigation profile showed duplicate viewport rendering in MoveDown and formatSnapshot. Line moves now prepare the next neighborhood before the table updates. Other navigation still renders from the final cursor. The focused coverage run measured 6.21 ms p95. Both direction and selection tests passed. All eleven changed-code mutants died. The full make check passed at 96.9% aggregate coverage with unchanged concurrency and deadlines. The initial JSONL timing miss remains unexplained.

### Rewind outside a blocked batch

- [x] Reproduce stalled access to committed rows during an unrelated pending write.
- [x] Allow session snapshots with complete identity and byte coverage to proceed when pending times cannot overlap. Preserve full commit synchronization on overlap, disorder or uncertain coverage.
- [ ] Check real files, stalled writes, ties, loss reporting, partial generations, race, shared disk load, mutation and repository checks.

At 0ce62e2 an unrelated request for an older committed row timed out in both formats during an injected write stall. Window now tries the normal commit lock first. If busy it checks session file identity and group coverage without holding capture or preview locks. The independent path checks a completed-batch counter across the scan and rejects pending timestamp overlap or uncertain order before copying live frames. Otherwise it waits for the original serialized snapshot. The rate, loss, sync and history gates are unchanged.

| Shared HDD trial | Acknowledged/s | Drops | Missed reads | First rewind p95 (ms) | Complete p95 (ms) | Worst terminal p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 6M default JSONL | 104,079 | 32,125 | 0/158 | 119.70 | 119.70 | 15.87 |
| 6M default binary | 103,467 | 0 | 0/158 | 172.16 | 172.16 | 16.08 |
| 30M binary, 4 MiB rotation | 103,440 | 439,569 | 22/798 | 20.64 | 26.20 | 16.11 |

The endurance run identified eleven live windows with archive loss. Its passing latency sample does not establish repeatability. Both default trials missed the live rewind budget. Full load coverage remains incomplete.

Five race-enabled repetitions verified stalled reads, gap signaling, ties, unordered queues and recovery. Session replacement and partial-file fallback tests passed. All 11 selected mutants were killed. Linux make check passed at 96.9% aggregate coverage.

### Preserve the visible index during buffered writes

- [x] Reproduce a blocked flush invalidating fully written record groups and preserve their exact boundary for the active batch.
- [ ] Verify a partial write cannot use the saved index. Check both formats, group boundaries, stalled writes, recovery, concurrent capture, load, mutation and make check.

At e9a3dde a temporary Go overlay timed live history snapshots, commit waits and decoding. Of 158 queries across two six-million-frame trials, 20 took at least 100 ms in Window. Eleven JSONL and seven binary queries waited at least 100 ms for the commit lock after the index and visible length differed. This trace included zero-length files as well as pending appends.

The blocked-flush test failed for both formats with 1, 256 and 257 visible records. A batch now saves the current owner, immutable group prefix and a copy of the final group. A snapshot can use that boundary only for the same file and exact byte count. The batch drops the saved boundary on exit. Five race-enabled repetitions verified both formats, incomplete trailing records, recovery, deferred snapshots and rejection after truncation. All five selected mutations died.

| Shared HDD workload | Acknowledged/s | Queue drops | Missed reads | First and complete rewind p95 (ms) | Worst terminal p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 6M default JSONL | 99,249 | 124,483 | 7/158 | 77.62 | 16.30 |
| 6M default binary | 100,061 | 6,360 | 0/158 | 101.26 | 16.08 |
| 30M binary, 4 MiB rotation | 104,205 | 218,125 | 8/798 | 21.33 | 15.98 |

All three trials failed lossless acceptance. Default binary also exceeded the rewind limit. The endurance run reported five live query errors and zero kernel and device drops at the final sample. The shared drive's competing load varies, so these samples cannot isolate a throughput effect.

Linux make check passed at 96.9% aggregate coverage. Shared-disk load coverage remains incomplete.

### Measure queue pressure beyond the production limit at 6643579

- [x] Measure the duration and peak of excursions above 50,128 pending frames under HDD contention and identify misses before disk commit.
- [x] Compare 125,000 waiting slots with a 128 MiB payload limit to the existing large test profile. Keep the production profile unchanged.
- [ ] Pass immediate disk reads, lossless capture and UI gates together across both default formats and frequent rotation.

Temporary Go overlays logged intervals from crossing 50,128 pending frames to the first batch returning to or below that mark. A second timer counted time at or above 74,000 pending frames within those intervals. The latter threshold estimates the 75,000-frame disk history lookback less the 1,000 live frames. It does not account for producer scheduling. Times below are elapsed seconds. Both 30-million-frame trials kept 4 MiB binary rotation, 128 MiB retention, 400 competing syncs and all acceptance checks.

| Waiting slots / payload cap | Peak frames | Peak payload bytes | Excursions | Total above 50,128 | Longest | At least 74,000 | Acknowledged/s | First rewind p95 (ms) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000,000 / 1 GiB | 91,152 | 97,168,032 | 30 | 5.405 | 1.055 | 1.160 | 104,906 | 3.26 |
| 125,000 / 128 MiB | 110,208 | 117,481,728 | 60 | 7.431 | 1.601 | 1.549 | 104,978 | 6.05 |

Neither trial dropped a frame. Each failed six of 798 disk reads. Both passes missed exactly the three samples served from live previews. In the first trial those were queries 145, 195 and 344. In the second they were 117, 265 and 266. The final acknowledgment count matched the full input in order. After the second read of query 265 the writer had acknowledged 19,844,415 frames and the zero-based target sequence was 19,875,000. Additional buffering protected the live capture in these trials but could not guarantee a disk commit within the lookback.

A temporary Makefile copy selected the same 125,000-slot profile for the two default-retention trials. JSONL passed at 104,735 acknowledgments/s with 7.39 ms rewind p95 and 15.80 ms worst terminal p95. Binary passed at 100,798 acknowledgments/s with 10.36 ms rewind p95 and 15.88 ms worst terminal p95. Both acknowledged all six million frames. Peak pending counts of 2,017 and 26,511 respectively stayed below the production limits. These trials do not establish any benefit from the larger queue. No production buffer or acceptance changes.

### Reproduce the intermediate HDD benchmark profile

- [x] Check 125,000 waiting frames, 128 in flight, 128 MiB of payloads, disabled writers, overflow, recovery and conflicting test flags.
- [x] Expose the intermediate comparison to the Linux tests only. Run both default formats and the original endurance workload with unchanged history, loss, latency, disk and rate gates.

The profile test initially observed 50,000 waiting slots. The new test-only selection now checks 125,000 plus 128 in flight, including exact backing buffer capacity, overflow, recovery and disabled writers. The ordinary application still uses the default queue. Both comparison flags together failed with the expected selection error. The blocked-writer test measured 7.97 ms p95 through View for 125,001 frames and drained without loss.

The initial conditional implementation passed both six-million-frame shared trials at 104,708/s JSONL and 104,834/s binary. The soak acknowledged all 30 million at 104,978/s with 3.39 ms first availability p95, 5.20 ms completion p95 and 16.04 ms worst terminal p95. Peak pending reached 122,357 frames and 130,432,562 bytes. Both disk lookups preceded commit for queries 222, 223, 224 and 226. Live previews served those four queries.

Staticcheck required a tagged switch. The pinned mutation tool selected no mutants for the switch. Four separate temporary source overlays lowered the slot limit, lowered the byte limit, redirected the buffered case and redirected the large case. The race-enabled profile tests caught all four faults. The documentation build and make check passed with 96.9% aggregate coverage.

Final switch implementation on the rotational workspace HDD, in execution order. All six trials passed with zero drops, zero failed writes, no pending frames after drain and no missed disk reads. Both 30-million-frame trials completed 400 competing syncs and verified 798 disk reads apiece. Each six-million-frame trial completed 80 competing syncs and 158 disk reads.

| Queue | Workload | Acknowledged/s | Peak pending | Rewind p95 (ms) | Worst terminal p95 (ms) |
| --- | --- | ---: | ---: | ---: | ---: |
| 125,000 | JSONL 6M | 104,749 | 5,197 | 7.43 | 16.10 |
| 125,000 | Binary 6M | 104,879 | 482 | 2.77 | 17.04 |
| 125,000 | Binary 30M | 104,976 | 3,943 | 2.06 | 16.04 |
| 50,000 | Binary 30M | 104,974 | 5,479 | 2.16 | 16.06 |
| 50,000 | JSONL 6M | 104,790 | 3,362 | 8.22 | 15.76 |
| 50,000 | Binary 6M | 104,888 | 3,723 | 2.49 | 16.10 |

None needed the extra queue capacity. The differing pressure in the earlier trial rules out attributing these passes to the queue change. The production settings still need repeatable verification under prolonged stalls.

### Compare read-only PCAP and PCAPNG at three million frames

- [x] Use the same 1 KiB TCP frames, packet count, actions, exact UI positions, p95 threshold and trial count for both formats.
- [x] Compare file digests across indexing, browsing and close. Check for unexpected sibling files. Verify race, executable terminal, load and repository gates.

At 8602246 the Linux race suite and compiled PTY browser passed with PCAP and both byte orders of PCAPNG. The extended performance target ran each three-million-frame format in its own process and verified full-file SHA-256 equality and unchanged directory entries after close. Each action took 20 samples through View. Initial indexing, digest checks and terminal transport are outside these timings.

| Format | Filter all p95 (ms) | Filter none | Clear | Seek ten seconds |
| --- | ---: | ---: | ---: | ---: |
| PCAPNG | 42.20 | 42.45 | 13.48 | 18.04 |
| Nanosecond PCAP | 45.56 | 38.00 | 6.05 | 16.89 |

The production queue repeated all three shared HDD trials on /dev/sda4. All 42 million frames were acknowledged, all 1,114 history reads passed, and the sync and latency gates passed. Across the two consecutive passing production sets that gives 84 million frames and 2,228 reads. The highest observed queue occupancy in the second set was 10,441 during endurance. Neither passing set reproduces earlier intervals beyond 50,128 pending frames.

| Workload | Acknowledged/s | Peak pending | Rewind p95 (ms) | Worst terminal p95 (ms) |
| --- | ---: | ---: | ---: | ---: |
| JSONL 6M | 104,781 | 3,432 | 7.40 | 15.97 |
| Binary 6M | 104,836 | 4,460 | 2.43 | 16.00 |
| Binary 30M | 104,975 | 10,441 | 2.07 | 16.85 |

A temporary test overlay overwrote five bytes after close and created an extra sibling in each private fixture directory. Both format tests rejected both faults. The strict documentation build passed. Linux make check passed at 96.9% aggregate coverage. The combined branch mutation audit is recorded in the quality audit plan.

### Compare the modeled HDD backlog across queue profiles

- [x] Check ordered drain, peak bytes and loss attribution at 85,294 evictions and at the first payload overflow. Keep the default queue unchanged.

At 5df21a2 the race-enabled stall comparison drained 50,000 of 85,294 default evictions and all 85,294 buffered evictions in order. Both returned the exact pending frame 75,000 positions back. With 1,152-byte backing arrays the buffered queue admitted 116,508 evictions and attributed the next rejection to its byte limit. The test checks payload accounting returns to zero. This simulated writer pause does not establish a disk commit deadline or a sustained physical capture rate.

Performance lint and make check passed (96.9% aggregate). Gremlins selected no production mutants for this test-only diff. A temporary 129 MiB limit failed the overflow case as expected.

### Shared HDD rotation comparison at ae7e7ed

- [x] Run the 30-million-frame buffered soak on /dev/sda4 with 4 MiB, 16 MiB and 4 MiB segments in sequence. A temporary Go overlay changed only segmentLimit for the middle run. Each used 128 MiB retention, the experimental 125,000-slot queue, 128 MiB pending payload cap and 400 competing 16 MiB synced writes.
- [ ] Attribute long stalls under repeatable contention before selecting any production change.

| Segment MiB | Acknowledged/s | Drops | Peak pending | Failed disk reads / 798 | Complete rewind p95 ms | Worst terminal p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 4 | 99,338 | 1,537,206 | 125,128 | 147 | 104.71 | 15.92 |
| 16 | 104,972 | 0 | 70,552 | 0 | 51.42 | 17.38 |
| 4 | 104,978 | 0 | 76,393 | 0 | 2.78 | 15.95 |

All rejections in the first trial were queue-full events. No write failures or sampled libpcap drops were reported. Both passing runs exceeded the production queue capacity at peak. Host-wide Linux IO pressure (some avg300) sampled after each run fell from 43.69% to 37.21% to 31.38%. This includes other workloads and cannot isolate drive behavior. The repeated control passed, so these runs establish neither a segment-size advantage nor reliable lossless capture. Keep the failed trial in the assessment.

### Attribute queue-full events on the production queue at 12c031b

- [x] Trace each rejection against the innermost active writer operation on /dev/sda4. Vary only the competing block size across traced runs.
- [x] Reproduce the measured flush and rotation delays in a controlled queue recovery test. Keep the original shared workload as a separate gate.

Temporary Go overlays timed writer phases and sampled an atomic phase identifier on each full-queue rejection. Nested elapsed times overlap. The workload used 30 million loopback frames, 4 MiB binary segments, 128 MiB retention, the default queue and 400 competing write-and-sync requests. The first row is the standard workload. Other rows are additional stress experiments.

| Competing block MiB | Peak pending | Longest batch flush ms | Acknowledged/s | Drops | Complete rewind p95 ms | Worst terminal p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 16 | 10,306 | 99.05 | 104,975 | 0 | 2.08 | 16.01 |
| 32 | 9,687 | 80.65 | 104,974 | 0 | 1.84 | 16.23 |
| 64 | 41,709 | 397.09 | 104,974 | 0 | 1.99 | 15.82 |
| 96 | 50,113 | 714.61 | 99,777 | 62,134 | 2.50 | 17.13 |

The first three passed all disk reads and sync checks. The last run failed. At the five-minute deadline the competing file measured 30.1875 of 37.5 GiB requested. File length does not prove sync completion. The archive acknowledged 29,937,866 frames. Rejections coincided with batch flush (50,894), rotation including its own flush (9,869), unlink (1,327) and remaining retention work (44). The longest rotation took 569.16 ms and the longest unlink phase took 496.54 ms. No run waited for a background close slot. These timings measure elapsed time including scheduling. They do not establish the cause of earlier untraced losses or justify increasing the close limits.

At 3019acd the new recovery scenarios held a single in-flight frame and injected the whole-frame arrivals for each measured duration at 105,000/s. The durations are modeled independently without wall-clock sleeps. This isolates backlog capacity from filesystem timing. The 397,095 µs flush admitted all 41,694 arrivals on the default queue. The 714,607 µs flush, 569,160 µs rotation and 496,538 µs unlink produced 25,033, 9,761 and 2,136 queue rejections respectively. The buffered profile admitted every arrival in those three cases.

All seven scenarios checked live preview, ordered recovery, the loss boundary, acknowledgments and the first recovered record reopened from a real binary archive. The race-enabled target and five additional recovery repetitions passed. Omitting queue-full gap recording in a temporary overlay failed all three lossy cases. Gremlins selected no production mutants for this test-only change. Performance lint and make check passed at 96.9% aggregate coverage. Sustained HDD loss under contention remains unresolved.

### Separate backlog recovery speed from close contention at ec9e040

- [x] Compare 128, 256 and 512 records per batch against identical initial backlogs.
- [x] Validate the 256-record candidate against the standard 30-million-frame shared HDD workload. Keep production at 128 after the failed trial.

A temporary Go test warmed a session archive with 150,000 frames, 4 MiB segments and 128 MiB retention, then queued 41,694 evictions. Each completed batch charged elapsed time at 100,000 arrivals/s. Timing ended at 128 or fewer queued records. Ordered drain and exact acknowledgment checks followed. Each format used four trials per size on /dev/sda4. This measures recovery from an existing backlog with synthetic 1,078-byte frames and no competing sync worker. It excludes the final drain, live UI and simultaneous producer activity.

| Batch limit | Median binary recovery ms | Median JSONL recovery ms |
| --- | ---: | ---: |
| 128 | 90.32 | 254.71 |
| 256 | 68.22 | 243.65 |
| 512 | 68.58 | 246.14 |

A temporary 256-record writer retained both the 50,000 waiting and 50,128 total limits. It passed capture race and stall tests but dropped 2,989,040 frames, failed 130 of 798 reads and took 134.58 ms p95 to complete rewind in the standard shared soak. Terminal p95 peaked at 16.15 ms.

The following 128-record trace also failed the standard workload, dropping 499,332 frames and missing 18 reads. Of those drops 458,699 (91.86%) coincided with waiting for a close slot, 24,360 with batch flush and 15,716 with unlink. Close admission waits totaled 68.87 seconds with a maximum of 706.35 ms. Terminal p95 peaked at 15.87 ms and complete rewind p95 was 17.06 ms. This contrasts with zero close admission waits in the earlier 96 MiB competing-block stress run. The trials had different host pressure and cannot establish relative live throughput. Neither faster isolated catch-up nor low terminal latency proves lossless operation.

### Sustain both default-retention workloads for five minutes each

- [x] Run the existing shared JSONL and binary gates with the soak duration, production queue and unchanged retention defaults.
- [x] Verify the shorter profiles and frequent-rotation soak still select their original workloads.

At 03360cc make performance-soak-defaults ran both formats sequentially on /dev/sda4 with 30 million 1 KiB loopback payloads each, 32 MiB default segments, 1 GiB retention and 400 competing 16 MiB synced writes per run. Both reported zero kernel and device drops at the last sample. Both failed acceptance.

| Format | Acknowledged/s | Queue drops | Peak pending | Failed disk reads / 798 | Rewind p95 ms | Terminal p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 98,951 | 447,078 | 50,128 | 17 | 102.26 | 15.92 |
| Binary | 102,873 | 0 | 46,494 | 0 | 134.35 | 15.93 |

No binary query found its target in preview. All 399 completed correctly but the first-availability latency gate failed. Trace snapshot acquisition and reading separately. The production queue and timing thresholds remain unchanged.

Dry runs confirmed the original workload tags. A temporary command stub injected a first-format failure, a second-format failure and success. Both trials ran each time and the target returned the expected status. Linux make check passed at 96.9% aggregate. Gremlins selected no production Go changes for the Makefile-only target.

### Prevent Linux archive reads from waiting on access-time writes

- [x] Split snapshot, commit wait, open, identity check, read, decode and close timings on default retention.
- [x] Reproduce access-time mutation on owned JSONL and binary archives. Preserve descriptor-relative path confinement and ordinary reads for other owners.
- [ ] Check race, negative cases, mutation, both sustained default workloads and repository gates.

At 99866dd the first instrumented pair showed snapshot p95 of 4.15 ms JSONL and 2.54 ms binary. Archive read p95 reached 109.60 and 151.61 ms. A subsequent trace found that the first ReadAt was the slowest read in every section taking at least 90 ms to decode (12 JSONL and 26 binary). The mount used relatime. With Linux O_NOATIME on confined section opens, neither format had a section decode over 90 ms in the next trace. The two slow binary requests in that run spent their time acquiring snapshots. Host load varies between trials.

Both real-file tests reproduced access-time changes before the fix. Linux now requests O_NOATIME and falls back to an ordinary read-only open in the same root on EPERM. The other platforms retain os.OpenInRoot. The race suite covered both formats, missing files, denied fallback and handle cleanup after directory close failure. Three of three selected mutants were killed after adding cleanup coverage. Linux make check passed at 96.9% aggregate. Windows and macOS amd64 store tests cross-compiled only.

| Uninstrumented default soak | Acknowledged/s | Drops | Failed disk reads / 798 | Rewind p95 ms | Terminal p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| JSONL | 104,976 | 0 | 0 | 7.83 | 16.83 |
| Binary | 103,738 | 334,855 | 12 | 2.88 | 16.26 |

Both formats passed the latency gates. The combined load target failed. Binary reached 50,128 pending and all rejections were queue-full events. JSONL peaked at only 7,333. The optimization does not resolve capture loss.

### Check Linux directory access times during retention and rewind

- [x] Reproduce metadata updates on first scan and after a directory change in both listing paths.
- [ ] Verify the confined read helper, fallback, cache invalidation, mutation, race and sustained HDD gates.

At 67d0ce3 both initial and invalidated retention and rewind scans advanced directory access time. Both now use the same confined read-only helper as archive segments. The regression cases passed under the race detector. Reverting either call in a temporary overlay failed only the corresponding case. The two-commit mutation run killed all three selected mutants. Linux make check passed with 96.9% aggregate coverage.

The shared default soak failed on /dev/sda4. JSONL acknowledged 103,881/s, rejected 203,129 records and missed six disk reads. Binary acknowledged 99,869/s and rejected 35,624. Its competing writer reached 392 of 400 blocks by file length and missed the sync deadline. Both queues reached 50,128 pending. Rewind p95 was 7.25 ms JSONL and 3.17 ms binary. Worst terminal p95 was 16.99 ms. Access-time preservation is verified. No improvement in sustained capture reliability is established.

### Trace 32 MiB default rotation under shared HDD load

At 0ca5a49 temporary Go overlays timed writer phases and sampled the innermost active phase at each queue rejection. Both formats kept the production queue, 32 MiB default segments, 1 GiB retention and 400 competing synced writes of 16 MiB. Each ran 30 million loopback frames on /dev/sda4. The final row isolates binary with finer rotation timing. All phase times include scheduling.

| Trial | Acknowledged/s | Drops | Failed disk reads / 798 | Peak pending | Rewind p95 ms | Terminal p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 104,568 | 106,071 | 4 | 50,128 | 7.63 | 16.03 |
| Binary | 99,866 | 35,444 | 4 | 50,128 | 2.83 | 16.14 |
| Binary rotation trace | 104,220 | 0 | 0 | 33,348 | 3.29 | 17.07 |

JSONL rejected 90,062 frames during batch flush and 12,888 waiting for a close slot. Its longest batch flush took 671.88 ms. Binary rejected 25,666 during rotation outside the final flush, 8,642 in batch flush and 1,050 waiting for a close slot. Its longest rotation took 577.92 ms and the competing sync worker missed the deadline. Increasing background close limits alone would leave the dominant stalls in these trials unaddressed.

In the passing binary follow-up, new file creation took 2.752 of 2.839 seconds spent rotating, peaking at 213.47 ms. The longest old segment close took 0.025 ms. The longest batch flush took 313.96 ms. This run cannot attribute the earlier rotation losses to any specific syscall. Keep exclusive creation and existing retention limits.

### Prepare one unnamed segment ahead of default rotation

At 5a340bf a temporary Linux overlay opened one empty O_TMPFILE in the background after each default segment opened. At rotation it linked that descriptor exclusively under the actual next timestamp and ordinal in the opened archive directory. It closed the unused descriptor at shutdown. The rotation race tests passed without phase counters. The traced shared default soak used the original 50,000 queue slots, 64 MiB pending payload cap and two-close limit on /dev/sda4.

| Format | Ready / linked | Longest link ms | Peak pending | Acknowledged/s | Drops | Rewind p95 ms | Terminal p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 1,541 / 1,541 | 333.05 | 50,128 | 99,945 | 9,677 | 7.46 | 15.86 |
| Binary | 1,096 / 1,096 | 183.35 | 40,316 | 104,977 | 0 | 3.06 | 16.34 |

Every prepared descriptor was ready. No rejection coincided with publication, but linking still blocked the writer. JSONL rejected 9,600 records during batch flush and missed the competing sync deadline. Binary passed all gates in this trial. Neither last libpcap sample reported kernel or device drops. Host contention varied. The combined workload failed and the extra descriptor, filesystem requirements and shutdown work lack a demonstrated benefit. Keep exclusive creation in production.

### Measure queue capacity against default-retention disk lag

At 9f2b41f make performance-soak-defaults ran on /dev/sda4 with shared_args set to '-args -buffered-archive-queue' and then '-args -large-archive-queue'. Both are test-only. Each format retained the two-close limit, 32 MiB default segments, 1 GiB history and 400 competing 16 MiB synced writes. All four trials offered 30 million frames.

| Payload ceiling | Format | Acknowledged/s | Drops | Peak pending | Failed disk reads / 798 | Rewind p95 ms | Terminal p95 ms |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 128 MiB | JSONL | 101,635 | 108,583 | 125,128 | 38 | 7.81 | 16.18 |
| 128 MiB | Binary | 99,980 | 0 | 78,426 | 0 | 4.00 | 17.21 |
| 1 GiB | JSONL | 100,002 | 0 | 152,674 | 50 | 7.06 | 16.34 |
| 1 GiB | Binary | 104,975 | 0 | 47,701 | 0 | 3.11 | 16.01 |

Only the final binary trial passed all gates and its peak stayed within production capacity. The buffered binary trial missed the competing sync deadline with 394 blocks by file length. Both JSONL trials failed disk history. The larger JSONL trial peaked at 162,750,484 pending payload bytes. The set of 29 query indices with at least one disk miss matched the live preview indices exactly. All live requests returned their targets. For 38 of 50 disk misses the post-read acknowledgment count was at or below the zero-based target sequence (query index times 75,000), confirming the record was still pending in this lossless ordered run. For the other 12 the post-read count cannot distinguish a commit during the read from another failure. These results do not justify a production queue change or relaxing the disk gate.

### Distinguish late writes from missing committed history

- [x] Capture the writer count under the same lock as the segment lengths, without extending that lock across decoding.
- [ ] Check frozen counts and ranges after a later append, failure diagnostics, race, mutation and shared HDD load. Keep both reads and the existing post-read count.

At 415ef4f the history diagnostic failed the new assertion because it reported only the post-read count. SnapshotWithCount now takes the cumulative acknowledgment count under the writer lock alongside frozen lengths. Decoding remains outside that lock. A later append at the same timestamp did not enter the frozen results or change the count in either format. Missing, duplicate, recovery and retention tests passed. Forcing the snapshot count to zero in a temporary overlay failed both formats and three diagnostic cases. Gremlins selected no mutants in this diff. Linux make check passed at 96.9% aggregate.

The large test queue on /dev/sda4 drained all 30 million frames in each default-retention trial. Both missed the competing sync deadline. JSONL reached 99,980 acknowledged/s and binary 99,984/s including shutdown. Terminal p95 stayed below 16.35 ms. JSONL peaked at 239,912 pending frames. Its first availability p95 was 7.89 ms and completion p95 was 123.59 ms. All 91 disk misses across 48 queries had a snapshot count at or below the zero-based target sequence. In 14 cases the post-read count already exceeded the target. The largest deficit was 136,069 records. Preview served exactly those 48 queries. Binary peaked at 68,447 pending, passed all 798 disk reads and reached 2.97 ms rewind p95. Neither load gate passed. The count comparison assumes lossless ordered input and does not establish durable storage.

### Reduce JSONL encoding time while preserving bytes

- [x] Compare the common live frame path with encoding/json for every field, escaped text, timestamps, addresses, nil payloads and buffer reuse.
- [ ] Measure isolated encoding, race, mutation, fault handling, sustained disk throughput and latency before adopting a change.

At f0e458f the common JSONL encoder now appends the existing fields to writer-owned storage. Scoped or invalid addresses, unusual text and timestamp errors use the standard encoder. The field order and escape choices must stay synchronized with Packet. The compatibility table, race suite and 2,080,031 differential fuzz executions passed. All 21 selected mutants were killed. Linux make check passed at 97.0% aggregate.

The 1 KiB encoder benchmark moved from 1,720 to 866 ns/record. A temporary 1,066-byte case with local timestamps, Packet.String summaries and link metadata measured medians of 3,225 and 1,874 ns/record across three trials each while the host was also scanning the repository. Both paths measured zero steady-state allocations. Archive size and queue limits are unchanged.

The production shared default soak failed JSONL with 473,781 drops, 12 missed disk reads, 98,400 acknowledgments/s and a missed competing sync deadline. JSONL rewind p95 was 6.69 ms and terminal p95 peaked at 15.87 ms. Binary passed all 30 million frames at 101,126/s, 2.79 ms rewind and 15.99 ms terminal p95. Faster isolated encoding does not establish reliable HDD capture.

### Compare logical archive traffic with shared drive writes

At 45be386 temporary overlays counted bytes accepted by the segment buffer and sampled /proc/self/io and /sys/block/sda/stat from offer to terminal shutdown. Each trial offered 30 million loopback frames on /dev/sda4 with production queue and retention settings. Each competing writer finished 400 synced 16 MiB writes. Logical demand below uses 100,000 frames/s plus 6.25 GiB spread over 300 seconds (22.37 decimal MB/s). Device numbers include unrelated workloads. Process canceled write accounting includes pages discarded before writeback. It is neither packet loss nor proof of durability.

| Trial | Archive bytes/frame | Combined logical MB/s | Device write MB/s | Process canceled GB | Drops | Failed disk reads / 798 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 1,724.78 | 194.85 | 97.73 | 38.76 | 64,575 | 4 |
| Binary | 1,226.78 | 145.05 | 76.11 | 25.01 | 2,121 | 0 |
| Experimental derived summary | 1,144.89 | 136.86 | 76.05 | 22.89 | 129,797 | 6 |

The private third trial replaced a nonempty nonmetadata summary only when it equaled Packet.String. A temporary flag reconstructed it after decode. The race-enabled binary suite and exact round trips for generated, empty and custom summaries in three time zones passed. The prototype saved 6.68% of binary bytes. Its longest competing sync took 3.53 seconds compared with 2.60 seconds for ordinary binary. Contention varied, so the losses cannot be compared as a controlled speedup. All three trials failed. Keep the existing wire format and avoid making stored summaries depend on a particular renderer. Logical rates describe what the application submits. Neither these device measurements nor archive acknowledgments establish a sustainable physical write ceiling.

### Test writer scheduling and a bounded queue candidate

At e5526ec two temporary Go overlays traced six million frames per format with default retention. The first left scheduling unchanged. The second locked the archive goroutine to one OS thread for its lifetime. JSONL rejected 175,188 and 32,428 evictions respectively. In the second run 32,344 coincided with batch flush even though no individual flush exceeded 426 ms. Binary passed both runs. Host contention differed. Keep normal scheduling.

A separate temporary overlay replaced only the million-slot test profile with 400,000 waiting slots and 512 MiB of pending payloads. The shared default soak on /dev/sda4 kept the existing deadlines and retention settings. The peak resident set reported for the largest child of the test command was 401,000 KiB. Neither trial crossed 125,000 pending, so this pair cannot establish a benefit over the existing 128 MiB test profile.

| Format | Acknowledged/s | Drops | Peak pending | Failed disk reads / 798 | Rewind p95 ms | Terminal p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 103,869 | 0 | 107,346 | 2 | 6.54 | 16.29 |
| Binary | 103,804 | 0 | 29,169 | 0 | 2.52 | 16.30 |

Binary passed. Both JSONL misses were query 33, served by preview. The two snapshots acknowledged 2,470,731 and 2,470,859 records before zero-based target 2,475,000 was available. All 60 million records were acknowledged by shutdown. In an isolated overflow probe with touched 1,152-byte backing arrays, the candidate queued 400,000 evictions, rejected the next, returned the pending rewind frame and drained in order. The compiled test process peaked at 573,944 KiB including metadata and runtime memory. This is an observation, not an overall memory ceiling. No production queue change.

### Read queued history beyond a stalled batch

- [x] Reproduce a blocked rewind for ordered records strictly beyond the largest possible in-flight batch.
- [ ] Preserve serialization for overlapping timestamps and uncertain order. Check exact rows before and after drain, races, mutation, stress and shared load.

At 21033e0 a committed but stalled first batch blocked a later queue-only range for the full two-second test deadline in JSONL and binary. The pipeline now accepts an indexed snapshot if the completed batch count stays fixed and the ordered matching range starts beyond every possible in-flight record. Reclaim protects those slots while copying outside the producer lock. Overlap with the first batch and unordered pending records retain the original serialized path.

Five race repetitions checked tied timestamps, the exact 128-frame boundary, empty disk results during the stall, live order and two archived matches after reopening. A temporary full 50,000-slot variant passed both formats under race. The blocked key-to-View test measured 3.29 ms p95. The first mutation run found two pending/live concatenation sites. Sharing one copy routine restored the ordering fault injection. All six selected mutants were killed. Linux make check passed at 96.9% aggregate.

The test-only million-slot shared default soak acknowledged all 60 million frames and passed all 1,596 disk reads. JSONL reached 99,943/s and failed the competing sync deadline. Binary passed at 100,843/s. Completed rewind p95 was 6.94 and 3.02 ms respectively. Both peaked below 61,000 pending frames and neither needed a preview, so only the forced stalls establish the queued-read improvement. Production limits and disk gates are unchanged.

### Separate input verification from competing disk sync completion

- [x] Count only successful persistence barriers and check failure and recovery.
- [x] Report elapsed input verification, pending archive work and completed competing barriers before and after the worker wait. Keep end-to-end throughput and deadline gates unchanged.

On the shared HDD at bd8d560 with these test changes, JSONL saved all six million frames at 104,824/s and finished all 80 competing syncs before input verification ended. Binary saved all six million at 99,924/s. From verification to deadline, its pending records drained from 766 to zero while completed syncs advanced from 45 to 46 of 80. The competing file continued growing during teardown. Rewind p95 was 6.49 ms for JSONL and 89.56 ms for binary. This trial failed the shared load gate. HDD remains required and SSD optional.

Five race runs passed failure and recovery checks. Moving the counter before Sync in a temporary overlay failed the pipe test. Gremlins selected no production mutants for the test-only diff. Tagged lint passed after separating the typed rewind view from the frame and pair counts.

### Shared HDD queue trial with completed sync counts

- [x] Measure the 400,000-slot and 512 MiB test overlay after the queued rewind change with the full shared default soak.
- [ ] Reduce stalls exceeding the 75,000-frame rewind distance and verify competing write completion with the same deadlines.

At d063040 on /dev/sda4 the temporary Go overlay changed only LargeQueue capacity and payload limit. Each format acknowledged 30 million records with zero drops. Both failed. Each missed disk snapshot preceded its target's acknowledgment, including the second passes for queries 218 and 140. Live previews covered those queries. Peak child RSS was 357,764 KiB.

| Format | Peak pending | Syncs at input end / deadline / required | Missed disk reads | Records/s including shutdown | Rewind p95 ms | Worst keyboard p95 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 104,723 | 384 / 399 / 400 | 3 of 798 | 99,979 | 7.22 | 16.26 |
| Binary | 98,444 | 355 / 382 / 400 | 2 of 798 | 99,984 | 2.97 | 16.14 |

Input verification finished at 285.72 and 285.74 seconds with 19 and 84 pending records respectively. Both queues drained before shutdown. Neither reached 125,000 pending. More queue capacity alone cannot make those records available on disk earlier. Keep production settings unchanged.

### Isolate the competing writer and test Linux idle I/O priority

- [x] Measure the competing writer alone on the same HDD with the original block size and scheduled milestones.
- [x] Compare the 125,000-slot buffered queue with and without a thread-local idle I/O priority overlay. Reject the change if either format fails.
- [x] Measure the unchanged buffered profile for 30 million frames per format with completed sync counters.

At 5dcaeb3 on /dev/sda4 a temporary test invoked syncTraffic without capture at the scheduled frame group containing each 75,000-frame milestone. All 400 synced 16 MiB writes finished in 285.14 seconds. The maximum outstanding count sampled immediately after each release was one. This control measures the competing workload alone and cannot establish shared performance.

A temporary Linux overlay locked the archive worker to its own thread and set and verified IOPRIO_CLASS_IDLE on that thread. The six-million-frame JSONL trial passed. Binary finished 79 of 80 competing syncs by the deadline and reached 99,931 frames/s. The unchanged buffered control passed both formats at 104,793 and 101,756 frames/s. These sequential runs experienced varying contention. Keep the normal priority.

The full shared HDD soak used make performance-soak-defaults shared_args="-args -buffered-archive-queue" without any overlay. Each format acknowledged all 30 million records and completed all 400 competing syncs by the deadline.

| Format | Records/s including shutdown | Peak pending | Disk reads passed | Rewind p95 ms | Worst keyboard p95 ms | Result |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| JSONL | 104,319 | 97,328 | 793/798 | 7.05 | 15.83 | Failed |
| Binary | 103,896 | 53,850 | 798/798 | 3.10 | 15.96 | Passed |

JSONL missed both snapshots for queries 195 and 346 and the first for 197. Each snapshot preceded the writer acknowledgment of the requested record. All three received live previews. The 128 MiB payload limit remains experimental given earlier overflow and these disk misses.

### Shorten pending queue reclamation under the producer lock

- [x] Compare slot selection with modulo at every head and offset through a full revolution. Check ordered wrap, growth and mixed timestamps.
- [x] Measure single-batch, partial and saturated queue reclamation. Verify storage stall recovery, mutation and make check.
- [ ] Pass both formats under shared HDD load.

At 7252daf a batch of 128 records took a median 946, 963 and 979 ns to release across three runs with 128, 25,000 and 50,128 pending records respectively. The writer can advance by at most one revolution, so the shared index calculation subtracts the capacity once on wrap. The same benchmark now measures 640, 668 and 682 ns. This isolates producer lock work from storage waits.

Three race runs, deterministic single and clustered stall recovery and all four selected mutation checks passed. The buffered HDD soak acknowledged 30 million records per format with zero drops and completed all 400 competing syncs each. JSONL reached 104,977/s with 6.67 ms rewind p95 and 16.01 ms worst terminal p95 but missed eight of 798 disk reads across four queries. Binary passed at 102,049/s with 3.18 ms rewind p95 and 15.93 ms worst terminal p95. The load gate remains open.

### Reproduce the buffered and production queue comparison

- [x] Give the five-minute buffered comparison its own target with the existing shared recipe. Verify both formats, duration, queue selection, failure propagation and workspace storage.
- [x] Compare 30 million frames per format on the HDD for each queue. Record both outcomes and keep production limits intact.

At 301221e the production and buffered comparisons ran sequentially on the same ext4 HDD. Each row offered 30 million high-entropy frames at 1 KiB per payload. The workload checks both archive formats even after the first fails. Timing and contention vary across runs.

| Queue | Format | Acknowledged/s | Dropped | Peak pending | Syncs / 400 | Failed reads / 798 | Worst keyboard p95 ms | Result |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| Production | JSONL | 103,691 | 278,507 | 50,128 | 400 | 9 | 16.45 | Fail |
| Production | Binary | 99,960 | 7,949 | 50,128 | 389 | 0 | 16.00 | Fail |
| Buffered | JSONL | 103,156 | 0 | 65,112 | 400 | 0 | 15.85 | Pass |
| Buffered | Binary | 99,989 | 0 | 69,372 | 363 | 0 | 15.47 | Fail |

Both buffered peaks exceeded production capacity. Binary had 32 records pending and 349 syncs complete at input verification. The queue drained but the competing writer missed the deadline. Neither comparison passed as a whole. The buffered queue remains test-only.

### Measure consecutive archive rejections during HDD stalls

At 0f7bde1 a temporary control removed only the competing sync traffic from both 30-million-frame runs. On the workspace HDD, JSONL still rejected 94,154 records, reached 50,128 pending, acknowledged 104,417/s and missed four reads. Binary passed this control at 104,979/s with 41,767 peak pending. Other host activity was uncontrolled. Neither run counts as a shared-HDD pass.

- [x] Distinguish consecutive rejections from cumulative loss. Verify both limits, intervening acceptance, drain and write failures.
- [x] Verify deterministic stall and recovery, mutations, documentation and repository checks.
- [ ] Pass the sustained shared HDD load without loss.

On the shared HDD each 30-million-frame production trial peaked at 50,128 pending records. JSONL rejected 128,978 evictions with a longest run of 20,245, acknowledged 99,557/s and finished 398 of 400 syncs. Binary rejected 37,074 with a longest run of 19,012, acknowledged 101,410/s and finished all 400 syncs. Worst terminal p95 was 17.26 ms. Neither recorded payload-limit rejections. Both failed.

The longest runs correspond to about 193 and 181 ms of arrivals at 105,000/s after the queue filled. They cannot establish total stall duration or the capacity needed across adjacent stalls. Deterministic isolated bursts of 70,245 and 69,012 evictions reproduced those runs on the default queue and drained losslessly on the buffered profile. Three selected mutants and targeted peak and reset mutations were killed. Race, blocked-writer help, recovery, strict docs and make check passed at 97.0% aggregate.

### Make the 128 MiB queue an explicit live capture option

- [x] Verify CLI and JSON precedence, invalid input, disabled storage and mode visibility before wiring both live startup paths. Keep the default 50,000 slots and 64 MiB unchanged.
- [x] Use the same activation path for the buffered endurance test. Verify saturation, fault recovery, mutation, docs and repository checks. Keep the million-slot profile test-only.
- [x] Pass all shared HDD load gates for both formats repeatedly. See the 16 GiB scope results at f6a9bb0.

At e0e56ed the CLI rejected the new flag and ignored the configuration key. Both local and SSH capture now use the same startup function. The explicit buffered option selects the existing profile before ingestion. It leaves the default queue, retention, offline mode and disabled archives unchanged. The setting is experimental because sustained HDD results vary.

The shared HDD loopback workload used the same activation method as live startup. Binary passed at 104,718 records/s and 15.89 ms worst keyboard p95. JSONL reached 104,109/s and 15.86 ms. Both acknowledged all 30 million records and completed 400 competing syncs. JSONL missed the first disk reads for queries 39 and 54, with 2,922,648 and 4,049,541 records acknowledged before their respective zero-based targets of 2,925,000 and 4,050,000. Live previews and both second reads succeeded. The combined run failed.

CLI/config and admission tests, successive pipelines, deterministic stall and recovery, tagged lint, strict docs and make check passed on Linux at 97.2% aggregate coverage. Direct help assertions killed the initial surviving display mutation. Three targeted mutations also verified precedence, flag value and pipeline profile selection.

### Reduce session index work during archive catch-up

- [x] Benchmark indexing across a segment with representative path lengths. Compare publishing each record with publishing only when the group slice changes.
- [x] Verify clock jumps, partial and full group boundaries, concurrent snapshots, replacement and storage faults, race and mutation.
- [x] Repeat the shared HDD pass across both formats. See the 16 GiB scope results at f6a9bb0.

At 39c9059 make benchmark-index-append measured a median 67.17 ns per record over three runs. Assigning the group slice to the session map only on append measured 44.88 ns in a temporary overlay and 48.20 ns in the final implementation. All record updates still hold the same mutex. Three race runs passed, including deferred snapshots, concurrent archive reads and recovery. Gremlins selected no operators for the assignment move. Both targeted publication mutations were caught.

Two consecutive make performance-soak-defaults-buffered runs on the same workspace HDD used 30 million frames per format and the opt-in 128 MiB queue. Every trial acknowledged all records. Simultaneous host disk activity varied, so the index microbenchmark cannot explain differences between these runs.

| Run | Format | Acknowledged/s | Peak pending | Keyboard p95 ms | Rewind p95 ms | Disk reads / 798 | Syncs / 400 | Result |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 1 | JSONL | 104,975 | 67,702 | 17.09 | 6.47 | 798 | 400 | Pass |
| 1 | Binary | 104,148 | 70,504 | 17.77 | 3.60 | 798 | 400 | Pass |
| 2 | JSONL | 101,153 | 96,481 | 16.48 | 6.75 | 797 | 400 | Fail |
| 2 | Binary | 99,987 | 47,934 | 15.82 | 2.91 | 798 | 379 | Fail |

The repeat JSONL snapshot at query 112 included 8,392,659 acknowledgments before zero-based target 8,400,000. The live preview and second disk read succeeded. Binary drained its remaining 41 records while the competing writer advanced from 353 to 379 syncs by the deadline.

### Stop competing I/O after the capture deadline

- [x] Reproduce a canceled competing writer processing buffered milestones. Verify idle cancellation, cancellation during a real sync, clean recovery and no credit after expiry.
- [x] Use the existing absolute deadline for both worker admission and the result wait. Preserve required sync counts, file length and end-to-end duration. Run shared HDD load, race, mutation, docs and repository checks.

At 7e3b434 a canceled worker still issued and credited all 400 queued writes. The worker now uses the same context as the result wait and checks cancellation after receiving a milestone and after each filesystem operation. An in-flight syscall can still finish late. The competing workload, deadline and acceptance criteria are unchanged.

Five race runs covered idle cancellation, full backlog, cancellation during write and sync, and recovery. Four source mutations caught omitted cancellation, missing idle wakeup, a late sync and late credit. Gremlins selected no production mutations for this test-only diff. Tagged lint, strict docs and make check passed at 97.2% aggregate.

Both runs of make performance-soak-defaults-buffered completed all 400 syncs per format. The first pair passed with zero drops, all 1,596 reads, JSONL at 102,486/s and binary at 103,748/s. The repeat binary passed at 104,960/s. JSONL acknowledged 104,745/s but rejected 33,914 consecutive evictions at the slot limit, missed 11 disk reads and lost a live rewind target. Peak pending reached 125,128 frames and 133,386,448 payload bytes. All keyboard p95 values were below 17.12 ms. Repeatability remains open.

### Replay the full buffered HDD burst

- [x] Hold a complete 128-record batch while the observed 125,000 waiting slots and 33,914 further evictions arrive. Verify loss boundaries, ordered recovery, payload accounting and live preview with 1,066-byte buffers.
- [x] Compare the existing queue with a temporary 170,000-slot and 192 MiB test profile under identical synthetic and shared HDD checks. Preserve all production limits.

At be2ff3c the new replay reproduced exactly 33,914 consecutive rejections with 125,128 accepted packets and 133,386,448 bytes pending. A temporary overlay changed only the million-slot test profile to 170,000 slots and 192 MiB. It absorbed all 159,042 evictions across three race runs and preserved preview, drain order and the next recovered frame. The permanent test covers the existing buffered and large profiles. Losing one slot, lowering the byte ceiling and shifting gap times by one nanosecond each failed a targeted overlay test. Gremlins selected no production mutations. Tagged lint and make check passed at 97.2% aggregate.

On the shared HDD, both temporary candidate trials acknowledged 30 million frames with no drops and 400 completed syncs. JSONL reached 100,468/s, 17.10 ms keyboard and 7.07 ms rewind p95 but missed nine disk reads across five queries. Binary passed at 103,514/s, 17.29 ms keyboard and 2.63 ms rewind p95. Peaks were 121,561 and 55,095 pending frames respectively. Peak child RSS was 403,116 KiB. Neither trial exceeded current buffered capacity. Keep the existing production limits. Additional buffering alone cannot resolve late disk snapshots.

## Partial batch during binary overflow

- [x] Model 38 in flight, 125,000 waiting and 75,567 consecutive rejections. Check the missing rewind target and exact recovery boundary alongside the full JSONL batch.
- [x] Compare a temporary 225,000-slot, 256 MiB payload budget against both bursts and shared HDD traffic. Keep shipping limits unchanged.

The binary peak and rejection run came from the same trial. Their coincidence is a modeling assumption. The 75,000-frame rewind lands inside this modeled gap.

At ded2a3a the temporary parallel JSONL preparation trial drained 81,920 records in a median 220 ms versus 178 ms on the HDD and 217 ms versus 194 ms in tmpfs. Discard the prototype. The binary control dropped 75,567 consecutive records. The new replay reproduces the modeled loss and checks the missing preview, exact gap, ordered drain and recovery. Both stock and temporary profiles passed make performance-stall with race detection. Increasing buffered capacity by one or shifting gap timestamps by one nanosecond failed the binary replay. Gremlins selected no production mutants. Make check passed at 97.2% aggregate.

The temporary 225,000-slot profile absorbed both synthetic bursts. Both six-million-frame shared HDD runs passed. Both 30-million-frame runs acknowledged every frame with no history misses. JSONL passed at 104,974/s with 400 syncs and 27,632 peak pending. Binary failed at 99,984/s with 398 of 400 syncs and 45,916 peak pending. Binary had zero pending at input verification after 285.72 seconds, with 376 syncs complete. The worker reached the 300-second deadline. Worst keyboard p95 was 16.41 ms and worst rewind p95 was 7.01 ms. Neither run needed the extra capacity. Measure competing write and sync latency separately before changing buffering.

## Separate competing writes from persistence latency

- [x] Measure Write and Sync independently under both archived workloads and a disk-only control.
- [x] Correlate slow sync intervals with archive rotations and physical device writes in the same run.

At e2a0c8d a temporary test overlay timed the competing worker with the monotonic clock, emitting one sample after each successful barrier. The shipping buffered profile and the 300-second deadline stayed unchanged. The control scheduled the same 400 synced 16 MiB writes to the workspace HDD at the offered frame cadence (one every 75,000 frames at 105,000/s), without capture. All three completed 400 barriers. Backlog counts waiting events immediately after sync.

| Run | Write p95 ms | Sync p95 ms | Longest sync ms | Total sync s | Syncs over 714.286 ms | Peak backlog |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 10.74 | 1207.58 | 3188.22 | 133.64 | 52 | 6 |
| Binary | 10.75 | 1038.68 | 3614.30 | 219.94 | 102 | 22 |
| Disk only | 8.45 | 175.70 | 364.24 | 55.61 | 0 | 0 |

Both archive runs passed all 30 million frames with zero loss. JSONL reached 104,656/s with keyboard p95 15.83 ms and rewind p95 7.19 ms. Binary reached 100,969/s with keyboard p95 15.96 ms and rewind p95 3.06 ms. Binary had two pending archive frames and 19 competing syncs outstanding at input verification. The worker finished 11.34 seconds later. No individual Write took a full interval. Investigate pressure on Sync before adding queue memory. These sequential runs cannot isolate unrelated HDD traffic or establish a persistent difference between formats. Keep earlier failures in the acceptance record.

## Device activity and rotation overlap

Temporary overlays at b62cfba sampled /sys/block/sda/stat before and after the competing Sync and timed rotation, batches and retention on the same monotonic clock. Slow means longer than the 714.286 ms source interval. Each row used the shipping buffered profile and 30 million frames on ext4. All three runs passed 400 syncs, all history checks and zero loss.

| Format | Frames/s | Worst keyboard p95 ms | Rewind p95 ms | Peak pending | Slow syncs | Median device MB during fast / slow sync | Rotation overlap with slow sync time |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL | 104865 | 15.90 | 6.59 | 66917 | 161 | 16.92 / 139.92 | 0.36% |
| Binary | 104972 | 16.00 | 2.74 | 34846 | 23 | 16.84 / 133.96 | 0.30% |
| JSONL repeat | 104972 | 17.05 | 6.78 | 68025 | 123 | 21.36 / 142.82 | 0.77% |

Device MB uses the change in sectors written times 512, including unrelated traffic. Longer intervals also allow more writes. Overlap measures time inside rotation and cannot exclude later writeback effects. The ordering between formats reversed from the preceding trials.

The repeat timed waits for a close slot inside eviction. Of 9.492 seconds in 85 retention calls taking at least 10 ms, 9.395 seconds overlapped those waits and 0.073 seconds overlapped slow unlinks. No directory scan took 10 ms. The longest wait was 344 ms. Slow batches spent 26.790 seconds overall, so optimizing close waits alone leaves substantial delays. Keep both close limits. Measure buffer flushes separately from encoding and index work before changing the writer.

## Separate writer costs during backlog recovery

- [x] Measure encoding, index insertion, underlying file writes and retention in the same stalled batches.
- [x] Check the acknowledgment boundary of missed snapshots against the corresponding live preview.
- [x] Compare bulk copying and character lookup for JSONL summaries before changing the encoder.

At 2fe5fa3 a temporary overlay timed encoding and index insertion per packet, wrapped the file underneath the buffered writer and timed retention. The timer overhead is included. It recorded all batches of 10 ms or longer and sampled shorter batches when the cumulative acknowledgment count modulo 8,192 was below 128.

| Format and batch | Count | Elapsed s | Encoding % | Index insertion % | File write % | Retention % | Other % |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| JSONL sampled short full | 702 | 0.380 | 50.87 | 2.53 | 19.30 | 19.25 | 8.03 |
| JSONL slow | 266 | 26.354 | 0.17 | 0.01 | 55.83 | 36.63 | 7.36 |
| Binary sampled short full | 148 | 0.051 | 24.07 | 4.23 | 26.13 | 33.51 | 12.06 |
| Binary slow | 119 | 8.192 | 0.06 | 0.01 | 84.39 | 0.55 | 14.99 |

Both buffered HDD runs acknowledged 30 million frames without loss. Binary passed at 104,866/s and 16.17 ms worst keyboard p95. JSONL sustained 104,972/s and 16.07 ms worst keyboard p95 but failed two of 798 disk reads. Peak pending was 85,581. Query 192 targeted zero-based frame 14,400,000. Three preceding stalls took 335 ms (file write), 407 ms (unattributed) and 321 ms (retention). The snapshots captured counts of 14,396,117 and 14,397,141. Both precede the required count of 14,400,001. The second read ended at 14,400,341. Live preview served query 192. Keep the disk checks unchanged.

Six encoder measurements per implementation used 1 KiB payloads and Packet.String summaries in forward then reverse order. Median JSONL times were 976 ns for the current writer, 956 ns with bulk copying and 952 ns with a lookup table. The distributions overlapped. Keep the current implementation. The next writer experiment should target overlapping filesystem stalls while preserving the snapshot boundary, ordered acknowledgment and retention limits.

## Batch handoff during backlog recovery

The 31.5 MiB temporary segment layout at b665622 separated rotation and eviction but missed three of 798 JSONL history reads during the 30-million-frame trial. Keep 32 MiB.

- [x] Require one writer wakeup for a queued burst and immediate delivery on a quiet stream.
- [x] Share stable pending pointers between rewind and delivery, reserving the same queue and in-flight capacities.
- [x] Compare metadata storage and half-full backlog costs, run race and mutation checks, stalled writer scenarios, shared HDD load and make check.

Test isolated batch boundaries, real archive integration, positive delivery, negative empty input and failures, queue overflow stress, blocked disk chaos, 30 million frames per format and changed-code mutations. Preserve the original snapshot and acknowledgment gates.

At b665622 the burst test observed 385 channel entries for 385 queued evictions. One buffered signal now wakes the writer. The waiting count excludes in-flight packets, which remain in the preview storage until the write completes. The writer copies the oldest waiting batch under the queue mutex and releases it before disk I/O. The refill test blocks successive writes and checks that an outstanding signal still delivers the next burst and that an idle writer wakes for one eviction. Ten focused race runs passed.

The previous channel implementation used the same take-128-then-refill benchmark order via a temporary overlay. Median time across four runs dropped from 16,217 to 13,248 ns per batch. Default idle allocation dropped from 803,584 to 402,192 bytes on amd64. Both backlog benchmarks had zero per-batch allocations. Blocked rewind at 125,001 pending frames took 8.03 ms p95 through View.

The shipping buffered HDD workload remains incomplete. Binary passed at 104,906/s. JSONL acknowledged 29,923,945 of 30 million frames, with a single 76,055-frame overflow, ten missed disk reads and a missing live query. Worst keyboard p95 was 16.94 ms. The new synthetic replay combines 113 in flight from peak occupancy with 125,000 waiting and this rejection run. Their coincidence is an assumption. Both shipping and experimental race-enabled stall suites passed, including ordered recovery and loss boundaries.

A temporary 225,000-slot and 256 MiB payload ceiling absorbed the synthetic burst and passed 30 million frames per format on the HDD. JSONL reached 104,299/s, binary 102,738/s and worst keyboard p95 was 15.94 ms. Peaks of 89,426 and 78,042 never reached the shipping buffered limit. Keep shipping queue limits unchanged.

The final copy loop ranges over the bounded slice to make its index bounds explicit. Tagged lint and make check passed at 97.2% aggregate. Gremlins killed all eight selected changes. The final make benchmark-queue median was 14,268 ns per batch, 12% below the channel baseline. The unmodified make performance-soak-defaults-buffered gate passed both formats at 30 million frames each with no losses, 400 syncs and 798 successful disk reads each. JSONL reached 104,975/s with 16.14 ms keyboard and 6.16 ms rewind p95. Binary reached 101,955/s with 15.90 ms keyboard and 2.54 ms rewind p95. Peak pending was 49,978 and 40,821. This pair did not recreate the earlier extreme stall. Lossless operation under recurring longer stalls remains unproven.

## Reopen a complete stalled backlog

- [x] Exercise both archive formats with independent high-entropy 1 KiB payloads, summaries and realistic backing capacities for 201,168 pending records.
- [x] Block the writer, validate the 75,000-frame rewind target and payload accounting, then close and independently reopen the entire ordered stream.
- [x] Run the shared chaos scenario on the workspace drive and verify corruption and under-capacity failures. Keep the existing sustained and immediate disk-read gates.

The existing queue replay checks sequence markers with an in-memory sink. The blocked UI workload reuses a payload. This additional integration scenario connects both with real rotated files using the existing test-only large queue.

At 4b71537 a temporary overlay gave each queued frame its own touched 1,066-byte allocation and summary. Measured live heap growth after GC was 170 MiB at 125,001 pending and 306 MiB at 225,001 pending, excluding queue construction. With a 1,152-byte backing capacity per packet, the 225,001-frame trial used 344 MiB resident at the blocked checkpoint and reached 7.77 ms key-to-View p95. At 201,168 pending the process used 309 MiB resident and reached 8.65 ms p95. These are snapshots of the test process, not peak memory guarantees.

The permanent workspace test generates independent deterministic UDP payloads with 42 bytes of header space in 1,152-byte buffers. Both formats passed with the test-only large queue and under the race detector. A temporary 225,000-slot and 256 MiB profile also passed both reopen checks. Substituting the production buffered queue triggered 84,660 rejections at its payload ceiling. Flipping a payload bit immediately before writing or shifting the pending preview target by one frame failed both formats. The blocked test models the combined peak and rejection burst. It does not predict the frequency or duration of a real HDD stall.

## HDD packet detail

- [x] Use the existing three-million-record offline fixture with unique marked TCP payloads at 20 distant positions.
- [x] Request page-cache eviction for the private test file after indexing on Linux. Check exact timestamps, payloads and rendered detail below 100 ms p95 for PCAP and PCAPNG.
- [x] Preserve digest and directory checks and verify that a wrong offset or altered payload fails.

Filter and seek measurements use metadata. Opening detail adds the selected frame read and source verification to the timed path. Keep the existing portable benchmarks and PTY integration checks.

On /dev/sda4 (rotational ext4) at 56d4d44 the new three-million-frame tests measured 18.34 ms PCAPNG and 27.45 ms PCAP Enter-to-View p95. The longest detail took 28.92 ms. Each file had 20 distinct marked frames across its full range. Digest and directory checks passed after close. Linux FADV_DONTNEED applies only to the generated file and is advisory. This is not a guarantee of a physical seek for each sample.

The ordinary filter and seek suite reached 45.59 ms worst p95. Race-enabled offline tests, tagged lint and the compiled PTY tests for classic PCAP and both PCAPNG byte orders passed. Selecting the next record in PCAPNG and corrupting a selected payload byte in classic PCAP each failed the detail test at the first sample.

## Recover while capture continues

- [x] Reproduce a one-second backlog at the offered rate with independent UDP payloads and the shipping buffered profile.
- [x] Keep arrivals scheduled from the original start, measure backlog during recovery, require a successful 75,000-frame rewind from the archive while input remains open and reopen the complete sequence after close.
- [x] Validate both formats, queue exhaustion, data corruption and the original elapsed throughput gate.

The shutdown replay releases the stalled writer after input stops. This test measures whether new arrivals prevent catch-up. It supplements the independent shared-disk, keyboard and history checks.

At b8b79ea two measured trials held the first write through 105,000 arrivals on the workspace HDD. Both formats had 104,999 peak pending frames and ran concurrently. The original backlog took 248 and 258 ms to acknowledge for JSONL, 179 and 146 ms for binary. The final rates including shutdown were 104,995 and 105,025 frames/s respectively. Each format read the exact payload at sequence 345,000 from an archive snapshot taken at 420,000 arrivals before the final handoff and reopened all 500,000 frames after shutdown. These rates use scheduled frame groups, so the final group can complete just before its nominal interval ends.

Temporary overlays selected the smaller default queue, flipped the first payload byte before writing and shifted the history lookup by one record. Each fault failed both formats. The scheduled recovery trial uses generated packets and a real rotating archive. It does not establish recovery from a two-second outage or replace the sustained PTY and shared-disk workloads.

## Continuous input across extended and recurring stalls

Temporary overlays at f14fa0c kept the 500,000-frame test, independent 1 KiB UDP payloads, 1,152-byte allocations, 105,000/s offered rate, history checkpoint and full reopen checks. The shipping buffered queue hit its payload limit at 116,508 pending with 93,490 rejections observed in each format by the blocked checkpoint at 210,000 arrivals. A temporary 225,000-slot and 256 MiB profile gave these results.

| Arrivals before release | JSONL backlog ms | Binary backlog ms | JSONL frames/s | Binary frames/s |
| ---: | ---: | ---: | ---: | ---: |
| 210,000 | 444 | 263 | 104,950 | 105,018 |
| 220,500 | 527 | 278 | 105,022 | 105,026 |
| 224,750 | 486 | 273 | 104,906 | 104,997 |

Both formats passed all three cases. At 225,500 arrivals both failed with 444 to 480 rejections observed. The active batch size varies.

A separate overlay released writes at 105,000, 210,000 and 315,000 arrivals. It blocked again at the first batch boundary after 100,000 and 205,000 records written. Both profiles passed. Moving the blocks to 50,000 and 155,000 records caused the shipping buffered profile to reject 43,459 and 43,483 frames. The experimental profile passed both formats with peak pending at most 160,066 and at least 104,902 frames/s. These controlled writer stalls leave live NIC behavior and immediate history availability during a blockage unverified. Production profiles remain unchanged.

## Reduce JSONL payload encoding cost

- [x] Profile repeated stalls, then compare an 8 KiB lookup table with the standard encoder before changing storage code.
- [x] Check every Base64 character pair in both positions, padding, empty and oversized inputs, buffer reuse, invalid timestamps, fuzz compatibility and cross-platform builds.
- [x] Verify race, mutation, blocked-writer recovery, exact readback and full HDD endurance. Preserve all queue, retention and snapshot boundaries.

The temporary CPU profile on 2d4ce75 with twenty two-second holds attributed 6.57 of 16.89 WriteBatch CPU seconds to Base64. A pair lookup prototype reduced the 1 KiB benchmark median across six measurements from 872 to 616 ns/record. Keep standard padding and generate the table with the standard library.

A separate temporary fixture used a deterministic 1,066-byte pseudorandom frame. Six measurements per version gave median elapsed times of 894.7 ns before and 745.15 ns after, a 16.7% reduction. A temporary exhaustive comparison matched the standard library for all 16,777,216 complete triples. Permanent tests cover every pair in both positions and padded tails.

The Linux shared rotational HDD run used the shipping buffered queue, 32 MiB segments, 1 GiB retention and 400 competing syncs per format. Each trial acknowledged all 30 million frames and passed 399 rewind queries. The UI column takes the slower of the help and live p95 measurements.

| Format | Frames/s through shutdown | UI p95 ms | Rewind p95 ms | Peak pending |
| --- | ---: | ---: | ---: | ---: |
| JSONL | 104,963 | 15.99 | 6.74 | 2,007 |
| Binary | 104,978 | 16.01 | 2.51 | 3,035 |

The one-second writer hold passed in both formats with exact reopen of 500,000 frames each. Separate shutdown tests reopened 201,168 frames per format. Earlier experimental two-second recurring holds still lost JSONL records even with an enlarged queue. These loopback results measure a rotating archive on one drive. They do not establish sustained media flush throughput, physical NIC performance or lossless recovery from arbitrary stalls. SSD results are optional.

Local checks passed with 97.1% aggregate coverage, eight fuzz targets, two of two changed-code mutants killed and a strict docs build. Store tests cross-compiled for Windows amd64 and macOS arm64. Native execution remains open.

## Two-second writer stalls at ce7ed73

Temporary test overlays held the writer lock from arrival 50,000 through 260,000 in each cycle, using the shared chaos builder. Each isolated loopback run offered six million frames at 105,000/s on the same rotational HDD with 80 competing syncs. The existing test-only million-slot, 1 GiB queue isolates the recovery rate from the shipping queue limit. An initial attempt with both generators in one namespace failed input verification and is excluded from this comparison.

| Frames per cycle | Format | Peak pending | Dropped | Acknowledged/s | Worst UI p95 ms | Disk misses / 158 |
| ---: | --- | ---: | ---: | ---: | ---: | ---: |
| 300,000 | JSONL | 1,000,128 | 80,652 | 99,426 | 17.44 | 130 |
| 300,000 | Binary | 210,135 | 0 | 104,755 | 17.38 | 81 |
| 600,000 | JSONL | 210,161 | 0 | 104,817 | 17.40 | 28 |
| 600,000 | Binary | 210,147 | 0 | 104,598 | 17.47 | 44 |

All four runs failed the immediate disk history gate. In the three lossless runs, all 153 misses occurred before the target was acknowledged at snapshot time. Live preview covered every affected query. The history test reads 75,000 frames behind live input, about 714 ms at this offered rate. A two-second stall can keep that target in memory past the read deadline.

At 70% blocked time the writer needs about 350,000 records/s while available. At 35% it needs about 161,539/s. Enlarging the queue alone cannot guarantee sustained recovery. Preserve both immediate read assertions and distinguish pending preview from disk confirmation in future measurements. These are single trials under variable disk contention.

## Wider JSONL encoding

- [x] Compare the existing pair encoder with six bytes per iteration on the same pseudorandom frame.
- [x] Verify full blocks and remaining bytes at each read boundary with independent standard encoding, fuzz, race and mutation tests.
- [ ] Check recovery, shutdown and exact reopen during stalls, then run both buffered formats on the shared HDD. Keep the repeated outage comparison separate from the shipping workload.

### Encoder progress during mutation testing

- [x] Reproduce the zero stride with a bounded mutation and the block boundary test.
- [x] Use a fixed six-byte input stride for the four 12-bit fields.
- [x] Verify boundary and short inputs, archive integration, stress, fault recovery, load and mutation coverage.

Gremlins changed the input advance from 2 × 3 to integer 2 / 3. A temporary Go overlay capped the loop at four writes and reproduced the failure on a 20-byte input. A fixed six-byte stride passed the bounded test, the store race suite and 164,830 fuzz executions. All nine changed-code mutants were killed in a separate 4 GiB scope.

## Shared HDD retention comparison at 629e5c2

The existing CLI accepts `-archive-buffered -archive-cap-gib 0.25`. A temporary Go overlay set only MaxTotalBytes to 256 MiB before runWithDiskLoad. The default runs used `make performance-soak-defaults-buffered`. All eight trials ran separately on /dev/sda4 (ext4, rotational) with 32 MiB segments, 30 million frames per trial, 1 KiB payloads and 400 competing 16 MiB syncs due in 300 seconds. All 240 million frames were acknowledged with zero archive drops or failed writes. Rows follow execution order.

| Retention | Format | Records/s | Worst UI p95 ms | Peak pending | Syncs | Disk misses / 798 | Result |
| --- | --- | ---: | ---: | ---: | ---: | ---: | --- |
| 256 MiB | JSONL | 104,923 | 17.75 | 74,928 | 400 | 0 | Pass |
| 256 MiB | Binary | 104,978 | 17.35 | 4,633 | 400 | 0 | Pass |
| 1 GiB | JSONL | 104,971 | 15.78 | 3,286 | 400 | 0 | Pass |
| 1 GiB | Binary | 104,968 | 15.85 | 3,246 | 400 | 0 | Pass |
| 256 MiB | Binary | 104,976 | 16.11 | 3,274 | 400 | 0 | Pass |
| 256 MiB | JSONL | 104,759 | 17.71 | 57,817 | 400 | 0 | Pass |
| 1 GiB | JSONL | 99,982 | 17.51 | 95,587 | 373 | 1 | Fail |
| 1 GiB | Binary | 99,986 | 17.48 | 97,765 | 370 | 2 | Fail |

On the final two runs the archive drained before the competing writer reached the deadline. JSONL query 223 and binary query 85 requested records beyond the acknowledged count at snapshot time. Both were available through preview. The original disk assertions failed. With 256 MiB, the retained suffix contained 138,110 JSONL frames or about 214,760 binary frames. At the offered 105,000/s that leaves about 1.32 or 2.05 seconds of rewind. Shared drive load varied. Keep the 1 GiB default and its acceptance checks intact.

## Separate segment size and competing reads at 3bbdcfb

Eight isolated Linux loopback trials used 1 GiB retention, the shipping buffered queue, 30 million 1 KiB payloads, and 400 competing synced 16 MiB writes on rotational ext4 sda4. The 24 MiB overlay changed the default file limit and matching lower bound for retained bytes. This kept the same pre-rotation behavior and required 43 retained segments. The 32 MiB runs retained 32 segments. No production changes were made.

A separate overlay added direct reads of a synced 800 MiB fixture in the test directory at every 75,000-frame checkpoint. An independent worker read eight 256 KiB blocks or 64 32 KiB blocks per checkpoint. Block i read position (1327 × i) modulo the number of blocks. Each block had its ordinal checked. The same deadline included read completion. Read totals from sda were 0.839 to 0.840 decimal GB. Busy seconds and writes are whole-device counter deltas over each test process, including fixture creation and unrelated activity.

| MiB per segment | Format | Direct reads | Records/s | Worst UI p95 ms | Peak pending | Busy s | Written GB |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 24 | JSONL | 0 | 104,974 | 16.54 | 11,944 | 63.4 | 7.70 |
| 32 | JSONL | 0 | 104,972 | 16.28 | 18,151 | 64.5 | 7.85 |
| 32 | Binary | 0 | 104,978 | 16.24 | 11,604 | 75.1 | 9.22 |
| 24 | Binary | 0 | 104,970 | 16.19 | 17,352 | 71.0 | 8.69 |
| 32 | JSONL | 3,200 | 104,976 | 16.78 | 6,662 | 84.6 | 7.96 |
| 32 | Binary | 3,200 | 104,977 | 17.06 | 5,718 | 85.3 | 7.69 |
| 32 | Binary | 25,600 | 104,975 | 17.22 | 4,661 | 211.9 | 7.70 |
| 32 | JSONL | 25,600 | 104,975 | 17.18 | 11,502 | 187.5 | 7.68 |

All eight passed every gate, including both reads of each history target and zero loss. Smaller segments had mixed effects on pending depth. Retain the default. These trials did not reproduce the earlier missed deadlines. Device writes were much lower than logical archive volume because rotated pages can expire before writeback. No claim of durable capture follows from acknowledgment.

## Reproduce HDD writeback pressure

- [x] Compare the shipping buffered queue with 1 GiB retention in 4, 8 and 16 GiB Linux scopes and 256 MiB retention at 4 GiB. Use fresh scopes and no swap.
- [x] Add a separate 4 GiB benchmark for the existing 0.25 GiB CLI setting. Keep the original default tests, deadlines, disk verification and loss checks.
- [x] Verify the generated command, negative mutations, full 30-million-frame trials, docs and make check.

Each short trial used a separate systemd user scope around the test process, with no swap. Six million high-entropy frames and 80 competing 16 MiB syncs ran against ext4 on rotational sda4. The 256 MiB comparison used a temporary archive options overlay. Host background and foreground dirty ratios were 10 and 20 percent. Device bytes include all traffic during the process lifetime. Per-scope io.stat was unavailable. Memory events recorded no OOM kills.

| Scope GiB | Retention MiB | Format | Acknowledged/s | Dropped | Syncs | Device GB written | Result |
| ---: | ---: | --- | ---: | ---: | ---: | ---: | --- |
| 4 | 1024 | JSONL | 76,244 | 1,420,925 | 29 | 8.25 | Fail |
| 4 | 1024 | Binary | 93,322 | 396,735 | 47 | 7.45 | Fail |
| 16 | 1024 | Binary | 104,867 | 0 | 80 | 1.36 | Pass |
| 16 | 1024 | JSONL | 104,789 | 0 | 80 | 1.37 | Pass |
| 4 | 256 | Binary | 104,886 | 0 | 80 | 1.39 | Pass |
| 4 | 256 | JSONL | 104,783 | 0 | 80 | 1.37 | Pass |
| 8 | 1024 | JSONL | 99,928 | 0 | 74 | 7.90 | Fail |
| 8 | 1024 | Binary | 99,905 | 0 | 79 | 6.46 | Fail |

The difference is consistent with writeback before expiration. Queue enlargement alone cannot reduce the sustained physical write rate. Keep retention explicit because reducing it changes the available history.

The new make performance-soak-compact target passed both 30-million-frame runs. JSONL acknowledged 104,975/s and binary 104,976/s, with no losses and 400 syncs each. Slower UI p95 was 16.27 and 16.02 ms respectively. Reopen checked 138,110 and 214,761 retained frames. Both passed 399 rewind queries and 798 disk reads. The systemd scope includes the generator and charged page cache. This result does not establish 1 GiB retention under the same pressure.

The dry-run regression failed before the target existed. All workspace race tests passed, including three explicit recipe mutations for memory, swap and retention. Gremlins selected zero production mutants in this benchmark-only diff. Strict docs and make check passed with 97.3% aggregate coverage.

## Retention sensitivity at 68b5d28

Temporary Go overlays varied only MaxTotalBytes. Separate 4 GiB systemd scopes without swap ran on rotational ext4 sda4, keeping the buffered queue, 32 MiB rotation, 105,000/s offered rate, 1 KiB payloads, 75,000-frame history stride and 16 MiB competing syncs. At six million frames both formats passed at 384 and 512 MiB, with 80 syncs each. The 30-million-frame trials below required 400 syncs. The last two used the unmodified make performance-soak-compact target.

| Retention MiB | Format | Acknowledged/s | Dropped | Disk misses / 798 | Syncs | Result |
| ---: | --- | ---: | ---: | ---: | ---: | --- |
| 384 | Binary | 99,639 | 95,715 | 8 | 345 | Fail |
| 512 | Binary | 99,967 | 0 | 0 | 375 | Fail |
| 512 | JSONL | 99,934 | 13,228 | 12 | 359 | Fail |
| 384 | JSONL | 103,429 | 0 | 0 | 400 | Pass |
| 320 | JSONL | 104,907 | 16,312 | 3 | 400 | Fail |
| 320 | Binary | 102,978 | 19,292 | 3 | 400 | Fail |
| 256 | JSONL | 104,583 | 109,183 | 4 | 400 | Fail |
| 256 | Binary | 104,979 | 0 | 0 | 400 | Pass |

All UI p95 measurements stayed below 18 ms. JSONL at 256 MiB lost one consecutive run to queue saturation with zero write errors and no sampled kernel or device drops. At 320 MiB the whole device wrote 15.58 GB for JSONL and 18.11 GB for binary. These totals include other processes. No tested retention cap establishes a repeatable lossless result for both formats in this scope. Preserve all default and compact acceptance gates.

## Access the newest archived packets

- [x] Reproduce the missing recent range with a fixed clock and archive entries younger than five seconds.
- [x] Add r for the latest quarter second and quarter-second scrubbing until return to live. Preserve the existing ten-second arrow controls, filter editing, offline controls, stale request protection and export checks.
- [x] Exercise exact endpoints, consecutive windows, blocked writer recovery, archive formats, PTY load, mutation, docs and repository checks.

The first standard backward step misses the newest five seconds, longer than compact retention at target rate. The recent view uses adjacent quarter-second windows with inclusive upper endpoints. Both archive formats reproduced the missing request before implementation and passed afterward, including blocked writer recovery. Race checks, docs, make check (97.3% aggregate) and all three selected mutations passed.

The Linux terminal run processed one million synthetic TCP frames at 104,846 frames/s including shutdown with no losses. Across 47 pairs the first terminal response measured 17.075 ms p95 for recent and 17.080 ms for live. A preview can appear before the archive read completes. Long-duration HDD reliability remains open.

## Shared HDD retention and process memory at 3a09bab

- [x] Compare the buffered queue at 4 GiB with GOMEMLIMIT=256MiB across both retention settings.
- [x] Extend the 16 GiB default retention comparison to 30 million frames per format without a Go memory override.
- [x] Document the reproduction command and separate UI response from archive acceptance.

Each process ran in a fresh systemd scope without swap on rotational ext4. All cases used 32 MiB segments and the same offered rate and competing sync cadence. Runs differ in duration and host load. No production settings changed.

| Scope GiB | Retention MiB | Format | Frames offered | Acknowledged/s | Queue drops | Syncs |
| ---: | ---: | --- | ---: | ---: | ---: | ---: |
| 4 | 256 | JSONL | 30,000,000 | 104,972 | 0 | 400/400 |
| 4 | 256 | Binary | 30,000,000 | 104,974 | 0 | 400/400 |
| 4 | 1024 | JSONL | 6,000,000 | 76,077 | 1,431,182 | 37/80 |
| 4 | 1024 | Binary | 6,000,000 | 96,840 | 185,682 | 55/80 |
| 16 | 1024 | JSONL | 30,000,000 | 104,976 | 0 | 400/400 |
| 16 | 1024 | Binary | 30,000,000 | 104,972 | 0 | 400/400 |

The 4 GiB default retention cases failed 81 and 21 history reads out of 158 respectively. Both reported zero write failures. Reducing Go runtime memory alone did not resolve saturation. At 16 GiB peak pending frames were 23,442 and 10,185 respectively. Both passed retained sequence verification. Keep the constrained-memory issue open.

## Full-range offline time seeks

- [x] Reproduce a reverse seek past the beginning of three million packets spaced one microsecond apart. A temporary test overlay measured 101.06 ms p95 on PCAP and 99.69 ms on PCAPNG. Keep the 100 ms gate.
- [x] Read only the indexed timestamp on each step. Retain file order, untimed handling and exact ten-second boundaries.
- [x] Check both directions on both formats, dashboard, filter, flow, unchanged files, HDD details, race, mutation and repository checks.

The timestamp accessor avoids copying the rest of each packet during a scan without adding a second index. All four three-million-frame runs verified input digests, directory contents, multi-field filters, empty results, clearing, flow and dashboard. The 20-sample seek p95 timings include model rendering.

| Format | Span | Forward ms | Reverse ms |
| --- | --- | ---: | ---: |
| PCAPNG | 30 s | 24.42 | 44.95 |
| PCAP | 30 s | 14.19 | 28.65 |
| PCAPNG | 3 s | 63.11 | 83.32 |
| PCAP | 3 s | 65.30 | 83.60 |

HDD detail p95 after cache advice was 8.32 ms for PCAPNG and 11.64 ms for PCAP. Focused race checks passed. Gremlins selected zero mutants for the changed lines. Separate temporary overlays returned a zero timestamp or bypassed the filtered index for the source or candidate. All three failed the intended tests under individual 4 GiB scopes without swap.

Strict docs and make check passed with 97.3% aggregate coverage.

## Shared HDD repeat at f6a9bb0

- [x] Repeat the 30-million-frame buffered trials from 3a09bab and test the default queue on the same rotational ext4 drive. Use separate Linux scopes with 16 GiB memory ceilings, no swap, 1 GiB retention and 32 MiB segments.
- [x] Check queue peaks, acknowledgments through shutdown, terminal latency, history queries, competing syncs and reopened sequence continuity.

| Queue | Format | Acknowledged/s | Peak pending | Slower UI p95 ms | Rewind complete p95 ms | First retained sequence |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Buffered | JSONL | 104,978 | 5,639 | 16.06 | 6.41 | 29,394,994 |
| Buffered | Binary | 104,977 | 8,577 | 15.98 | 2.61 | 29,128,815 |
| Default | JSONL | 104,977 | 3,723 | 16.70 | 6.90 | 29,394,994 |
| Default | Binary | 104,967 | 3,020 | 15.91 | 2.27 | 29,128,815 |

Each run completed all 400 competing syncs and 399 live rewind checks. All four acknowledged every frame, drained to zero pending, reported no write failures or drops and reopened through sequence 29,999,999. Last sampled libpcap kernel and device drops were zero on isolated loopback. These measurements exclude physical adapters and do not resolve the 4 GiB full-retention failures.

## Complete recent archive response

- [x] Distinguish the first preview from the completed recent window in a temporary PTY trial. At 505d5bf the serial JSONL trial timed out waiting for response 42. Binary reached 66.53 ms p95 without competing traffic. A separate six-million-frame binary trial under shared HDD load missed 21 competing syncs and measured 299.28 ms recent p95 despite zero drops.
- [x] Keep first-response coverage and add a timed PTY check through the loaded snapshot for both formats. Avoid reporting blocked or incomplete history as ready.
- [x] Decode large indexed JSONL windows concurrently on one verified file, preserving line boundaries, damaged-record counts, order, short reads and the original binary path.
- [x] Verify exact rows, corruption and recovery, race, load, stress, mutation, docs and repository checks. Keep shared HDD contention separate.
- [x] Require more than 1,000 visible rows so the live ring alone cannot pass. With one million synthetic TCP frames per format and 47 transitions each, JSONL reached 104,841 frames/s and 83.58 ms p95, binary 104,845 frames/s and 50.23 ms p95. Both drained without drops or failures. The earlier binary run at 166 ms and the competing-write miss remain evidence of sensitivity to disk stalls.
- [x] Focused race tests, strict docs and all 31 selected mutations passed against 505d5bf with a 4 GiB mutation limit. The diff filter skipped 1,147 mutations.

## Complete snapshots on a shared rotational drive

- [x] Reproduce with the buffered queue, default retention, private loopback and synced writes. At fcd9607 the temporary experiment saved all six million frames per format. Binary passed at 101,580 frames/s, 86.37 ms p95 and 80/80 syncs. JSONL missed at 99,921 frames/s, 133.51 ms p95 and 77/80 syncs. Its queue had drained before the competing writer timed out.
- [x] Make the workload reproducible without changing the help-view benchmark, input rate, time budget or disk verification.
- [ ] Require both formats to pass with no lost frames, full competing traffic and completed archive views under 100 ms p95.

The permanent target in a 16 GiB scope on /dev/sda4 showed variability. JSONL saved six million frames at 104,591 frames/s with 80/80 syncs but took 115.94 ms p95. Binary saved six million at 99,927 frames/s with 73/80 syncs and 199.06 ms p95. Neither lost records. Binary live return also took 115.66 ms p95. Measure the delay between scheduled and actual key delivery separately from rendering before attributing those misses to decoding.

### In-flight snapshot boundary

- [x] Trace the shared workload. Slow binary openings spent about 100 ms freezing the view and 28 ms reading it in the ordered trace sample. A JSON metadata-only decoding prototype took 8.7–9.4 µs per row against 8.4–9.3 µs normally and allocated more. Discard it.
- [x] Reproduce a stalled overlapping write. Use the saved complete prefix only for the exact batch still owned by the pipeline. Reject stale, replaced, truncated and rotated segments.
- [x] Validate both formats, ties, ordering, failure recovery, races and bounded mutations. Measure the original shared workload without tracing.

The new test first exposed two rows instead of one after an overlapping flush in both formats. The pipeline now pairs the previous disk prefix with the pending queue only for the same writer buffer, length and generation. Rotation invalidates the shortcut. A changed generation returns to the existing serialized path.

In the 16 GiB shared trial, JSONL sustained 104,458 frames/s at 82.56 ms snapshot p95 with all 80 competing syncs. Binary reached 51.43 ms p95 but failed at 99,942 frames/s with only 72 syncs by the deadline. Each format saved six million frames with zero failures or drops. The binary queue had drained at input completion. A single trial does not establish sustained reliability. Focused race tests and all 13 selected mutations passed against 5c966e0 with 1,178 skipped by the diff filter.

### Shared HDD under memory pressure at d7338e8

The same private loopback test ran on rotational ext4 under a 4 GiB systemd scope with swap disabled. Each row offered six million frames with 1 KiB payloads. The two retention settings ran sequentially, so external contention can vary. A timeout prevents a valid p95 result.

| Retention MiB | Format | Dropped | Synced writes | Frames/s including shutdown | Snapshot p95 |
| ---: | --- | ---: | ---: | ---: | ---: |
| 1024 | JSONL | 1,320,508 | 29/80 | unavailable | timeout at response 30 |
| 1024 | Binary | 337,132 | 53/80 | unavailable | timeout at response 122 |
| 256 | JSONL | 0 | 80/80 | 104,831 | 82.37 ms |
| 256 | Binary | 0 | 80/80 | 104,843 | 50.21 ms |

Both 256 MiB trials completed 285 recent snapshot openings and 79 independent history queries. Reducing retention shortens rewind history. Preserve the 1 GiB default and keep the larger workload open.

```fish
systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 make performance-shared-recent
systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 make performance-shared-recent shared_args='-args -buffered-archive-queue -shared-recent -quarter-gib-retention'
```

### Reserve new HDD segments before use

A temporary Linux overlay on 26b07d3 called fallocate with FALLOC_FL_KEEP_SIZE for each newly opened segment before binding its index. Existing 32 MiB rotation, 1 GiB retention, buffered queue and six-million-frame shared snapshot workload stayed unchanged. In a 4 GiB no-swap scope JSONL dropped 1,424,729 frames and completed 34/80 syncs. Binary dropped 174,081 and completed 53/80. The scope peaked at 2,617,315,328 bytes with no memory.max events or OOM kills. Device sectors written increased by 31,574,288 across both tests, including unrelated host traffic. No production change. Reserving new extents alone did not meet the gate.

## Completed snapshots throughout endurance capture

- [x] Run 30 million private loopback frames per format at 68a205f with 1 GiB retention and a 16 GiB no-swap scope. All 400 competing syncs and 399 live queries passed per format. JSONL reopened sequences 29394994–29999999 and binary 29128816–29999999 with no gaps. The 4 GiB full-retention miss remains open.
- [x] Expose named full and compact targets and verify generated recipes.

The compact target passed both 30-million-frame trials at 4 GiB with 400/400 syncs per format and zero drops. JSONL reached 104,965 frames/s and 82.40 ms p95. Binary reached 104,975 and 49.67 ms. The generated full recipe uses the same duration and arguments as the successful 16 GiB comparison.

### Default queue endurance at 54bf70b

- [x] Remove only the buffered queue flag from both completed-snapshot workloads. In each of four runs all 30 million frames were acknowledged, all 400 competing writes synced and 399 live history queries passed. The 1,428 transitions per view measured through the completed snapshot and return to live. See docs/performance.md for the commands and results.
- [x] Keep the 4 GiB full-retention issue open. The compact comparison trades retained time for a smaller disk footprint.

### Terminal failure counters

- [x] Reproduce the missing information. At b37a25b an isolated 4 GiB, 1 GiB retention trial without the competing writer timed out at JSONL response 38. A diagnostic overlay at the same response showed 1,174,855 queue drops, zero write failures and 125,128 peak pending records. Binary passed at 104,885 frames/s and 65.75 ms p95. These are diagnostic runs only.
- [x] Preserve terminal errors and include queue counters on failed history trials without waiting on the writer or disclosing its error text.

The bare-error control missed both blocked and failed write counters. Five race-enabled repetitions passed with the new diagnostics. Both shared trials under 4 GiB with 1 GiB retention failed the original deadline. Peak pending reached 125,128 in each. All 1,477,204 JSONL drops and 396,383 binary drops came from full queues. There were zero payload-limit drops and zero failed writes. Progress excludes the initial UI handoff. The bounded mutation command selected no production changes. Local make check passed at 97.3%.

### Rolling history capacity at d3f54cb

- [x] Use the default-queue runs at 54bf70b to compare final segment bytes against reopened contiguous sequence counts. Full JSONL retained 1,043,500,202 bytes for 605,006 frames and binary 1,068,749,419 for 871,185. Compact JSONL retained 238,208,792 bytes for 138,110 frames and binary 263,464,251 for 214,761.
- [x] Divide counts by the target rate to estimate equivalent history. Multiply measured bytes per frame by the target rate for logical writes. Exclude the competing writer and distinguish filesystem caching.

### Distinguish HDD stalls from memory reclaim at b3066cc

- [x] Run make performance-shared-recent with unchanged 1 GiB history, 128 MiB queue, 80 competing syncs and six million private loopback frames per trial.
- [x] Wrap each test executable separately in a fresh systemd user scope with MemorySwapMax=0. Read the scope's pressure totals, memory.peak, memory.events and memory.stat at exit. Difference /sys/block/sda/stat before and after each executable for host-wide writes and busy time.
- [ ] Resolve sustained 4 GiB losses without shortening the rewind window or dropping competing writes.

| Limit GiB | Format | Peak bytes | Device GB written | Busy s | I/O some / full s | Drops | Syncs | Frames/s | Snapshot p95 ms |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 4 | JSONL | 2198200320 | 8.34 | 59.86 | 7.67 / 6.57 | 1453092 | 26 | unavailable | timeout |
| 4 | Binary | 2437431296 | 7.37 | 56.78 | 5.40 / 4.62 | 342054 | 42 | unavailable | timeout |
| 8 | JSONL | 2482851840 | 7.33 | 57.23 | 3.83 / 2.96 | 0 | 70 | 99911 | 82.71 |
| 8 | Binary | 2666446848 | 6.30 | 50.90 | 2.71 / 2.22 | 0 | 80 | 101569 | 49.46 |
| 16 | JSONL | 2661724160 | 1.38 | 11.73 | 0.62 / 0.44 | 0 | 80 | 104742 | 82.79 |
| 16 | Binary | 2673422336 | 1.36 | 10.97 | 0.63 / 0.47 | 0 | 80 | 104858 | 50.17 |

All scopes reported zero memory stall time, page scans, file refaults and memory.max events. Both 4 GiB queues peaked at 125,128 pending records and every rejection was queue-full. The 8 GiB JSONL run missed both shutdown throughput and sync count despite zero loss. Binary passed here but missed one sync in a previous 8 GiB trial. Trials ran sequentially on rotational ext4 sda4. Device counters include unrelated activity and cleanup. Scope I/O stall totals include the competing writer. The contrast supports writeback pressure without proving which thread stalled.

### Rotation timing and dirty pages at 44b5e13

- [x] Sample cgroup memory.stat and process I/O at segment creation in a temporary overlay. Keep six million private loopback frames, 1 GiB retention, the buffered queue and 80 competing syncs.
- [x] Verify the 10 GiB result independently with the unmodified 30-million-frame terminal workload.

| No-swap ceiling | Format | Peak sampled dirty MiB | Longest rotation interval ms | Canceled writes MiB at last sample | Drops | Syncs / 80 |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| 4 GiB | JSONL | 741 | 2,182 | 0 | 1,321,557 | 32 |
| 4 GiB | Binary | 752 | 2,156 | 0 | 264,647 | 46 |
| 10 GiB | JSONL | 1,056 | 369 | 4,312 | 0 | 80 |
| 10 GiB | Binary | 1,052 | 388 | 2,568 | 0 | 80 |

Intervals measure the time between opening successive 32 MiB files, including all encoding and writes. Process canceled writes include dirty pages discarded on unlink. These samples cannot attribute an individual stall to a syscall. Both 4 GiB scopes reported zero page scans at the final sample. All rejections came from full queues. The 10 GiB binary trial reported 81,577 page scans and still passed.

The unmodified 10 GiB trials acknowledged 30 million frames each at 102,836/s JSONL and 104,973/s binary. Both passed all 400 syncs and 399 live queries. See docs/performance.md for the command and p95 results. Keep the 4 GiB full-retention issue open.

### Dedicated HDD control at a286002

- [x] Run a temporary test overlay without the competing writer, retaining 1 GiB history and the completed snapshot workload.
- [x] Add a separate repeatable target for the 4 GiB no-swap binary control with the buffered production queue. Preserve shared tests.
- [x] Check workspace placement, target selection, duration and queue mutations, then run the real control, docs and repository checks. Existing archive fault tests cover writer failures.

The temporary 30-million-frame trial sustained 104,979/s with snapshot p95 50.25 ms and live p95 16.31 ms. Host-wide sda counters increased by 36.63 GB written and 281.56 seconds busy during 289.19 seconds. The permanent target repeated at 104,974/s and 65.76/15.93 ms. Both had zero loss, 399 live queries, 1,428 transitions per view and clean reopen. This isolates the competing workload and does not close the shared HDD gate.

The workspace test failed before the target existed. Race-enabled workspace checks caught wrong workload, duration and queue recipes. Bounded Gremlins selected zero production mutants. Tagged lint identified a conditional in the offline benchmark, now a switch. Tagged lint, make performance-offline, strict docs and make check passed (97.3% aggregate).

### Eviction lock lifetime

- [x] Reproduce TestSegmentPinRace failing with EWOULDBLOCK by keeping a duplicate descriptor through the real eviction close.
- [x] Distinguish detached segments from busy live writers, preserve active writer locks, and verify async close limits, errors, recovery, concurrent repetitions, load and mutation.

At f17cad9 the repository race suite reported EWOULDBLOCK instead of a stale path. Holding a duplicated descriptor across close reproduced both removed and replaced cases. A busy pin now checks the path solely to classify the failure. A locked live entry stays busy. Race tests passed 100 repetitions, including active writer protection. Both explicit mutation overlays failed as expected. Close limits, injected close failures and make check passed. Darwin store tests cross-compiled for both architectures.

- [ ] Resolve intermittent loss on the dedicated HDD control. Two discarded explicit-unlock trials lost 311,918 and 114,943 frames. An original-close control passed at 104,969/s and 65.77 ms snapshot p95. The final busy-pin fix retains the original close path. Its 30-million-frame trial lost 137,921 to queue saturation with a longest run of 93,019, zero write failures and a timeout at snapshot 136. This leaves load coverage incomplete. Sequential comparisons cannot isolate host contention.

### Distinguish incomplete recent history from an unresponsive terminal

- [x] Profile dedicated binary capture at d1d7ec1 using temporary Go overlays. Both the first loss at input 3,219,976 and loss 50,001 at input 4,027,827 found the writer in syscall.Write through bufio.Flush. 101 of 103 batches over 50 ms did not rotate. The trial dropped 100,329 frames and timed out on opening 153.
- [x] Reproduce the marker reader waiting beyond a completed incomplete-history response. Preserve partial-frame, loading and live-view behavior.
- [x] Fail the trial on every incomplete snapshot, withhold incomplete latency results, and finish the scheduled stream, keyboard shutdown and archive checks. Verify race, load, forced loss and mutation.

Three regression cases failed before the change. A later real snapshot could even conceal an earlier gap. Five race repetitions passed after the change. The explicit mutation suite caught missed gaps, premature acceptance of partial output, unrelated views and both prior terminal faults. Gremlins selected no production mutations. An injected banner on every ready snapshot correctly failed both million-frame trials at 47/47 incomplete despite zero packet loss and full acknowledgment. Performance-tagged lint, strict docs and make check passed at 97.3% aggregate.

At 4 GiB with 1 GiB retention the shared HDD workload still failed. JSONL lost 1,521,864 frames and reported 94/285 incomplete snapshots. Binary lost 345,318 and reported 23/285. Both processed all six million inputs, shut down by keyboard in under 43 ms and detected gaps on reopen. No valid snapshot p95 was available. At 16 GiB both passed all 285 transitions per view with zero loss. JSONL reached 104,786/s and 82.33 ms snapshot p95. Binary reached 104,833/s and 49.43 ms.

### Account for competing I/O under constrained writeback

- [x] Compare a temporary 500,000-slot, 512 MiB queue at d9b88c0 in 4 GiB scopes. Shared JSONL dropped 1,123,669 frames and completed 21/80 syncs. Binary dropped 15,407 and completed 32/80. Peak memory was 3,745,787,904 and 3,583,668,224 bytes. Both hit the slot limit. Dedicated binary passed 30 million frames at 104,979/s with snapshot p95 66.57 ms but peaked at just 52,118 pending. Do not enlarge the shipping queue based on this evidence.
- [x] Separate cumulative write and sync times on every shared trial, including calls returning errors. Preserve deadline checks and successful sync accounting.
- [x] Test deterministic timing, failures, recovery, backlog, mutation, race and both HDD formats under load.

Seven deadline and timing mutations were exercised through the explicit mutation suite, including overwritten write and sync totals and missing failed barriers. Bounded Gremlins selected zero production mutants. Race tests covered real failures, recovery, cancellation and 400 queued writes. Tagged lint passed. Time excludes calls still blocked when the deadline expires.

| Scope | Format | Competing write s | Competing sync s | Completed / 80 | Archive drops | Incomplete snapshots / 285 |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| 4 GiB | JSONL | 16.695 | 38.503 | 25 | 1,490,994 | 91 |
| 4 GiB | Binary | 11.197 | 43.259 | 45 | 372,906 | 23 |
| 16 GiB | JSONL | 0.622 | 11.295 | 80 | 0 | 0 |
| 16 GiB | Binary | 0.647 | 11.593 | 80 | 0 | 0 |

Each row used six million frames, 1 GiB retention, the shipping buffered queue and a fresh no-swap scope. The 16 GiB controls passed at 104,739 and 104,845 frames/s with p95 completed snapshot times of 82.58 and 50.23 ms respectively. The 4 GiB gate remains open. Both competing writers spent over 54 seconds in returned I/O calls, mostly Sync. More archive queue slots cannot restore the competing writer's missing syncs.

### Binary metadata and payload-only disk control at 73faa10

- [x] Compare a temporary private binary encoding under the shared six-million-frame workload. Keep 1 GiB retention, 32 MiB rotation, 1 KiB high-entropy UDP payloads, 125,000 waiting slots and all existing deadlines.
- [x] Remove all non-payload bytes in a disk-only control to estimate headroom before investing in a format change. Verify the complete surviving suffix. Do not count this control toward application acceptance.

The prototype changed the signature, packed the timestamp with Time.AppendBinary and omitted the generated summary only when it matched Packet.String exactly. The reader reconstructed that summary after matching. Race-enabled round trips verified 128 frames in each of three time zones, including custom and empty summaries. Generated records used 1,125 bytes compared with about 1,227 bytes in the standard workload. This experiment excluded migration and long-term compatibility with future renderers.

| Scope | Encoding | Queued frames rejected | Syncs / 80 | Incomplete / 285 | Device GB written |
| --- | --- | ---: | ---: | ---: | ---: |
| 4 GiB | Current | 394,687 | 44 | 25 | 7.50 |
| 4 GiB | Prototype | 93,320 | 51 | 6 | 7.33 |
| 16 GiB | Prototype | 0 | 80 | 0 | 1.36 |

The 16 GiB trial acknowledged 104,886/s with 65.85 ms snapshot p95. Runs were sequential, so differences in loss cannot be attributed solely to the encoding. The 4 GiB prototype missed both loss and sync budgets. Keep the current format.

The separate 4 GiB disk control scheduled six million independently generated 1,024-byte payloads at 105,000/s in batches of 128 and issued 16 MiB competing writes followed by Sync on the same 75,000-frame cadence. It used 32 rotating 32 MiB files and excluded headers, metadata, capture, indexing, queries and rendering. The producer regenerated each scheduled batch without a queue, so lag measures estimated backlog, not actual drops. Submission finished in 57.143 s, but peak lag was 2.281 s (239,532 frames) and just 72/80 syncs met the 60 s deadline. All 1,019,264 surviving payloads matched after reopen. The device wrote 7.19 GB including unrelated activity. This single control does not establish a universal drive ceiling. It shows why even removing every metadata byte may leave the shared workload short of its target.

### Chronological offline seeking

- [x] Check forward and reverse ties, exact and fractional boundaries, filters, missing times and clock regressions. Reproduce the full-scan cost before optimization.
- [x] Record whether every indexed frame is timed and nondecreasing. Use binary search only for such captures, preserving file order and the fallback scan.
- [x] Verify race, malformed-input recovery, read-only terminal browsing, three-million-frame trials, mutation and repository checks.

At ebe1394 the dense classic PCAP reverse seek reached 92.49 ms p95. All 14 real-file navigation cases passed the original scan before switching chronological captures to binary search. A single flag covers the entire file including section boundaries. Missing times or any clock regression preserve the scan for every selection. Four capture-level tests killed a surviving timestamp presence mutation. Bounded Gremlins killed all ten selected mutations and skipped 1,231. Race, fault recovery, compiled read-only terminal, summary, docs and make check passed at 97.4% aggregate. Windows test packages for the CLI, UI and capture cross-compiled.

The same three-million-frame suite measured forward/reverse p95 of 0.774/0.920 ms for PCAPNG and 0.734/0.921 ms for classic PCAP over 30 seconds. Three-second inputs measured 0.536/0.709 and 0.527/0.721 ms respectively. Timings cover key input through View after indexing. All four trials verified unchanged file digests and directory contents.

### Shared HDD at 9 GiB

- [x] Run make performance-soak-recent at 8ba9fd9 under MemoryMax=9G and MemorySwapMax=0 with the 1 GiB archive. Both formats passed 30 million frames and 400 competing syncs each. Peak pending records reached 43,780 for JSONL and 25,368 for binary. Snapshot p95 reached 82.25 and 49.18 ms respectively. The 4 GiB full retention failures remain open.

- [x] Compare the default queue at c45b6fd with the same 9 GiB ceiling, no swap and 1 GiB retention. Both failed. JSONL dropped 94,544 frames and binary dropped 1,863, all from full queues. Both missed the competing sync deadline. Keep the lossless requirement open.
- [x] Trace runWithDiskLoad through measureTerminal and awaitTerminalFrame. Both queue profiles time scheduled input through the final cursor command, including the complete snapshot marker.

### Separate slow flushes from rotation under the 4 GiB ceiling

- [x] Time buffer flushes, rotation and retention calls lasting at least 50 ms in a temporary build of 3774209. Repeat with 64 MiB default segments and the matching retained-size check. Keep the two-file, 64 MiB close budget and the 1 GiB retention cap.
- [x] Reject the larger segments. All four runs lost frames, returned incomplete snapshots and missed the competing sync deadline.

Each invocation ran make performance-shared-recent in its own 4 GiB no-swap scope on rotational ext4. Each format received six million frames through private Linux loopback. The instrumented runs include scheduling delays. Rotation can include a flush, so times must not be added. The table counts only buffer flushes lasting at least 50 ms. The longest rotation column includes only rotations above the same threshold.

| Segment MiB | Format | Slow flushes | Slow flush time s | Longest flush ms | Longest rotation ms | Queue drops | Syncs / 80 |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 32 | JSONL | 43 | 26.923 | 4,155 | 251 | 2,022,343 | 33 |
| 32 | Binary | 66 | 20.603 | 2,093 | 1,658 | 1,807,562 | 43 |
| 64 | JSONL | 18 | 26.499 | 4,156 | 169 | 2,302,248 | 36 |
| 64 | Binary | 32 | 27.138 | 3,948 | 326 | 1,962,626 | 40 |

At 105,000 arrivals/s the 125,000 queue slots cover about 1.19 seconds from empty. Every trial had a single flush longer than that. Fewer rotations cannot by themselves protect this queue against those stalls. The sequential runs do not isolate the cause of each delay or establish that segment size caused the change in losses.

### Live pending payload pressure

- [x] Separate current pending buffer capacity from historical peaks in archive help. Keep frame and payload limits unchanged.
- [x] Verify exact boundaries, rejection, failure and recovery, shutdown, stalled writes, terminal load, race coverage, mutation and repository checks.

The existing pending byte counter now lives in the progress snapshot under the same lock. The initial help test failed because only the frame count showed current usage. No changes to admission, drain, capacity or refresh cadence.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Help distinguishes 18,122 current bytes from a 64 MiB peak and omits pressure without an archive | Passed |
| Negative | Rejections, partial writes and capacity accounting for short slices | Passed |
| Integration, chaos | Block the writer with 201,168 frames, check current capacity, release, drain to zero and reopen every record in both formats | Passed |
| Stress | Exact byte and frame boundaries, isolated and clustered stalls | Passed |
| Load | One million synthetic frames on the HDD at 104,878/s, help p95 17.04 ms, return 17.16 ms, zero drops | Passed |
| Mutation | Seven selected changes killed, 1,267 skipped, 4 GiB scope with no swap and GOTMPDIR=/tmp | Passed |

The first mutation coverage setup hit the five-second TestSSH_CommandFailureIncludesRemoteStderr deadline. Five focused runs with TMPDIR=/var/tmp passed in 0.01–2.93 seconds. The cause remains unconfirmed. No deadlines changed.

### Binary control with the same 1 GiB history at two memory ceilings

- [x] Run make performance-soak-dedicated at 4e84cd2 on rotational ext4 sda4 with the default 4 GiB scope and then the same command with only MemoryMax changed to 16G via WORKSPACE_EXEC. Keep the buffered queue, no swap, 30 million high-entropy 1 KiB payloads, complete snapshots and private Linux loopback.
- [x] Compare device sectors and busy milliseconds from /sys/block/sda/stat before and after each command. Use 512 bytes per sector, decimal GB and wall seconds. Device counters include unrelated workloads and cannot isolate the archive writer.

The 4 GiB run received all frames but acknowledged only 23,620,298. The 125,128-frame peak consumed 133,386,448 payload bytes. All 6,379,702 drops came from full slots and the longest run was 388,619. Of 798 history reads, 339 failed. Snapshot p95 was unavailable because 439 of 1,428 were incomplete. The final 864,264 consecutive frames reopened, which alone would have missed the preceding losses.

At 16 GiB there were no drops, failures or pending writes. Peak backlog was 38,396 frames and 40,930,136 bytes. All 399 rewind queries succeeded. The 1,428 transitions in each direction measured 51.06 ms snapshot and 17.28 ms live p95, with 871,183 retained frames reopened. Device writes were 25.08 GB versus 33.09 GB at 4 GiB. These sequential trials do not establish a minimum memory requirement or prove lossless performance with a competing writer.

### Full-stream disk control at 5db58fd

- [x] Isolate cache and expiry effects in a temporary Linux build. Use the existing sustained six-million-frame high-entropy loopback source, 32 MiB binary segments, an 8 GiB cap, buffered queue, complete snapshots and no competing test writer.
- [x] Require exactly one copy of the first sampled payload at the last history check. Sync all segments and the directory after terminal shutdown and include that time in the original 60-second deadline. Verify the complete reopened payload sequence outside the timed interval.
- [x] Compare 4 and 16 GiB no-swap scopes. Retain the shipping rolling-history tests and their mandatory eviction checks unchanged.

The first experimental run inherited the rolling test's expectation that the first sample had expired. Discard it from the comparison. The corrected control required the first sample to remain and compared its full raw bytes. Both corrected trials received all six million frames with zero sampled kernel and device drops.

The 4 GiB run failed 96 of 158 disk reads and 116 of 285 snapshots. The first missing sequence was 2,389,533, followed by 2,536,580. All 1,421,691 archive drops were queue-full. The 16 GiB run acknowledged and reopened every record. Peak pending reached 13,857 frames, all 79 live queries completed, snapshot and return p95 were 65.64 and 16.34 ms. Both missed the sync-inclusive throughput target. The temporary fixture changes are excluded from the branch. See docs/performance.md for sizes, timings and scope.

### HDD writeback comparison

- [x] Verify six million independent payloads after sequential writes and sync at both memory ceilings.
- [x] Compare 512 MiB segments with default, inline and bounded background writeback through shutdown and reopen. See [HDD writeback trials](../../docs/performance.md#hdd-writeback-trials).
- [ ] Correlate queue overflow with writer stalls and competing disk traffic. Keep the existing policy because neither experimental variant reliably preserved live history and all six million frames.

### PCAPNG timing under instrumentation

- [x] Reproduce the 10-second whole-second indexing failure in all four byte-order and packet-block combinations with simultaneous race and atomic coverage instrumentation.
- [x] Run the entire suite separately under each instrument. Keep race detection mandatory for coverage and preserve concurrent tests, timing limits and coverage floors.

### Queue rejection timing

- [x] Sample the writer phase at each rejection in the 4 GiB full-stream control. See [queue timing results](../../docs/performance.md#where-the-archive-queue-filled).
- [x] Check preallocation separately. Reserving 512 MiB segments with Linux KEEP_SIZE still lost 94,134 frames. Leave allocation unchanged.
- [ ] Measure device activity during writeback stalls and distinguish waiting for acknowledged data from reading a cold segment. Preserve both disk reads and the live rewind deadline.

### Device and process I/O during writeback

- [x] Split live point lookup timing into snapshot preparation, commit lock wait within preparation and archive reads. Compare process reads with whole-device counters during slow requests. See [disk activity](../../docs/performance.md#disk-activity-during-slow-writeback).
- [x] Isolate full active-segment scans using a temporary private index. Retain production validation because both writeback policies still lost records and generation checks remain necessary.
- [ ] Measure sustained archive bytes per second with low read traffic and compare the on-disk record overhead with the available sequential bandwidth.

### Archive size and acknowledgment lag

- [x] Compare current and compact summaries with 32 and 128 MiB segments, then check the 512 MiB compact case. See [binary record overhead](../../docs/performance.md#binary-record-overhead).
- [x] Compare failed disk samples to the actual acknowledgment frontier in the zero-loss trial. All six misses preceded acknowledgment.
- [ ] Measure how the writer builds backlog before a miss. Keep the 75,000-frame sample stride and both disk reads unchanged.

### Queue-aware Linux writeback

- [x] Trace the acknowledgment backlog at writeback boundaries. A clustered stall crossed the 75,000-frame sample distance before the queue filled.
- [x] Verify the existing binary format with 129 MiB segments and at most one 8 MiB request per batch below 3,072 pending records. See [full and rolling HDD results](../../docs/performance.md#deferring-writeback-during-backlog).
- [x] Integrate the candidate behind an explicit Linux configuration with bounded retention, platform checks, fault recovery and mutation coverage. Preserve current defaults.
- [x] Repeat through-sync and rolling tests against the integrated implementation, including competing writes and the 4 GiB ceiling.

### Linux HDD opt-in

- [x] Reject incompatible live options. Keep read-only browsing independent of live setup.
- [x] Use 129 MiB rotation with the normal cap clamp, one 8 MiB writeback request below 3,072 pending frames, and a fresh offset per segment.
- [ ] Check unit boundaries, CLI and filesystem integration, positive round trips, negative settings, backlog stress, fault recovery, race detection, mutation and HDD load.


The experimental branch passed Linux CLI and filesystem checks, exact queue and range boundaries, rotation, cap pressure, injected failure and recovery, the six-million-frame rolling gate and a separate through-sync test. The Windows and macOS storage tests cross-compiled. Native execution remains open. The bounded mutation run killed 16 of 16 generated mutants. Repository and documentation checks passed with 97.6% coverage.

- [ ] Resolve the [sustained shared HDD failures](../../docs/performance.md#integrated-hdd-tests). Two 30-million-frame trials dropped 1,933,143 and 1,746,786 records. Keep the 400 competing syncs and all history gates.
- [ ] Verify unsupported-platform rejection natively on Windows and macOS.

### Sustained HDD control

- [x] Compare the same 30-million-frame workload without a competing test writer, preserving retention, memory, history and latency gates.

The [dedicated control](../../docs/performance.md#repeatability-on-a-rotational-hdd) passed once at 104,974 frames/s and lost 2,470,405 records on repeat. Keep qualification open. Neither preallocation, smaller segments nor compact summaries passed the shared gate.

- [ ] Correlate the first backlog increase with device traffic during capture separately from reopen, including process read counters. Verify both dedicated and shared workloads repeatedly.

### History miss diagnostics

- [x] Report the sampled sequence number, pending frames, cumulative drops and failed writes just before each failed disk snapshot. Preserve both passes and the existing acknowledgment counts.
- [x] Verify pre-loss and post-loss snapshots using deterministic progress samples and real loopback workloads.

The [history checkpoint results](../../docs/performance.md#interpreting-a-missed-history-sample) distinguish pre-snapshot queue counters from acknowledgment counts. The deterministic test checks all four reads across a simulated loss transition. Shared six-million and 30-million runs passed. Temporary instrumented runs with 399 checkpoints per workload still lost records. No scheduling change or repeatability claim.

### Explicit terminal and HDD results

- [x] Reproduce successful exits for absent offline subtests and HDD trials. Require exact named successes without changing workload commands or exit propagation.
- [x] Validate skipped, missing, unrelated, complete and late-failure outputs, then run the real workloads.

At fe54ed1 the six runners accepted skipped trials when Go exited successfully. A shared check now requires exact names, including the six browse and truncation cases across PCAP and both PCAPNG byte orders. The read-only terminal tests passed, including all four large homogeneous and mixed format trials under 4 GiB. The highest measured action p95 was 67.56 ms. Injected skips, missing results, similarly named successes and a late command failure were rejected. The mutation suite caught acceptance of skipped trials, missing trials and failed commands.

The HDD runners reported failures correctly. With 30 million frames and no competing test writer, the first disk pass for sequence 25,050,000 saw 25,045,216 acknowledged records. The repeat read found the frame. There were no drops, but one missed read fails the gate. The short and long shared tests lost 287,820 and 351,440 records respectively. Their first missed reads also preceded the first observed drops. Keep all gates in place.

### Disk reads during stalled HDD writeback

- [x] Exercise the real writer with an injected blocked range submission. Check that live rewind sees exactly the committed prefix, then validate recovery and the deferred snapshot across a group boundary.
- [x] Evaluate one background request per writer with a join at rotation and close. Preserve the existing acknowledgment contract if the experiment loses records.

The Linux store test blocked writeback after flushing an 8 MiB frame with the same timestamp as all previous records. At 255, 256 and 257 committed records the pending snapshot excluded the in-flight frame. It stayed unchanged after the writer recovered. A fresh query included the frame once. Three race-enabled repetitions passed. Removing the prefix length clamp leaked one pending record in every case. Removing boundary cleanup exposed a stale snapshot in every case. Both temporary mutations failed as expected.

A separate prototype allowed one outstanding range request while continuing to acknowledge writes, waiting before rotation and shutdown. The injected stall test passed and shutdown surfaced a delayed error. However, the 30-million-frame shared run dropped 1,971,834 frames, missed 122 of 798 disk reads and completed 292 of 400 competing syncs. Keep synchronous error reporting and the current writer.

### Reproducible full HDD archive

- [x] Add an independent six-million-frame, 8 GiB retention trial with the existing buffered binary profile and all live disk queries. Preserve the rolling eviction gate.
- [x] Include file and directory sync before the timing stop. Verify the first sample and complete reopened sequence after timing.
- [x] Test partial histories, sync failures and recovery, exact runner evidence, race, mutation and the actual load.

The [full archive target](../../docs/performance.md#full-archive-on-a-linux-hdd) checks all records and includes final sync. The unit and filesystem tests rejected a valid suffix, a gap, first-sample alteration and missing or duplicate first samples. Faults on the first segment, last segment and directory propagated without skipping later barriers. The next run recovered. Five injected changes were caught under the 4 GiB mutation limit.

- [x] Bring the full run below 60 seconds while preserving the existing 100 ms interaction limit. Two [digest-verified trials](../../docs/performance.md#what-full-replay-checks) at 2ed4c31 passed in 58.76 and 58.30 seconds with snapshot and live p95 below 50 ms. All three earlier runs reopened all six million frames but missed throughput. The final runner took 60.62 seconds including 2.72 seconds of sync. Keep shared and dedicated rolling qualification separate.

### Bound unsubmitted ranges during HDD backlog

- [x] Compare unsubmitted ranges with dirty memory and final sync. Avoid sending the entire remainder at rotation.
- [x] In the experimental HDD mode only, permit one 8 MiB request below 24,000 pending records when at least 32 MiB remains unsubmitted. Keep the regular threshold otherwise.
- [x] Verify exact thresholds, offset subtraction, error handling, retention, race and mutation. Repeat shared rolling and full sync trials.

Three boundary tests failed before the change. The HDD tests then passed three race-enabled runs and all 11 generated mutants were killed within the bounded scope. The integrated [full trial](../../docs/performance.md#limiting-deferred-hdd-writeback) passed including final sync.

- [ ] Resolve the integrated shared run's 265,021 queue losses. Its first missed sample needed 19,950,001 acknowledged frames but saw 19,940,791. Preserve both disk passes and the retention checks.

- [x] Compare [shared HDD writer timing](../../docs/performance.md#shared-hdd-writer-timing) in two runs of the same temporary build and an unmodified control. All three trials passed. The probes measured the largest cumulative delay in writeback submission.
- [ ] Capture phase timings during a failing interval. Compare the backlog before each submission with the 75,000-frame history sample spacing and 125,000-frame queue. Keep the earlier loss unresolved until the failing conditions are reproduced.

- [x] [Increase competing writes](../../docs/performance.md#competing-write-size-on-a-shared-hdd) through the first deadline failure. At 44 MiB all measured eviction stalls came from synchronous closes. Allowing background closes with 64 MiB segments removed those stalls but missed the deadline again. Keep the current limits and distinguish incomplete competing work from lost capture frames.

### Full five-minute HDD replay

- [x] Run the existing full sync and payload checks for 30 million frames with a 40 GiB cap and a separate named pass requirement. Keep the five-minute capture gate and use a separate process budget for sequential replay.
- [x] Verify runner failures, workload selection, existing sync fault recovery, race, mutations and physical HDD results.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Match build duration and queue mode to the retention cap | Passed |
| Integration | Private loopback, terminal, rotational ext4 drive and final sync | Passed |
| Positive | Reopen every payload in both the six-million and 30-million runs | Passed |
| Negative | Missing pass evidence, wrong workload and disabled buffering | Passed |
| Stress | 273 segments, 36.8 GB of archived data under 4 GiB without swap | Passed |
| Chaos | Existing segment and directory sync failure and recovery cases | Passed |
| Load | [Full soak](../../docs/performance.md#full-five-minute-hdd-replay) at 104,666 frames/s and 65.71 ms snapshot p95, short control at 103,096 frames/s and 49.42 ms | Passed |
| Mutation | Three explicit mutations for the short workload, queue and retention cap caught under the memory limit. Gremlins selected no production changes | Passed |

- [ ] Establish repeatability with the full archive on a shared HDD. The passing five-minute trial had no competing test writer.

### Shared full archive

- [x] Combine full sync and replay with 400 competing 16 MiB writes and barriers. Require independent size and completion checks.
- [x] Exercise short and excessive files, named pass evidence, sync fault recovery, mutation, race and the shared load.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Exact byte count beyond 32-bit range | Passed |
| Integration | Private loopback and two filesets on the same ext4 HDD, 400 competing syncs and exact size | Passed |
| Positive | Exact named evidence and successful competing worker | Passed |
| Negative | Wrong size, missing trial and failed process | Passed |
| Stress | Simultaneous full retention and competing synced writes under 4 GiB | Failed, queue overflow |
| Chaos | Failed write, failed sync and subsequent recovery | Passed |
| Load | [Shared full replay](../../docs/performance.md#full-replay-on-a-shared-hdd) | Failed, 190 missed reads on current writer and 12 with temporary larger requests |
| Mutation | Both explicit size-check mutations caught under 4 GiB. No production changes selected by Gremlins | Passed |

- [ ] Reduce clustered stalls without relaxing either history pass. Verify every payload and repeat on the shared drive before qualifying the writer.

### Long shared-drive stalls

- [x] Replay the two observed rejection runs from the 16 MiB single-threshold trial with a full in-flight batch. Check previews, loss boundaries and recovery in both queue profiles.
- [x] Record how the first rejected sequence relates to the stalled writer and compare with full replay. Keep both history reads and the original performance gates.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Ordered queue recovery and payload release with both profiles | Passed |
| Negative | Exact missing sequence boundaries and preview inside a gap | Passed |
| Stress, chaos | Hold a full batch through each measured burst and release under the race detector | Passed |
| Integration, load | [Shared HDD queue exhaustion](../../docs/performance.md#shared-hdd-queue-exhaustion) with the temporary single threshold | Failed, 124,608 drops and 352 of 400 competing syncs |
| Mutation | A temporary overlay truncated the maximum loss run at 100,000. The new flush case detected the incorrect count | Passed |

Keep the existing writer. The queue threshold alone cannot protect against the measured flush interval.

### Full replay record integrity

- [x] Reject validly encoded records with altered headers or metadata even when the ordered UDP payloads match.
- [x] Compare streaming live and reopened digests alongside sequence and payload checks. Exercise race, negative, fault recovery, bounded mutation and HDD replay.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Compare independently encoded packet records in order | Passed |
| Integration | Reopen binary records and compare with live fixture fields | Passed |
| Positive | Match six million complete records on a 12 GiB tmpfs control | Passed |
| Negative | Reject header, link type, interface, summary, source port and timestamp changes | Passed |
| Stress | Full HDD replay, 4 GiB no swap | Failed, 1,177,669 queue drops |
| Chaos | Inject a comparison failure, preserve the sequence and cause, then recover | Passed |
| Load | 104,814 frames/s on tmpfs, 75,572 acknowledged/s on the HDD | Failed HDD requirement |
| Mutation | Three explicit faults caught under the bounded runner. Gremlins selected no production changes | Passed |

- [x] Pass [full replay](../../docs/performance.md#what-full-replay-checks) on rotational storage with matching live and reopened digests, including the shared workload. See the dedicated trials at 2ed4c31 and a589d70 and the shared soak at 9f5f9f7.

### Full archive retention scans

- [x] Measure 273-file retention scans and active point lookups with the 129 MiB segment workload.
- [x] Bound writer-owned scratch space while retaining freshly inspected sizes and independent reader snapshots. Verify race, mutation, retention failures, throughput and replay.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Verify scratch reuse at 34, 273 and 512 entries | Passed |
| Integration | Real ext4 scans, refreshed sizes after external changes and independent snapshots | Passed |
| Positive | Verify 30 million payloads and the live record digest after sync | Passed |
| Negative | Scan 513 files without retaining the oversized list | Passed |
| Stress | 273 segments under 4 GiB without swap, zero drops and 99,293 peak pending frames | Passed |
| Chaos | Existing listing fault, directory replacement and retention metadata race cases | Passed |
| Load | [Shared full replay](../../docs/performance.md#retention-scans-in-a-full-archive) | Failed, 99,753 frames/s, 6 missed history reads and 345 of 400 competing syncs |
| Mutation | Discarded scratch fault caught. Both selected Gremlins changes killed and 1,311 skipped | Passed |

- [x] Address active segment lookup cost without depending on mutable offset groups or skipping validation of modified files.

### Binary timestamp reuse

- [x] Measure point queries on a large unsealed file. Preserve per-record CRC and field validation and keep the cache local to one scan.
- [x] Compare fractions, malformed input, clock jumps and zone changes with time.Time.UnmarshalText. Run integrity, mutation, race, benchmark and HDD load checks.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Cache publication, unsupported offsets, UTC and signed zones | Passed |
| Integration | Binary history, rotation, exact timestamps and live digest on the HDD | Passed |
| Positive | Fractions of one through nine digits, extra precision and changing seconds | Passed |
| Negative | Malformed fractions, invalid dates and unexpected offsets, 1,048,365 differential fuzz inputs | Passed |
| Stress | Full replay and record identity for 30 million frames under 4 GiB | Passed |
| Chaos | Existing binary recovery and damaged histories, plus malformed timestamps followed by valid ones | Passed |
| Load | [Active binary history lookups](../../docs/performance.md#active-binary-history-lookups) | Failed shared gate, seven early disk reads, 366 competing syncs and 98,209 frames/s |
| Mutation | All 19 selected changes killed under the bounded runner, 1,312 skipped | Passed |

- [ ] Reduce the writer backlog before history milestones. Keep both disk reads and the live digest comparison.

### Descriptor-relative Linux size checks

- [x] Profile current allocation sources and compare a temporary Linux adapter on 32, 273 and 1,024 files. See [directory scan measurements](../../docs/performance.md#linux-directory-scan-experiment).
- [x] Run retention and archive race tests and the shared full replay. The prototype reduced allocations but failed load and integrity checks. Keep the current implementation.
- [x] The approved store boundary permits the existing x/sys dependency only in the Linux directory adapter and Windows segment lock. Verify [the new placement and basename checks](#refresh-linux-retention-sizes-through-an-open-directory).

### Full HDD control with live record verification

- [x] Run `make performance-soak-hdd-full` at 9e589be on rotational ext4 under 4 GiB without swap. [Full replay results](../../docs/performance.md) verify 30 million records at 104,142 frames/s through shutdown with both views below 66 ms p95.
- [ ] Meet the same throughput with all 400 competing syncs and 798 history reads. The control has no competing test writer.

### Shared repeat on the full control build

- [x] Run `make performance-soak-hdd-shared-full` at 5077a7f. [Shared replay](../../docs/performance.md#full-replay-on-a-shared-hdd) failed throughput, integrity, history and snapshot gates despite all 400 competing syncs completing.
- [x] Measure writer stalls across the middle of capture. Query 180 pass 0 through query 326 pass 1 advanced from 13,485,209 to 22,396,057 acknowledgements in 104.286 seconds. Distinguish sustained device contention from rotation and writeback stalls before changing queue limits.

### Leave queue space for a slow range request

- [x] Reproduce admission at 12,000 and 19,812 pending frames and check 11,999 still submits.
- [x] Validate the lower catch-up threshold with HDD race and recovery tests, bounded mutation, full shared replay and local checks.

[Shared HDD measurements](../../docs/performance.md#shared-hdd-writeback-threshold) show why a 558 ms request can delay a history sample. The lower threshold reserves about 600 ms at the trial rate.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Exact offset and length at 11,999 pending, three race runs | Passed |
| Negative | Four new cases failed before the fix, including 12,000 and the observed 19,812 pending | Passed after change |
| Integration, chaos | Filesystem rotation, failed request recovery and stalled snapshot | Passed |
| Stress, load | 4 GiB without swap, 30 million verified frames, 400 competing syncs, 798 reads | Passed with and without timing overlay |
| Mutation | Bounded Gremlins selected no constant changes and skipped 1,331. Separate overlays changed the limit to 11,999, 12,001 and 24,000 | All three caught by TestHDDRequests |

- [x] Check repeatability and rolling retention separately. At 9f5f9f7 both [shared HDD runs](../../docs/performance.md#shared-hdd-writeback-threshold) passed. Rolling retention verified the final 780,837 records at 104,977 frames/s. Full retention verified all 30 million at 100,249 frames/s. Only 744 ms remained through shutdown.

### Offline clock regression on rotational storage

- [x] Exercise both three-million-frame file formats in separate 4 GiB scopes with the original digest and response checks.
- [x] Verify that each input actually selects file-order seeking. Compare the uncommitted parallel candidate separately.
- [x] Reuse complete block timestamp extrema to skip ranges strictly short of the target. Test exact ties, sparse filters, fallback across missing timestamps and both directions.

At b6280ac the new Linux benchmark failed on a PCAPNG reverse seek at 100.77 ms p95. The parallel scan evaluated in a temporary overlay reached 34.12 ms. The [block-based seek](../../docs/performance.md#offline-response) reached 1.22 ms and reuses the existing index. The overlay remains separate. RAM-backed fixtures exhausted the 4 GiB scope in preliminary trials, so the target uses the workspace drive for captures and leaves compilation outside that directory.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Completed block boundaries, exact ten-second matches in both directions, sparse selections | Passed |
| Negative | Untimed origin, partial clocks, excluded offsets and missing range summaries | Passed |
| Integration, chaos | Export and reopen synthetic PCAP and PCAPNG, index rollover recovery after truncation | Passed, focused race tests repeated three times |
| Stress, load | Three million records per format under 4 GiB, filters, flow selection, dashboard and source digest | Passed, worst seek p95 1.61 ms |
| Mutation | Bounded Gremlins and removal of the clock reset in both formats | 11 of 11 selected killed, 1,331 skipped, both ordered controls rejected |

### Mixed timed and untimed offline blocks

- [x] Measure both directions on three million PCAPNG frames with untimed packets in every block.
- [x] Check selected timed fallbacks, sparse matches, exact hits and source identity when skipping mixed blocks.

At c339845 alternating untimed interior frames required individual scans in every completed block. The [mixed timestamp trial](../../docs/performance.md#offline-response) measured 68.55 ms forward and 70.82 ms reverse. Reusing bounds without validating the fallback failed three sparse selection cases. Resolve the fallback only when no target qualifies, scanning toward the origin from the last candidate.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Block extrema with partially missing timestamps and exact ten-second matches | Passed |
| Negative | Untimed block edge, entirely untimed selected destinations and invalid trial evidence | Passed |
| Integration, chaos | Read-only PCAPNG export and reopen, index rollover after truncation | Passed in three race-enabled repetitions |
| Stress, load | Three separate three-million-frame workloads under 4 GiB, including alternating interior gaps | Passed, mixed forward and reverse p95 0.77 and 1.03 ms |
| Mutation | Preserve lost-fallback mutation at renamed assignment and add an untimed edge substitution | Both caught. Six selected Gremlins changes killed, 1,340 skipped |

### Offline gaps with no timestamps

- [x] Measure opposite-end seeks across 2,999,998 untimed PCAPNG records under 4 GiB.
- [x] Verify movement from untimed origins, sparse filters and fallback when no later timestamp qualifies.

At 04f1cbb the completed block without timestamps was indistinguishable from an unaggregated tail by the availability flag. Expose the completed range and flag untimed blocks explicitly. A seek crosses the range without changing the fallback position.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Block classification, exact target across a gap and untimed origins in both directions | Passed |
| Negative | Sparse selection without a timed destination and missing named workload | Passed |
| Integration, chaos | PCAPNG round trip, source digest and recovery after truncated index rollover | Passed, three focused race-enabled runs |
| Stress, load | Four [three-million-frame trials](../../docs/performance.md#offline-response) under 4 GiB on rotational ext4 | Passed, gap p95 1.32 ms forward and 1.72 ms reverse |
| Mutation | Bounded Gremlins and explicit mutation suites | Eight selected changes caught, 1,338 skipped |

### Read-only terminal seeks across irregular clocks

- [x] Require a named PCAP clock reset trial and PCAPNG untimed gap trial on private read-only mounts.
- [x] Measure the real browser through terminal repaint, including a full-range seek after a filter, under 4 GiB.

The model timing at 5c0ae5c excluded terminal output. The new [read-only terminal trials](../../docs/performance.md#read-only-terminal-response) measure through the final cursor command, including navigation after filter application. Startup and indexing remain separate.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Exact named passes, independent six-frame timestamps and navigation to both endpoints | Passed |
| Integration | Compiled browser, private read-only mounts, real terminal key decoding and repaint | Passed |
| Negative, chaos | Missing results, command failure, truncated PCAP and both PCAPNG byte orders | Passed |
| Stress, load | Six three-million-frame captures under 4 GiB, 20 samples per action, digest and directory checks | Passed, irregular seeks at most 17.21 ms p95, worst filter 82.85 ms rounded up |
| Mutation | Remove the clock regression and replace missing timestamps with the initial time | Both rejected before load. Bounded Gremlins selected no production Go changes and skipped 1,346 |

### Full retention after the catch-up change

- [x] Run `make performance-soak-hdd-full` at a589d70 on rotational ext4 under 4 GiB without swap. [Full replay results](../../docs/performance.md) confirm 104,400 frames/s through shutdown, zero loss, all 30 million records verified and both views below 100 ms p95.
- [ ] Confirm sustained performance on a physical NIC with an independent sender.

### Offline HDD detail result checks

- [x] Reproduce a successful exit with a skipped detail case. Require named PCAP and PCAPNG results and preserve command errors.
- [x] Check positive and negative runner cases, inject command failure, exercise both three-million-record fixtures and verify mutations and repository checks.

At 41ec941 a skipped PCAPNG result and a similarly named pass returned success. The regression failed before the Makefile started requiring exact results.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive, negative | Require each exact result and reject skipped cases with similar names | Passed three race-enabled runs |
| Chaos | Inject nonzero command status alongside successful output | Passed |
| Integration, stress, load | Three million frames per format on rotational storage under 4 GiB without swap, 20 detail renders each | Passed with PCAPNG p95 16.60 ms and PCAP p95 12.25 ms |
| Mutation | Remove each format separately in isolated Makefiles | Both caught. Bounded Gremlins selected no production Go mutants and skipped 1,346 |

### Live loopback result checks

- [x] Reproduce skipped live capture trials returning success. Require exact passes for each live private loopback recipe, including both formats and fixed and high-entropy trials.
- [x] Verify positive results, skips, command failures, real private loopback load, runner mutations and repository checks.

At 6e71a1e all 21 affected targets accepted a skipped trial alongside a similarly named pass. The 12 recipes now use the shared named-result checker. The 30-million-frame variants were exercised with simulated command output only in this change.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive, negative | Exact names, each missing trial and similarly named output across 21 targets | Passed three workspace runs with race detection |
| Chaos | Failed command after successful output | Rejected |
| Integration | Private Linux libpcap counters, one million frames each for loopback and history | Passed at 104,178 and 104,378 frames/s |
| Stress, load | Six million frames each for history, JSONL detail and binary detail | Passed at 104,891, 104,890 and 104,864 frames/s with zero drops, failures or pending frames. Worst p95 below 16.40 ms |
| Mutation | Change dedicated duration, workload selector or required result separately | All caught. Bounded Gremlins selected no production Go mutants and skipped 1,346 |

### Shared HDD verification with explicit trial results

- [x] At d73dcc0 run both archive formats with default help and live views and with completed snapshots using default and buffered queues. All six [shared trials](../../docs/performance.md) passed on rotational ext4 without an imposed memory limit. Each verified its retained suffix after six million inputs, 80 competing syncs and 79 rewinds. Snapshot p95 peaked at 82.85 ms. Full replay and physical NIC qualification remain separate.

### Read-only files in native offline response trials

- [x] Demonstrate that the existing fixtures permit writing. Set read-only permissions before indexing, verify file identity, mode and modification time after closing, and retain byte and directory checks.
- [x] Exercise negative controls, both formats at full size, native test cross-compilation and repository checks.

At fbe6ff5 the new permission assertion failed on classic PCAP with mode 0600. All ten Linux trials now pass with the fixture protected before indexing.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, negative | Request read-write access to a protected fixture as an unprivileged Linux user | Permission denied |
| Integration, positive | Classic PCAP and PCAPNG, normal and dense timestamps, clock regression, partial and missing timestamps | Passed including digest and directory checks |
| Stress, load | Four three-million-frame response trials under 4 GiB without swap and two separate HDD detail trials | Worst normal or dense model p95 41.64 ms rounded up. HDD detail below 21.65 ms |
| Chaos, mutation | Inject mode change, modified time and identical replacement independently via Go overlays | All three caught. Bounded Gremlins selected no production Go mutants and skipped 1,346 |
| Platform | Windows amd64 performance test cross-build passed | Native Windows and macOS execution awaits CI |

### Native clock and missing-time response coverage

- [x] Demonstrate missing irregular timestamp trials in the native runner. Run four exact subtest selectors in separate processes alongside the existing four cases.
- [x] Test exact names, missing and skipped output, subsequent execution after failure, real fixture latency, mutations and cross-compilation. Preserve the separate Linux 4 GiB target.

At 9bb1be2 the expanded runner test observed only four chronological commands. The shared script now anchors each component of a Go subtest selector so PCAP runs separately from PCAPNG.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive, negative | Exact eight commands and missing, skipped or unrelated results | Three race-enabled runs passed |
| Integration | Linux shared runner and both TCP retention subtests | Passed including the two frame generator checks |
| Stress, load | Eight three-million-frame fixtures under 4 GiB without swap | Passed with slowest model p95 38.46 ms. Two million TCP retention inputs had zero drops |
| Chaos | Late command failure, preserving subsequent trials | Passed |
| Mutation | Remove each new selector separately and remove internal anchors | All five detected in isolated scripts. Bounded Gremlins selected no production Go mutants and skipped 1,346 |
| Platform | ShellCheck and Windows amd64 performance test compilation passed | Windows and macOS execution pending publication and native runners |

### Candidate review at e4cd53a

- [x] Compare e4cd53a to cc189b0. File-order seek bounds and sparse fallback (offline.go), PCAPNG interface and clock preservation (pcapng.go) passed static review. Writer shutdown review found a signal exit bypassing queue drain in main.go. Clean streak reset.
- [x] Reproduce SIGTERM and SIGINT message exits, drain once, verify source errors, archive readback, load, negative cases and bounded mutation.
- [x] Diagnose TestRewindRefreshLoad at 119.98 ms p95 on trial four after three passes with 32 workers. Keep the 100 ms limit and require ten fresh full passes.

### Signal drain validation

Bubble Tea handles quit and interrupt messages before calling Update. At e4cd53a both paths returned without closing the source. The final model now drains even on those exits, preserving the terminal error and source shutdown errors. A completed keyboard drain remains idempotent.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Keyboard quit and repeated shutdown | Passed |
| Negative | Interrupt and failed source close | Passed |
| Integration | Private Linux PTY with SIGTERM and SIGINT using a temporary test overlay | Each closed once and reopened 512 records |
| Stress, load | 2,048 ordered records per exit, existing five-ring shutdown load | Passed |
| Chaos | Existing archive failure and recovery suite | Passed |
| Mutation | Skip signal drain, discard interrupt or repeat keyboard drain | Three overlays caught. Gremlins selected no production mutants and skipped 1,346 |
| Environment | First mutation coverage run missed two SSH retry deadlines under heavy disk pressure | Bounded run passed with compiler output on tmpfs and fixtures on rotational storage. Disk sensitivity remains under investigation |

### Rewind table allocation

- [x] Reproduce the 50,000-entry table allocation and preserve the complete visible count, selection, filter and export across page boundaries.
- [x] Bound the table window, measure allocations, run concurrent suites, fault and mutation checks without changing timing gates.

The table allocated a slice sized for the whole selection at every move. A 2,048-record regression failed before the change. The window keeps at least 256 rows when available and grows to six screens on tall terminals. End passes the exclusive upper bound to the clamping cursor. The 400-move profile went from 410.6 MiB to 105.2 MiB total allocations. The slowest focused run among four measured 0.913 ms p95.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Page moves, resize, first and last rows, both recentering boundaries | Passed |
| Negative, integration | Exclude half the packets and reopen the full filtered export after scrolling past the first page | Passed all 1,024 payload checks |
| Stress, chaos | Block writer with 125,001 pending packets | Passed at 4.53 ms p95 |
| Concurrency | Ten uncached make test runs at 32 workers | All ten passed across eight packages, focused race tests passed three times |
| Mutation | Bounded Gremlins against 4f0ac95 | Killed all 35 selected, 1,341 skipped |
| Load | Six million frames per format with 80 competing syncs | Binary passed at 101,318 frames/s and 49.29 ms snapshot p95. JSONL failed at 99,901 frames/s, 186.81 ms snapshot p95, four missed history reads and 74 syncs. Both retained every input through the queue |
| Load | Shared HDD writeback under 4 GiB | Failed with 6,598 queue drops, two incomplete snapshots, one missed history read and 63 syncs. Competing sync calls took 52.03 s |
| Load | Full HDD retention under 4 GiB without a competing test writer | Failed at 87,617 frames/s and two missed reads. Final sync took 10.84 s. Snapshot p95 67.52 ms. All six million records verified after reopen |

- [ ] Diagnose rotational disk stalls and late history visibility. Requalify throughput, history, competing syncs and snapshot latency together before claiming lossless HDD performance.

### Full retention stall diagnosis at 9c31c1c

- [x] Measure append, flush, range submission, remaining bytes at rotation, sync and replay using temporary overlays. [Four full-retention trials](../../docs/performance.md#full-retention-under-writeback-stalls) showed stalls in both submission and file flush. Reject the early segment sync and single outstanding range variants. The larger capture buffer still lost records downstream.
- [x] Measure disk service during the longest flush at `0da1c01`. The disk delivered 17.25 MB/s over 371 ms. Pending data reached 520 MB at close and the run missed the deadline by 2.01 seconds.
- [x] Reject 16 MiB and 4 MiB requests at a fixed 32 MiB catch-up threshold. Both lost records. The 8 MiB control preserved all six million but took 67.44 seconds.
- [x] Test binary timestamps with exact summary reconstruction. Both rotating runs verified six million records at 1,125 bytes each, but only one met the deadline. A single segment lost 797,940 frames. Keep the existing format.
- [x] Verify lossless capture, both history reads per sample and the final barrier with the [committed writer](#committed-hdd-writer-at-40e3003). A larger queue alone cannot meet the 75,000-frame history cadence.

### Offline detail index boundaries

- [x] Reproduced a panic at index -1 on PCAP and PCAPNG. Return `os.ErrInvalid` before file access for every index outside the indexed range.
- [x] Check valid reads after rejection, truncation recovery, read-only terminal interaction, high-volume detail latency and bounded mutation.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Empty index without a backing file | Passed |
| Integration | Compiled terminal on read-only PCAP and both PCAPNG byte orders | Passed |
| Positive | First and last payloads after rejected requests | Passed |
| Negative | Negative index, one past the end and a nonexistent block | Passed |
| Stress | Three million indexed frames per format | Passed |
| Chaos | Truncate during use, reject export, restore and reopen | Passed |
| Load | HDD detail p95 from Enter through model view generation after cache advice | Corrected HDD run passed, 42.97 ms PCAP and 60.53 ms PCAPNG |
| Mutation | Bounded Gremlins on the index guard | Passed, 5 killed and 1,376 skipped |

- [x] Profile concurrent rewind latency and reduce repeated row formatting. With 32 workers and uncached tests, suites 1–9 passed all eight packages. Suite 10 failed TestRewindRefreshLoad at 106.12 ms p95. A focused CPU profile measured 0.98 ms and a concurrent UI trace measured 20.36 ms. Neither explains the full-suite miss. Preserve the 100 ms threshold and require ten consecutive passes after correction.

### Rewind row rendering

- [x] Compare fixed snapshot and live output at narrow, wide and resized widths, including clipped IPv6, selection and return to live capture.
- [x] Cache the five formatted fields as a single table cell per prepared snapshot row. Keep the live and offline paths unchanged.
- [x] Verify cursor latency, regression suites, chaos recovery and bounded mutation.

The concurrent trace showed preemption and GC mark assists during slow cursor moves. It did not reproduce the original 106.12 ms sample. Bubbles formatted five cells per prepared row on every move. Cache padded printable ASCII cells as one line and delegate wide glyphs and clipping to Bubbles. The direct go-runewidth prototype violated the UI dependency boundary and was discarded. A Bubbles-only prototype allocated a table on each new row and missed the concurrent limit at 128.12 ms on suite five. The integrated navigation benchmark compared the same harness against `4303979` and the changed model. Moving forward into new rows reduced time from 543 to 210 µs, allocated bytes from 117,443 to 75,534 and allocations from 3,183 to 620 per move.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Compare live and snapshot output at 82, 120 and 160 columns | Passed |
| Integration | Scheduled terminal rewind to 50,000 archived packets under capture | Failed once at 516.20 ms p95, passed twice at 83.62 and 84.55 ms |
| Positive | Resize, cursor selection and return to live columns | Passed |
| Negative | Clipped IPv6 and overlong length, stale archive messages | Passed |
| Stress | Ten uncached full suites with 32 workers and eight packages each | Passed 1–10 |
| Chaos | Damaged binary rewind, export rejection and recovery | Passed under race detector |
| Load | Navigation during capture ticks and full-queue preview | Passed at 5.65 ms under race and 2.41 ms preview p95 |
| Mutation | Bounded Gremlins on model changes | Passed, 11 killed and 1,380 skipped |

- [x] Profile the remaining terminal open latency separately from moving within a loaded snapshot. Three baseline runs at `4303979` also varied (82.61, 151.74 and 66.76 ms). Both versions missed the 100 ms limit once in three runs.

### Indexed binary rewind

- [x] Verify bounded reads of binary groups, tied timestamps, damaged checksums, malformed headers, truncated data and restoration.
- [x] Share the eight-way indexed decoder with JSONL, preserving the serial corruption boundary and surfacing storage errors.
- [x] Compare scheduled terminal responses under capture and run race, mutation and concurrent gates.

At `0d1f641`, three temporary timing runs measured rewind p95 of 67.00, 200.61 and 167.10 ms. The 200.61 ms response included 186.84 ms in the pipeline query and 0.48 ms applying the result. Process physical read bytes did not increase during that query. Parallelize binary windows with at least 8,192 reserved records, keeping small requests serial to avoid eight sets of buffers. Split only on indexed group boundaries. A corruption report requires sequential decoding of the frozen range because a damaged length may invalidate later boundaries.

Three isolated runs of the same 25,000-frame binary segment with 1 KiB raw frames measured median serial and parallel times of 25.34 and 7.94 ms. Parallel allocation rose from 32.66 to 38.73 MB per query including the ordered merge. Run `make benchmark-history` to compare both paths.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Thresholds, uneven groups, tied timestamps and bounded reads | Passed |
| Integration | Three scheduled PTY trials with 50,000 archived rows | Failed one of three, p95 99.56, 66.88 and 117.38 ms |
| Positive | Preserve exact order after restoration and across worker boundaries | Passed |
| Negative | Storage errors and damaged snapshot with valid records outside both ends | Passed |
| Stress | 32 workers, eight packages per uncached suite | Passed 1–10 |
| Chaos | Checksum, broken header, truncation and recovery under race detector | Passed |
| Load | Three million total TCP frames during terminal trials | Throughput passed at 104,624–104,870 frames/s without loss. Latency incomplete |
| Mutation | Bounded changed-code run | Passed, 19 killed and 1,375 skipped |

- [x] Reduce the memory cost of merging worker results and remeasure the terminal deadline under capture.

### Rewind result allocation

Each worker receives a capacity-limited slice of one result allocation. If every part returns its reserved count, the reader can return that allocation directly. Any count mismatch requires joining the actual results, even when the total count matches. This preserves file order across partial groups and prevents an extra match from overwriting the next worker's packet.

Across three runs of the same 25,000-frame benchmark, parallel allocation fell from 38.73 MB at `a1d049b` to 33.93 MB per query. Median query time rose from 7.94 to 9.89 ms across these runs. The concurrent terminal trials below measure scheduled input through output and include archive lookup.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Contiguous worker slots with independent capacity limits | Passed |
| Integration | Three RAM-backed Linux PTY runs opening 50,000 rows during TCP capture | Passed, rewind p95 33.74, 33.57 and 66.77 ms |
| Positive | Exact binary and JSONL results in capture order | Passed |
| Negative | Every group or alternating groups cross the time boundary | Passed |
| Stress | Ten consecutive uncached suites with 32 workers, eight packages each | Passed 1–10 |
| Chaos | Binary and JSONL damage, truncated ranges and restoration under race detector | Passed |
| Load | One million frames per RAM-backed PTY trial | Passed at 104,746–104,850 frames/s without loss |
| Mutation | Bounded Gremlins on the merge changes | Passed, three killed and 1,394 skipped |

### Workspace fixture correction

- [x] Reproduce the Go 1.27 test process preferring inherited `GOTMPDIR=/tmp` over workspace `TMPDIR`. The killed trial had 4,152,745,984 bytes of shared memory, zero dirty file bytes and 131,158,016 anonymous bytes in the 4 GiB scope. Its synthetic files were removed.
- [x] Clear the override only in the workspace launcher. Verify real child process placement and repeat the disk trials. Prior trials with `GOTMPDIR=/tmp` are RAM results and cannot establish HDD acceptance.
- [x] Resolve the remaining rewind deadline miss and queue overflow on full retention. Preserve the original loss, history and latency assertions.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Inspect expanded target commands for both fixture variables | Passed |
| Integration | Run the actual test binary with a conflicting compiler temporary directory | Passed |
| Positive | Three million frames per offline format on rotational ext4 | Passed, detail p95 42.97 ms PCAP and 60.53 ms PCAPNG |
| Negative | Inherited scratch path and missing launcher override | Passed |
| Stress | Ten fresh 32-worker uncached suites | Passed 1–10 |
| Chaos | Conflicting process environment | Passed in child probe. No external service added |
| Load | HDD PTY rewind and full capture through sync | Failed. Rewind p95 100.25, 49.59 and 50.05 ms with zero drops. Six million frames received, 393,959 queue drops, 19 missed reads and 21 incomplete snapshots at 87,858 acknowledged/s |
| Mutation | Remove the environment reset in a private Makefile | Passed, fixture check rejected the change |

### Rotating disk controls

- [x] Compare buffered and direct writes on ext4 under 4 GiB. All 878 blocks matched on reread in each [control](../../docs/performance.md#rotating-sequential-writes-and-ordered-writeback). Neither direct trial sustained the offered rate, and one buffered write took 14.355 seconds.
- [x] Reject cross-rotation range scheduling with a single worker and 30 queued operations. Both temporary builds saturated the worker queue and failed live history and replay.
- [x] Measure when archive queue growth starts relative to disk reads, dirty pages and kernel writeback on the verified workspace drive before choosing the next writer change.

### Interrupted terminal trials

- [x] Reproduce an abandoned Linux PTY trial leaving its source open when a response fails.
- [x] Join the cancelled terminal and drain the final model before archive teardown, preserving normal keyboard shutdown.
- [x] Verify early cancellation and normal shutdown under race, full-suite concurrency and bounded mutation.

The [verified queue trace](../../docs/performance.md#queue-growth-during-hdd-capture) showed 417 MB of additional dirty and writeback bytes from seconds 37 to 47 with no device reads. Reserving 129 MiB and increasing the socket buffer to 32 MiB passed six million frames, then dropped 2,259,713 in the 30-million-frame soak. Keep production settings unchanged.

The interrupted soak bypassed normal terminal completion. After the initial live view, cleanup now waits for the program result and drains an unclaimed final model before the archive closes. A failure during initial startup precedes the scheduled producer and is outside this change.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Drain result and deadline propagation | Passed |
| Integration | Linux PTY cancellation with a real binary archive | Passed under race detector |
| Positive | Normal keyboard quit during one million frames | Passed, 104,856/s and rewind p95 84.92 ms |
| Negative | Abandon the trial before quit while idle or receiving | Passed |
| Stress | Full 16-slot fixture source, ten concurrent suites | Passed 1–10 with eight packages and 32 workers |
| Chaos | Source outage and recovery followed by quit | Passed |
| Load | All one million scheduled frames acknowledged | Passed with zero loss |
| Mutation | Remove the final drain in a temporary overlay | All three cases failed as expected. Bounded Gremlins selected no production mutations, 1,397 skipped |

- [ ] Establish repeatable lossless full-retention throughput during multi-second reductions in HDD service.

### Resumed Linux checks at 92805a7

- [x] Repeat the production HDD trial on rotational ext4 under 4 GiB with no swap. All six million frames reopened with zero drops. Snapshot and live p95 were 33.31 and 16.42 ms. Input and interaction took 57.26 seconds, shutdown took 7.97 seconds including 7.25 seconds of sync. Throughput failed at 91,982 frames/s.
- [x] Reproduce the abandoned terminal failure on suite eight. Closing the controller before the renderer exited caused a PTY error. Race detection also found Bubble Tea closing the cancellation pipe while reading it. Request graceful quit on context completion, drain output until the result arrives and report deadline expiry independently of graceful exit.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Expired budget before startup | Failed before correction, passed with deadline error |
| Integration | Real Linux PTY and archive teardown | Passed |
| Positive | Keyboard quit and final capture drain | Passed |
| Negative | Abandoned session and saturated terminal output | Passed |
| Stress | 50 focused race runs and ten uncached 32-worker suites | Passed 1–10, all eight packages |
| Chaos | Source outage and recovery with cancellation cleanup | Passed |
| Load | One million frames and 50,000-row rewind | Passed at 104,848 frames/s, 49.65 ms rewind p95 and no drops |
| Mutation | Restore premature controller close in a temporary overlay | Caught by the saturated-output regression |

### Rotational drive contention at 4846925

- [x] Measure the batch and sync delays in two temporary builds without changing the writer. The first lost 2,143,512 records at the queue. There were 342 MB dirty or in writeback before the first file barrier. The last sampled dirty and writeback counts reached zero 339 ms before all file and directory barriers returned.
- [x] Measure a second control from the first rotation through close. Device writes reached 104.91 MB/s including unrelated traffic, below the 122.68 MB/s required for the archive alone. The queue rejected 2,440,088 records, a flush took 2.08 s and final sync took 8.78 s. Neither private loopback run reported kernel drops.
- [x] Test a temporary binary record format that encodes changes in the first 192 body bytes against a complete record and preserves the checksum of the original body. This saved 746 MB over six million records. Digest and sequence verification passed on reopen. One of 158 live history reads failed with 80,806 pending, and final sync took 7.67 s. Overall throughput failed at 87,916 frames/s despite zero drops and snapshot and live p95 of 32.43 and 15.85 ms. Reject this variant.
- [x] Test an independent record template per indexed group, preserving the existing reader and writer until verified.

The temporary template used a full record at the start of each group of 256, a checksum over the original body, and full records when metadata changed. Six race tests compared 12,000 records each across three time zones and two rotation sizes. They checked custom summaries, changing endpoints and timestamps, shortened packets, raw bytes, and indexed seeks before and after rebuilding the index.

The private loopback trial at 8857cb0 stored 1,895,297,393 bytes for 1,795,396 acknowledged frames, about 1,056 bytes per frame. During the 65.47 seconds between the first and final segment samples the whole drive wrote 85.21 MB/s, including unrelated activity. Payloads alone require 102.4 MB/s at the target rate. A flush stalled for 2.70 seconds. There were 4,204,604 queue drops, 134 missed reads of 158 and 239 incomplete snapshots of 285. The final sync took 14.85 seconds. Replay reached the first sequence gap at 977,116. Kernel and interface samples reported no drops. This run cannot establish a comparison with a differently loaded drive. Keep the existing format.

### Device evidence for Linux full retention

- [x] Verify that a full run identifies the actual archive device, including partitions. An SSD or an unknown device cannot establish the HDD result.
- [x] Report whole-device reads and writes between the start of capture and the end of sync. Exclude replay and keep all existing capture, latency and integrity gates. Avoid periodic sampling and never inspect other processes.
- [x] Verify the Linux counter layout and units with fixed inputs. Test a real workspace lookup, rotational and nonrotational fixtures, invalid data, disappearing counters, rollback and large values. Exercise the capture and sync interval under load and inject incorrect units and scope.

The [kernel counters](https://docs.kernel.org/block/stat.html) count completed 512-byte sectors across all activity. They describe observed traffic. A low result alone cannot show how much bandwidth was available to this process.

| Device evidence coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Counter positions, units, partition parent and rotational flags | Passed under race detection |
| Integration | Linux ext4 workspace on partition sda4 and tmpfs in a private network namespace | Passed. The drive resolved to sda and all three strict targets rejected tmpfs before capture |
| Positive | Real six-million-frame trial through sync and replay | Passed at 101,750 frames/s, 49.55 ms snapshot and 16.48 ms live p95 with zero drops |
| Negative | Missing device, invalid flags and extra arguments | Passed. The original late failure blocked teardown. Preflight now rejects the unsupported drive before starting workers |
| Stress | Counters beyond exact float precision, rollback and overflow | Passed with integer subtraction before conversion |
| Chaos | Remove or corrupt sysfs fixtures, restore them and resample | Passed, including truncated rows |
| Load | 4 GiB without swap, high-entropy 1 KiB payloads | Passed. Whole-drive rates were 0.03 MB/s read and 126.95 MB/s written, excluding replay |
| Mutation | Five device faults and three Makefile faults under a 4 GiB ceiling | All eight detected. Gremlins selected no production changes and skipped 1,413 |

The strict guide build and `make check` passed with 97.8% aggregate coverage. Ten consecutive uncached runs passed all eight packages with 32 workers.

Two instrumented Linux builds used the current writer with a temporary measurement overlay. The first passed at 102,535 frames/s through sync. It measured 129.00 MB/s of whole-device writes and verified all six million records, 158 disk reads, 32.52 ms snapshot p95 and 15.88 ms live p95. The second measured 127.27 MB/s and acknowledged 29,625,536 records at 102,256/s. It failed with 374,464 queue drops, 32 incomplete snapshots and 44 missed reads of 798. Replay stopped at the first sequence gap at 6,189,688. The 4 GiB memory ceiling, zero swap, 128 MiB payload limit and all verification gates were unchanged.

- [x] Compare a temporary per-record encoding that reconstructs only byte-identical packet summaries. Keep custom and empty summaries literal, require independent records, and verify exact replay before considering any format change.

At `b1f3a89` the temporary HDD summary encoding retained 34,346,667,187 bytes across 254 segments. All 30 million records reopened and matched the ordered digest. All 798 live disk reads passed. The run reached 104,551 frames/s through sync with zero drops, 63,051 peak pending frames and snapshot and live p95 of 49.62 and 16.94 ms. Whole-device traffic measured 0.04 MB/s read and 121.65 MB/s written through sync. The final sync took 661 ms. This result covers one unshared private loopback trial on rotational ext4 with 4 GiB and no swap. Older draft readers would see empty summaries for flagged records. Keep the prototype outside the product pending a compatibility decision.

- [x] Measure how often pressure changes between the start of a batch and a writeback request. Use temporary probes without changing budgets or the production writer.

Both six-million-frame probes retained the current encoding, passed all history and digest checks, and used the same rotational workspace. Ten requests in the control crossed the pressure threshold after the original observation. These calls occupied 402 ms in total. The longest took 227 ms and finished with 27,217 pending frames. A second build deferred 12 requests after checking the queue again. Different whole-device rates and host traffic preclude attributing the throughput difference to this change alone.

| Sample | Acknowledged/s through sync | Pending peak | Snapshot / live p95 | Whole-device writes | Final sync |
| --- | ---: | ---: | ---: | ---: | ---: |
| Before write | 100,116 | 53,903 | 49.13 / 16.44 ms | 124.62 MB/s | 2.14 s |
| Before request | 103,108 | 43,454 | 32.54 / 16.11 ms | 127.72 MB/s | 0.91 s |

- [x] Reproduce the stale queue count with a deterministic file write. Sample pressure immediately before an eligible request and verify deferral and recovery at both thresholds, plus rotation and failed submissions.

### Pressure at submission

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Queue at 3,071 and 3,072 and at 11,999 and 12,000, including incomplete ranges | Passed. Incomplete ranges skip the queue lookup |
| Integration | Observe a real record crossing the regular and catch-up file boundaries | Both submitted an unwanted 8 MiB range before the fix. Both passed after it |
| Positive | Submit the deferred offset when pressure falls | Passed. One submission at offset zero |
| Negative | Preserve the offset after a failed request, reject missing ranges and avoid closed descriptors | Passed |
| Stress | Repeated concurrent writes, snapshot races and the existing full-queue regressions | Passed 20 race runs plus the stall budget, recovery and burst scenarios |
| Chaos | Block or fail a writeback request and recover with intact retention and order | Passed. Snapshots excluded the in-flight record |
| Load | Real rotational HDD through sync and complete replay with and without competing traffic | Six million and 30 million passed without a competing writer. Shared 30 million failed the combined throughput and competing sync gate |
| Mutation | Restore pre-flush sampling and run bounded mutation against c92d57c | Both thresholds caught the temporary regression. Gremlins killed all seven selected, skipped 1,406 |

The pressure callback belongs to the draining pipeline even when the user switches sources. It takes a short progress lock only when a complete range is ready. The callback returns before the writer enters the kernel. Queue capacity, thresholds, range sizes, storage format and timing assertions are unchanged. The guide still quoted 24,000 for catch-up. A comparison against the writer constants failed before correcting it to 12,000 and passed afterwards.

The six-million-frame private UDP trial reached 103,787 frames/s through sync with 56,636 peak pending frames. All 158 reads and the complete reopen digest passed. Whole-drive writes averaged 128.59 MB/s and the last sync took 557 ms. Snapshot and live p95 were 49.74 and 17.18 ms.

The five-minute trial without a competing test writer passed at 104,432 frames/s through sync with zero drops, 50,181 peak pending and 48.80 and 15.65 ms snapshot and live p95. Every one of the 798 live disk reads passed. Replay matched all 30 million frames across 273 segments. The 36,803,335,524-byte archive used the existing binary format. The HDD wrote 128.72 MB/s through sync. Shutdown took 1.24 seconds including 807 ms of final sync.

In the full shared trial the control verified input after 285.725 seconds with 277 competing syncs and 14,671 frames pending. The queue drained with zero drops, but only 330 syncs finished by 300 seconds. The competing file contained 331 blocks. Its returned writes took 11.82 seconds and its syncs took 281.85 seconds. The final archive sync took 757 ms. All 30 million frames reopened and matched the original digest, and the 798 live disk reads passed. Snapshot and live p95 were 49.35 and 16.42 ms. The combined result failed at 99,725 frames/s through sync. The disk wrote 141.85 MB/s including unrelated traffic. The two requested files alone require 145.05 MB/s over 300 seconds.

The temporary summary flag with the new pressure check completed all 400 competing syncs. The run verified 30 million records at 103,783 frames/s and 48.94 and 15.77 ms snapshot and live p95. It still failed both live disk reads for sequence 12,225,000 at 98,260 and 98,019 pending frames. The requested record had yet to reach disk. A live preview was available. Neither that preview nor the later full replay can satisfy the independent disk check. The production binary format stays unchanged.

The README now lists all seven archive flags. The strict guide build and `make check` passed with 97.8% aggregate coverage. All eight packages passed ten consecutive uncached runs with 32 workers.

- [ ] Identify and reduce the cause of the remaining shared-drive stalls without reducing competing traffic, the two live disk reads or the end-to-end sync requirement.

### Competing work and full-suite load

An instrumented five-minute run with ordinary summaries wrote 145.47 MB/s and completed all 400 competing syncs. It still rejected 118,245 frames, with ten incomplete snapshots of 1,428 and twelve misses in 798 live reads. One flush started with 72,686 pending records and lasted 1.45 seconds. It coincided with 101,164 rejections. Directory retention checks took 70.71 seconds over 366,513 batches.

The full race run at 2acdb53 plus the Renovate change failed the ten-second indexed load and JSONL retention limits at 12.28 and 12.65 seconds. A second full run reproduced both at 10.21 and 11.16 seconds. The host reported runnable work waiting for CPU for about half the last ten seconds. In four focused race runs the respective ranges were 0.94–1.08 and 2.70–3.25 seconds. The profile includes the standard JSON encoder on every packet without IP addresses.

- [x] Exercise frames missing one or both endpoints on the bounded JSON encoder. Compare wire output to the standard library, including fallback on invalid text.
- [x] Measure the full concurrent load again. Preserve record counts, overlap, default parallelism and deadlines.

| Coverage | Missing IP addresses | Result |
| --- | --- | --- |
| Unit | Require the live path with either or both addresses missing | All three failed before and passed after |
| Integration | Compare archived JSON with the standard encoder and reopen rotated files | Passed |
| Positive | Emit empty address fields with 1 KiB of raw data | Passed, byte for byte |
| Negative | Delegate invalid UTF-8 and unsafe zone strings | Passed |
| Stress | Check encoding boundaries and the differential fuzzer | Passed, 1,396,464 fuzz executions |
| Chaos | Corrupt and restore JSONL windows with the shared fault builder | Passed |
| Load | Full race suite and unchanged ten-second limits | Passed at 6.64 seconds indexed and 6.88 seconds JSONL. Fresh make check passed at 97.7% aggregate coverage |
| Mutation | Bounded Gremlins against 4794cfc | Passed. Three killed and 1,409 outside the diff |

In three samples of 1 KiB records without IP addresses, median encoding fell from 1,883 to 422 ns and from 50.74 to 24.76 µs with race instrumentation. Four focused race trials took 0.87–1.30 seconds for the indexed binary workload and 2.57–3.43 seconds for JSONL. JSON decoding still dominates the latter. The optimization changes only JSON encoding. Ambient CPU pressure varied, so the faster full-suite timings cannot establish that every contention spike is resolved.

### Exact summaries for opt-in HDD archives

The user approved reserving bit two for exact summaries in Linux HDD archives. Older draft readers present an empty summary on those records. Plain binary and JSONL must retain their wire formats.

- [x] Prove the existing writer stores redundant text. Check old and new bytes independently, including redacted and custom summaries.
- [x] Keep the v1 renderer stable, preserve the stored timestamp spelling, bound reconstruction and reject contradictory flags before selecting records.
- [x] Document the extension and recovery behavior, run the full HDD gates and repeat dedicated and competing HDD trials.
- [x] Measure concurrent directory inspection on large archives with the same metadata freshness and ordering.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Compare the v1 wire bytes to a fixed UDP fixture with and without the bit | Passed. Old writer and reader failed the flagged fixture |
| Integration | Real writer, rotations, historical reopen and indexed group boundaries | Passed. 1,025 mixed records shrank from 1,194,320 to 1,124,335 bytes. The redacted case kept the original representation |
| Positive | Explicit +00:00, mapped IPv6, scopes, absent addresses, missing ports and link metadata | Passed. A temporary renderer using parsed time lost the exact offset spelling |
| Negative | Redaction, empty and custom text, stale metadata, contradictory flags, literal field and damaged CRC | Passed. Malformed records outside the selected window also raised corruption warnings |
| Stress | 128-byte input boundary, long zones and six real-file trials across two segment limits and three offsets | Passed. All 72,000 records matched. The differential fuzzer passed 1,452,825 executions |
| Chaos | Corrupt the third record of a rotated segment and restore it | Passed for full and redacted history. Both readers kept the surrounding packets and then recovered every record |
| Load | Six million and 30 million live 1 KiB UDP frames on the rotational workspace | Failed initially. Passed all three [full archive workloads](../../docs/performance.md#full-archive-on-a-linux-hdd) together with the `40e3003` writer |
| Mutation | Bounded Gremlins against e6a1466 and eight targeted code mutations | Passed. Sixteen killed, 1,412 outside the diff. All eight manual regressions and the missing fuzz target were caught |

In three samples of a 1,066-byte frame the median write took 242.5 ns with literal text and 352.3 ns with an exact match. The custom-text path took 304.4 ns. All three reused the writer buffer with zero allocations per operation. The CLI help check now includes the additional behavior of the HDD switch.

The first six-million-frame trial missed the deadline and rejected 568,005 frames. The timing build reopened all frames but took 63.30 seconds through sync. A separate single-file control wrote exactly the same 6,869,334,615 bytes in 46.80 seconds through sync. The longest 1 MiB write stalled for 10.40 seconds despite a write p95 of 22.92 ms.

With no competing test writer the 30-million-frame trial acknowledged 29,883,606 records in 297.23 seconds through sync. One 116,394-frame gap began at 20,693,404. Eight of 798 live disk reads failed, seven of 1,428 snapshots were incomplete and a missing live result failed the history gate. The final sync took 7.41 seconds. Whole-drive writes averaged 117.60 MB/s. All 30 million frames reached capture and the libpcap sample showed zero kernel and device drops. No throughput figure for an incomplete archive counts as a pass.

### Linux offline access times

- [x] Check the current executable with owned, read-only PCAP and PCAPNG inputs whose access time predates the modification time. Include invalid input.
- [x] If reading advances the access time, reproduce it through the Go reader and use the existing confined open path. Preserve the ownership fallback, syntax errors and source verification.
- [x] Verify the selected file and the directory after indexing, detail reads, export and CLI summaries. Repeat the large offline workloads.

Before the change the Linux CLI updated the access time on all three private 0400 fixtures, including a truncated PCAPNG file that failed validation. The bytes, inode, mode, change time, modification time and directory timestamps stayed unchanged.

| Coverage | Scenario |
| --- | --- |
| Unit | Check the exact flags and the ownership fallback on Linux |
| Integration | Read real files on tmpfs and a rotational drive with fixed metadata |
| Positive | Preserve access time when permitted for both formats and the owning directory |
| Negative | Reject damaged records and fail cleanly when access is denied |
| Stress | Exercise large inputs, repeated opens and indexing boundaries |
| Chaos | Replace, truncate and restore an input, retaining the existing shared fault checks |
| Load | Compare terminal and model latency on three million records per format |
| Mutation | Restore ordinary opens, break fallback and run bounded Gremlins |

All four new Linux cases failed before the change. Three race-enabled runs now pass for valid and truncated PCAP and PCAPNG inputs. On tmpfs and rotational ext4 the rebuilt CLI left the bytes, file and directory metadata intact in all six trials. Both valid formats produced JSON. Truncated PCAPNG returned status 1 without a report. Tests rejected ordinary opens at both call sites, a missing permission fallback and incorrect fallback flags.

### File replacement before indexing

- [x] Simulate a changed input between the initial regular-file check and the first read. Check descriptor position and index length as well as the returned error.
- [x] Verify that a substituted Linux pipe cannot leave the caller waiting for a writer. Exercise the normal and fallback permissions paths.
- [x] Preserve the post-index check and existing export safeguards. Verify malformed inputs, recovery, large files and both offline formats.

Use real temporary files for integration and the shared fault builder for replacement and recovery. Cover the open flags and error identity in unit tests. Include correct and incorrect descriptors, large captures, the read-only terminal workload and bounded mutation checks.

The original scanner read 2,104 bytes of replacement PCAP and 2,236 bytes of replacement PCAPNG. Both reported the identity error after indexing two records. It now returns the same error at offset zero with an empty index. The archive reader also accepted a named pipe in place of an empty segment. Both Linux open attempts now request nonblocking access without acquiring a controlling terminal. A nonregular segment returns `os.ErrInvalid`.

| Coverage | Linux result |
| --- | --- |
| Unit | Exact open flags, descriptor comparison and permission fallback passed |
| Integration | Six CLI checks passed across tmpfs and ext4. Read-only mounts passed in a real terminal |
| Positive | PCAP and PCAPNG detail, export and reopen passed. Both retained original input metadata |
| Negative | Truncated input, missing files, denied fallback and invalid segments passed |
| Stress | Three race-enabled runs rejected 2,048 named pipe opens each without a writer |
| Chaos | Replacement with equal length and modification time, recovery and export passed |
| Load | All 64 model measurements passed across eight three-million-frame workloads. Maximum p95 was 47.11 ms. All 20 terminal measurements passed with slowest p95 of 52.91 ms for PCAP and 66.24 ms for PCAPNG. Startup took 6.72 and 7.69 seconds respectively |
| Mutation | All eight explicit faults were caught, including removal of early identity checks, accepting a pipe and dropping either protective flag. Bounded Gremlins killed all four selected mutants against `9bd9bc1`. There were 1,426 outside the changed lines |

### Directory inspection and submission delays

- [x] Compare one, two, four and eight inspectors using the same names and refreshed metadata. Alternate their order within each run.
- [x] Test a temporary Linux build with four inspectors for at least 96 entries. Preserve the queue, file layout, latency and replay gates.
- [x] Separate drive traffic from capture process I/O. Compare the existing range size with a smaller request when several ranges are outstanding. Keep the same catch-up and pending limits for the first comparison.
- [x] Inspect file placement after replay and compare the size left beyond the sixteenth range. Test the same archive format and terminal load.

At `9bd9bc1`, 384 scans per treatment of 255 names measured 623 µs median and 764 µs p95 with one inspector. Four measured 253 and 353 µs. During the 30-million-frame trial the first gap occurred at sequence 2,509,140 before the parallel path was eligible. Across 242 rotations, no retention check exceeded 23 ms. The longest flush took 2.28 seconds and the longest writeback request took 843 ms. The writer rejected 1,477,496 frames. There were 110 incomplete snapshots and 106 failed live disk reads. Keep the sequential implementation.

Across rotations 13 through 17 the device read 642.15 MB and wrote 120.59 MB in 5.217 seconds. Dirty and writeback bytes in the capture scope grew from 202 to 622 MiB. They later peaked at 772 MiB. Device counters alone cannot identify which process performed the reads.

At `abc43a0` a control requested 8 MiB per eligible batch. The experimental writer changed the request to 2 MiB only between 3,072 and 11,999 pending frames with at least 32 MiB outstanding. Both used the 129 MiB rotation limit, the 4 GiB no-swap scope and 6 million high-entropy frames on rotational ext4. The process read 0.03 MB/s during both captures between the first and last segment samples.

| Trial | Submitted per segment | Peak dirty and writeback | Longest flush | Whole drive writes through sync | Result |
| --- | ---: | ---: | ---: | ---: | --- |
| Control | 113.7 MiB | 275 MiB | 102 ms | 117.17 MB/s | Passed at 100,666 frames/s, 66.55 ms snapshot p95 and 18.10 ms live p95 |
| 2 MiB catch-up | 18.9 MiB | 767 MiB | 1,451 ms | 103.75 MB/s | Failed at 89,190 frames/s, 89,894 queue drops and 25 missed disk reads |

The first run verified all records. The second had a 5.44-second final sync and a gap at sequence 4,969,098. Keep the 8 MiB implementation. These trials used different temporary files, so the results alone cannot separate request sizing from file placement and competing activity.

At `9d4d188` post-replay extent checks found 115 extents across 51 segments in the control. It verified all six million records in 65.93 seconds through sync, missing the 60-second deadline. Changing rotation headroom from 1 MiB to 256 KiB produced 133 extents in 47 files, 546,026 drops and 34 failed reads. A 2.08-second flush occurred on a contiguous file. Keep the 129 MiB default.

### Unix source opening

- [x] Exercise the portable opener on a named pipe without a peer. The unchanged non-Linux implementation on a Linux test host blocked in `os.OpenInRoot` through the five-second test deadline.
- [x] Reuse the confined Unix open and close handling. Preserve the Linux access-time optimization, open other Unix inputs once and keep Windows on its native confined path.
- [x] Check the Unix flag contract and exercise the portable path on Linux. Cross-build Darwin and Windows and keep native execution as a separate gate.

| Coverage | Scenario |
| --- | --- |
| Unit | Check read-only and nonblocking flags on all Unix builds |
| Integration | Read real archive and offline files using the Unix descriptor path |
| Positive | Browse an ordinary file and recover after replacement |
| Negative | Reject a replaced segment and retain opening and closing errors |
| Stress | Repeat 2,048 pipe opens per run without a peer |
| Chaos | Replace an input with a new file of the same size and restore the original |
| Load | Run offline and archive workloads on the Linux host with the shared code |
| Mutation | Remove required flags and run Gremlins in a bounded scope |

All eight categories passed on Linux. Two sets of three uncached race runs exercised the Linux opener and the other Unix implementation selected with a Go overlay. Both rejected 6,144 pipe opens without a writer. Replacement, restoration, export and the live archive load and retention tests passed. Four flag mutations failed as expected. Gremlins killed all three selected mutants against `abc43a0`, with 1,427 outside the diff. Windows amd64 builds and vet passed. Darwin amd64 and arm64 store, filter and export test builds and vet passed. Native execution on those platforms still requires CI.

### Terminal exit before full archive verification

A temporary writer at `9d4d188` resumed missed 8 MiB ranges from up to four sealed segments, retaining paths and identities only. The trial timed out. Replay saw 5,154,971 frames. The writer closed with 5,155,971 after replay. Cleanup had archived the 1,000 remaining ring frames too late. The production CLI already drains the final model after Bubble Tea returns.

- [x] Reproduce a program deadline and a PTY read failure with an unflushed ring. Check that late errors remain visible.
- [x] Join the terminal result and drain the source before timing barriers and independent replay. Preserve the bounded bare reader and every timeout failure.
- [x] Reproduce a race between PTY teardown and Bubble Tea’s initial size query. Require the resize event before the first key or a deadline-triggered quit.
- [x] Verify an actual canceled terminal, cleanup and complete keyboard exit. Run the unchanged HDD acceptance gates and record each failure.

| Coverage | Scenario |
| --- | --- |
| Unit | A normal quit, a program deadline and a read deadline preceding delivery of the final model |
| Integration | Private PTY, real Bubble Tea program and reopened segment |
| Positive | Return the closed model with final pipeline counts |
| Negative | Keep both deadline errors and a prior drain error |
| Stress | Full ring and saturated terminal output |
| Chaos | Inject a terminal deadline, verify the failed result and recover on a new terminal |
| Load | Reproduce the formerly late drain and run the disk, interaction and history checks |
| Mutation | Remove closing, joining and error preservation one at a time |

The deadline cases initially archived zero of one and zero of 1,000 frames before replay. With a real PTY, immediate expiry also returned a 0×0 model and the race detector found the terminal closing during the initial size query. The fixture now waits for the 140×40 resize and registers cleanup before reading the first frame. Ten focused race runs and three runs with performance tags passed. The bounded mutation checks rejected all six changes to final model handling, resize delivery and error propagation. This change touches test code only, so Gremlins selected no production mutants against `9d4d188`.

Unit, integration, positive, negative, stress, chaos and mutation checks passed. A temporary Linux overlay replaced the final quit key with a PTY read deadline after 5,987,331 archive acknowledgments. The trial reported both the read and program deadlines. It drained all remaining 12,669 frames before sync and replay verified every frame. The injected deadline correctly failed the workload.

The normal six-million-frame rotational run closed by keyboard, flushed and replayed all records at 100,325 frames/s. Snapshot and live p95 were 47.99 and 15.20 ms. The load gate failed one of 158 live disk reads. The first pass on sequence 4,950,000 saw only 4,943,987 acknowledgments at the snapshot even though 4,962,419 were visible after the read. There were no capture or archive drops. Keep the original snapshot boundary.

Strict documentation and `make check` passed with 97.7% aggregate coverage. All ten uncached suites passed all eight packages at 32 workers.

### Resuming deferred HDD ranges

The temporary Linux writer remembers the path, identity, length, modification time and next unsubmitted offset for at most four sealed files. It retains no descriptor between batches. After a flush, it may reopen and verify the oldest eligible file and request one complete 8 MiB range. Missing or changed files are dropped from consideration. This scheduling does not remove archive files or change the final sync and full replay requirements.

- [x] Verify six million records after fixing the terminal shutdown order.
- [x] Repeat on 30 million frames with and without a competing writer under the same 4 GiB limit.
- [x] Compare larger transfers while holding the queue at 125,000 waiting frames, 125,128 total slots and 128 MiB of backing payloads. Preserve the independent read boundary and measure each pressure phase.
- [x] Compare the existing HDD writer and isolate the smallest change that repeatedly passes the dedicated and shared trials.

| Temporary build | Through sync | Snapshot and live p95 | Peak pending | Result |
| --- | ---: | --- | ---: | --- |
| Six million at `5bd2a3d` | 101,751/s | 33.73 and 17.08 ms | 64,892 | Passed 158 live reads and replay |
| Thirty million at `40e3003` | 103,297/s | 49.59 and 16.86 ms | 82,769 | Passed 798 live reads and replay |
| Thirty million shared at `40e3003` | 100,251/s | 48.68 and 15.62 ms | 106,789 | Failed two live disk reads. Passed 400 competing syncs and replay |

All three traces verified every payload with zero reported kernel, interface and archive losses. The shared workload recorded 341 syncs at the end of input verification and 400 by 298.58 seconds. Final file and directory sync took 630 ms. At sequence 26,475,000 the archive snapshot covered only 26,442,810 frames. Two nearby flushes took 408 and 445 ms. During the second, a competing 16 MiB write took 454 ms.

The average time spent on retention per batch rose from 60 µs in the first 50 files to 416 µs in files 201–250. Its share of writer time rose from 7% to 35%. The larger-transfer experiment keeps all file checks at every flush. A temporary test prefilled the queue, blocked the writer, crossed the slot limit by one and checked ordering and the independent disk boundary. The existing implementation needed 978 batches at 128 frames. The 192, 224, 256 and 512 frame experiments passed the boundary tests under the race detector. The 512 frame experiment also passed `make performance-stall`.

| Category | Larger transfer checks |
| --- | --- |
| Unit | Verify the active batch, independent reader boundary and rounded number of writes |
| Integration | Use the live archive, libpcap and real PTY with a verified rotational drive |
| Positive | Drain and reopen every accepted frame in order |
| Negative | Reject exactly one frame beyond the existing slot limit |
| Stress | Test the frame and backing memory limits with an in-flight transfer |
| Chaos | Hold the active write through queue saturation and check recovery |
| Load | Compare six-million and thirty-million dedicated and shared runs |
| Mutation | Restore the old boundary, remove the total slot check and run bounded mutation before shipping a change |

The 512-frame experiment on top of the deferred writer used a 1 MiB output buffer. All five deliberate changes to transfer size and the slot and overlap checks failed as intended. It verified six million frames at 103,459/s with 32.29 and 15.78 ms snapshot and live p95 and a peak of 73,117 pending. The workload needed only 226,492,416 bytes of requests from earlier segments. It spent 23.16 seconds on retention across 308,328 batches. The drive experienced less writeback pressure than in the earlier trace.

### Committed HDD writer at `40e3003`

With no overlays, the [two thirty-million-frame trials](../../docs/performance.md#exact-summaries-in-hdd-mode) passed on a rotational WDC WD6003FZBX with ext4. The shared test completed 391 competing syncs by input verification and all 400 by 290.31 seconds. Both trials reopened and verified every frame across 254 files. No new scheduling or batch-size changes have been selected.

The [combined command](../hdd-check/plan.md) then verified all 66 million frames with zero loss. The existing writer passed both thirty-million-frame workloads twice. Keep the 128-frame transfers and the current queue limits. The larger batch and deferred writeback experiments have no demonstrated advantage on this drive. Multi-second stalls beyond the queue capacity remain a risk.

- [x] Check the separate 1 GiB rolling archive with 30 million frames, 400 competing syncs and live eviction.

The [rolling archive](../../docs/performance.md#integrated-hdd-tests) passed at 104,956/s with 40,034 peak pending and zero loss. The test completed 399 syncs before input verification and the last by 285.79 seconds. The initial sample expired and the eight retained segments covered sequences 29,064,265 through 29,999,999 in 1,071,312,685 bytes.

### Writeback before HDD segment rotation

The [concurrent export trial](../live-export-response/plan.md#exports-during-full-retention) passed by only 26 ms. Measure the data still awaiting writeback when capture stops. Keep the same 8 MiB requests, one request per batch, pending capacity and deadlines. The writer must still check pressure after flushing the batch.

- [x] Record the existing writeback behavior with 20 exports, then compare the same workload with the catch-up threshold in the final 16 MiB.
- [x] Cover both space and queue boundaries, including small segment caps. Reproduce the last eligible range being deferred.
- [x] Adopt the earlier threshold only for HDD segments larger than 32 MiB. Preserve JSONL, standard binary, small segment behavior and delayed error reporting.
- [x] Verify export, full retention and shared rolling retention on the same rotational disk. Keep every history query and all durability checks.
- [x] Run race, mutation, documentation and repository checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Request offsets, size and the exact pressure and remaining space boundaries |
| Integration | Observe the flushed length of a real segment before sampling pressure |
| Positive | Request one eligible 8 MiB range at 11,999 pending frames near rotation |
| Negative | Defer at 12,000 and keep the regular limit for smaller segments and at exactly 16 MiB free |
| Stress | A full queue, disk pressure and rollover without additional retained descriptors |
| Chaos | Fail the first eligible request and recover with the offset and prior error intact |
| Load | Six million frames with exports, 66 million with full retention, 30 million with live eviction |
| Mutation | Exercise threshold, arithmetic and branch faults with bounded changed-line testing |

The first diagnostic captured 258 MiB dirty or under writeback at the last segment. A temporary change used the existing 12,000-frame threshold in the last two 8 MiB ranges of a 129 MiB segment. It left 138 MiB outstanding and sustained 102,061 frames/s. Two alternating pairs repeated the comparison on the WDC WD6003FZBX. The amounts below come from the 4 GiB test scope. All four runs retained six million original frames, matched 20 exports and kept snapshot, export and live p95 under 33 ms.

| Pair | Policy | Frames/s | Outstanding at last segment | Final sync | Peak pending |
| --- | --- | ---: | ---: | ---: | ---: |
| 1 | Existing | 100,499 | 250 MiB | 2.38 s | 37,643 |
| 1 | Earlier | 101,731 | 122 MiB | 1.68 s | 39,910 |
| 2 | Existing | 100,863 | 210 MiB | 2.26 s | 41,155 |
| 2 | Earlier | 101,510 | 154 MiB | 1.83 s | 42,114 |

Both comparisons improved throughput with a slightly higher peak frame backlog. The test drive, competing traffic and extent placement can affect these results. Keep the existing pressure ceiling and require the longer trials before accepting the change.

At `d46bc08` the writer deferred the last full range under pressure. The failing cases covered the first byte inside the 16 MiB window, 11,999 pending frames and the smallest eligible cap. A real file still had no request after pressure fell, so a simulated writeback failure went undetected. The new rule keeps the regular threshold for segments no larger than 32 MiB unless 32 MiB already awaits submission.

Ten race-enabled HDD store runs passed with the rule in place. The tests check both sides of each boundary, the pressure count after flush, a full queue, retention after an injected failure, a retry from a nonzero offset and rotation back to the first range. The capture pipeline and HDD CLI and UI tests also passed.

The production implementation killed all 11 selected mutants with `make mutation-bounded MUTATION_BASE=HEAD`. Explicit failure controls also passed. No queue, segment cap, request size, byte or time budget changed.

With 20 concurrent exports, the full six-million-frame run sustained 101,761 frames/s through file and directory sync (1.68 s for final sync). The peak was 43,178 pending frames. All 523,680 exported packets matched. Recent, live and export feedback p95 measured 33.47, 16.63 and 16.70 ms. The drive averaged 127.03 MB/s of writes. All 79 live samples completed, with two reads per sample.

A single `make -j8 performance-hdd-check` passed on the WDC WD6003FZBX with private loopback, a real PTY and 4 GiB without swap. Each of the 66 million frames matched after reopen. No kernel, device or archive losses, failures or pending frames were reported.

| Workload | Frames/s through sync | Snapshot p95 | Live p95 | Live disk reads | Final sync | Peak pending |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Six million dedicated | 102,412 | 33.64 ms | 16.95 ms | 158/158 | 1.30 s | 41,338 |
| 30 million dedicated | 104,327 | 48.96 ms | 15.82 ms | 798/798 | 1.71 s | 57,613 |
| 30 million shared | 103,335 | 32.81 ms | 15.51 ms | 798/798 | 2.17 s | 70,215 |

The shared run completed 400 of 400 competing syncs by 288.11 seconds. The separate 1 GiB rolling trial acknowledged all 30 million frames at 104,931 frames/s through shutdown with zero losses and all 400 competing syncs. Snapshot and live p95 were 33.80 and 17.28 ms. The 798 live reads succeeded. After expiry, all 935,727 retained frames reopened in sequence in eight segments. Rolling retention does not require syncing every expired record.

These five runs accepted 102 million frames. The shared full run peaked at 70,215 queued frames against a 125,000-frame queue. History samples are 75,000 frames apart. A longer device stall can still exhaust the remaining margin.

| Coverage | Result |
| --- | --- |
| Unit, positive, negative | Passed. All pressure, file size and offset boundaries, including small caps |
| Integration | Passed on rotational Linux ext4. The CLI and offline terminal also passed with static libpcap |
| Stress, chaos | Passed. Full queue, rolling eviction, post-flush pressure, failed request, retention and recovery |
| Load | Passed all five HDD trials and both one-million-frame synthetic TCP retention trials. The slowest of 64 indexed PCAP and PCAPNG interaction p95 values was 37.40 ms |
| Mutation | Passed for the changed writer. All 11 selected mutations killed. The full branch gate still needs a decision on the PCAPNG tracker |

Strict documentation and `make check` passed at 97.7% aggregate coverage. The fourth full race repetition failed in UI navigation as detailed below. Cross-builds passed for the Windows CLI and test suites and Darwin store, filter and export. Native CI remains open. The Material notice and 11 module advisories remain visible. The scan reported no affected calls.

### Rewind navigation under parallel race tests

The first three full race runs at 32 workers passed. The fourth failed `TestRewindRefreshLoad` at 101.38 ms p95. It measures a capture tick, a down key and a complete View while receiving packets during rewind through a 50,000-frame window. The original 100 ms limit and all 100 steps stay in place.

- [x] Reproduce under the full parallel load and isolate the cost in a CPU profile.
- [x] Reduce repeated styling of cached rows while preserving terminal widths, selection, key bindings and visible output.
- [x] Verify row layout, navigation boundaries, filtering, exports and live return. Repeat the 32-terminal comparison.
- [x] Verify all interactions and ingestion on rotational storage. Run bounded mutation and ten consecutive uncached race suites.

| Coverage | Scenario |
| --- | --- |
| Unit | Cached text, page and line movement, active cursor and scroll position |
| Integration | Bubbles table parity, real PTY, snapshot export and live return |
| Positive | Move up and down with arrivals, select the visible packet and export the complete window |
| Negative | Empty and narrow tables, first and last rows, truncated and non-ASCII cells |
| Stress | Resize while navigating large snapshots, with 32 simultaneous rendering tests |
| Chaos | Resize and resume while archive writes stall, then return to live capture |
| Load | Original refresh p95 gate and high-rate capture through a real terminal |
| Mutation | Bounded changed-line testing plus targeted faults for visible text and cursor alignment |

On the same machine, five isolated repetitions measured 1.27 to 2.42 ms p95. The table viewport refresh contributed 280 ms of the 340 ms of CPU samples attributed to the test. Rendering rows took 270 ms, including 230 ms in Lip Gloss style rendering. The slowest p95 across 32 concurrent instances alone was 43.55 ms. The full race suite with these additional instances failed the original test at 112.37 ms. A successful disk benchmark alone cannot settle this failure.

The 32-terminal check at 140 × 40 failed on the original renderer with three p95 values above 100 ms and a maximum of 104.27 ms. A temporary change cached only the padding. Its slowest p95 was 93.26 ms. Separating navigation and rendering reduced that to 33.83 ms, and the integrated page cache passed all 32 cases with 33.49 ms as the slowest p95.

Keep Bubbles table navigation for key bindings and cursor bounds. Let its viewport component clip and pad the selected page directly. Only the selected row needs selection styling and the terminal can reuse the result on every capture tick. The table already uses this viewport internally. Both packages ship in the pinned Bubbles v1.0.0. This requires one direct import in the UI layer, with no new module or dependency on the terminal in capture or storage. The initial lint run rejected that import. Verify the allowed UI edge and reject unrelated components through the isolated architecture fixtures.

The new recovery assertion initially found frame 5 in the live ring when it expected frame 6. The progress record confirmed only four of the five incoming frames had reached the pipeline. The fixture now waits for the input to drain under `synctest` and checks the count while keeping the writer blocked. Ten race repetitions passed for JSONL and binary, including the recent window, resizing to one visible line, scrubbing, filtering, recovery and live return.

The original failure workload with 32 extra rewind instances passed. The slowest p95 across all 33 views was 13.91 ms. The independent 32-terminal stress test passed at 33.49 ms. Every changed-line mutant was killed (8/8), including cursor arithmetic. Four additional mutations verified selection styling, release of the old page, separation of navigation from styling and scroll alignment. The linter accepted direct UI use of the viewport. An unrelated Bubbles component and all seven forbidden layer edges were rejected.

| Trial | Rate through shutdown | UI p95 |
| --- | ---: | --- |
| 50,000 archived rows with one million incoming frames | 104,826/s | 33.36 ms rewind, 16.82 ms live |
| Recent JSONL history with one million incoming frames | 104,865/s | 83.03 ms ready, 16.17 ms live |
| Recent binary history with one million incoming frames | 104,812/s | 33.66 ms ready, 17.02 ms live |
| Six million HDD records with 20 concurrent exports, including final sync | 101,785/s | 33.71 ms ready, 16.91 ms live, 16.97 ms export |

The HDD trial reopened all six million frames and independently verified 525,318 exported packets. No losses or write failures were reported. Exporting a separate one-million-frame rewind verified all original packets, with export, live and quit feedback under 18 ms. Blocked-writer preview p95 was 1.03 ms for 50,001 queued frames, 3.76 ms for 125,001 and 25.40 ms for 1,000,001.

| Coverage | Result |
| --- | --- |
| Unit, positive, negative | Passed. Cached rows, cursor styling, clipping, resizes, detail and export selections |
| Integration | Passed on Linux. Compiled terminal checks, read-only PCAP and both PCAPNG byte orders, real files and terminal output |
| Stress, chaos | Passed all 32 views, the million-frame backlog and stalled-writer recovery |
| Load | Passed the original navigation threshold and the four terminal trials above |
| Mutation | Passed for this change. Eight generated and four explicit rendering faults detected. Full branch mutation remains blocked on the PCAPNG tracker |

All ten consecutive uncached `make test-race` runs passed at 32 workers across eight packages. The strict docs build and `make check` passed at 97.8% aggregate and 99.3% UI coverage. The Windows CLI, Windows test profiles and scoped Darwin builds passed. Native Windows and macOS verification remains open.

## Close accounting by file handle

[Linux CI on a1a9633](https://github.com/jtrull101/tcpview/actions/runs/52356189647/job/161936154540) timed out on a single changed line. A fault changed the decrement in `retirement.collect` to an increment. Locally the accounting test failed immediately, but seven concurrent tests waited a minute for nonexistent completions. The ordinary writer did not reproduce the timeout.

- [x] Reproduce the timeout in a 4 GiB no-swap scope. Detect the wrong reservation after the second close finishes first, including when the first file has length zero.
- [x] Store each detached handle with its size. Remove only the completing handle. Compute the file count and byte total from that set to avoid inconsistent counters.
- [x] Verify delayed failure delivery and shutdown, file and byte limits and retention.
- [ ] Verify the full mutation gate, native jobs and HDD throughput.

| Coverage | Scenario |
| --- | --- |
| Unit | Account for empty, nonempty and out-of-order completions |
| Integration | Unlink locked real segments, including two default-size files |
| Positive | Release the last handle and drain to zero at shutdown |
| Negative | Report the later file's close failure exactly once |
| Stress | Overlapping writers, rotation, replacement and a segment above the 64 MiB cap |
| Chaos | Stall the first file, fail the second, then restore and drain |
| Load | Verify retained packets, pending queue, terminal response and final sync on the rotational disk |
| Mutation | Retain a completed reservation, remove the wrong one or lose admission. Run the bounded gate with both thresholds at 100% |

The new empty and nonempty cases both reported three outstanding files under the original counter fault. The pending set passed ten race-enabled runs across drain, delayed errors, rotation, retention and concurrent writers. Independent overlays for a stale entry, a missing entry and a completion with the wrong identity each triggered the intended assertion. `make check` passed at 97.9% aggregate coverage. The strict guide, Windows CLI, vet and both eight-package Windows test builds passed.

## Memory use of concurrent stall tests

At `e7e77cb` the kernel stopped `make performance-stall` in a 4 GiB no-swap scope on a 16-thread host. The three simulations normally run together with the race detector. Budget and recovery separately peaked at 2.28 and 2.05 GiB. Burst exceeded 4 GiB alone. All three checks must still run together. This is separate from the [live HDD failures](../live-export-response/plan.md#separate-linux-hdd-acceptance).

- [x] Reproduce the failure and identify which cases consume memory. Keep cleanup outside the measured scope so interruptions also release synthetic data.
- [x] Compare storage for simulated payloads. Keep the per-test cases, data sizes, markers, arrival counts and production limits intact.
- [x] Recheck admission, preview and gaps, full-batch and partial-batch recovery, real file writes, fresh readers and mutation controls.
- [x] Require Linux CI to run the three simulations and reject an omitted or skipped trial in the simulations and both on-disk tests.
- [x] Verify the full concurrent set and the separate workload with independent real payloads.

| Coverage | Scenario |
| --- | --- |
| Unit | Payload content, exact length and capacity and test-local ownership |
| Integration | Reopen the recovered archive on disk and check live and pending records |
| Positive | Admit all recoverable records in order across each stall |
| Negative | Preserve byte and slot overflow results, exact missing timestamps and refusal counts |
| Stress | Concurrent 50,000, 125,000 and million-slot queue simulations |
| Chaos | Hold, release and drain a write after multiple drop intervals |
| Load | Repeat the full parallel suite under 4 GiB with the race detector. Reopen independently allocated payloads |
| Mutation | Alter expected payload markers, capacities and recovery boundaries |

The previous commands reported success with a skipped test and another name sharing its prefix. All three now require exact pass lines, including both formats for each on-disk target. The Linux workflow check caught the missing step and a substitution of the live workload for the simulation. Actionlint passed.

Each budget and recovery arrival has its own 1,078-byte region with capacity 1,152. A single allocation per case eliminates most of the race detector's per-object overhead. Verify the original backing address, length and capacity on delivery, including the first frame after a gap. A burst case uses all 256 repeating read-only patterns, each with capacity 1,066. Each arrival still carries its own timestamp. Check the charge for all admitted arrivals at the stall, all 256 payloads after recovery, exact gap endpoints and the release of all charges.

| Coverage | Result |
| --- | --- |
| Unit | Passed. Disjoint buffers, per-case isolation, exact lengths, capacities and marker wrap |
| Integration | Passed. Fresh readers on rotational ext4 verified both formats after shutdown and during live recovery |
| Positive | Passed. Check ordered delivery and the first post-stall frame |
| Negative | Passed. Verify exact overflow and refusal counts, omitted trials, skipped tests and failing subprocesses |
| Stress | Passed. All 25 cases in each of ten 32-worker runs under 4 GiB with zero swap. Peak 1.73 to 1.85 GiB with zero kills |
| Chaos | Passed. Block writes, preview queued and missing records, release and drain. Independently reopen 201,168 records per format |
| Load | Passed at the documented settings. Both live runs reopened 500,000 records each. Binary sustained 105,022/s and JSONL 105,019/s through close. The initial backlog took 142.51 and 200.46 ms to acknowledge |
| Mutation | Passed. Four injected payload faults and the missing CI step were caught. Substituting the previous payload on recovery failed at frame 75,034. The bounded run also killed all nine generated mutations since `683be61` |

The standard live target runs both formats together and includes close and fresh-reader verification. It does not require a disk sync. An extra experiment limiting **both simultaneous captures together** to 4 GiB without swap failed. All records were acknowledged but both snapshot deadlines failed. Binary reached 58,972/s and JSONL 55,143/s. A separate instrumented run during mutation reached the payload cap on both queues. At the 420,000 handoff each writer had acknowledged only 277,129 records, short of the requested record 345,000. JSONL dropped 67,186 and binary dropped 71,675. These results do not establish two-stream recovery within 4 GiB. Keep the original memory and sync requirements for the separate sustained single-capture HDD trials.

`make check` passed at 97.9% aggregate coverage. The strict guide, read-only and ordinary terminal runs, summaries, exports, shutdown and pipeline checks passed. The full branch comparison and native CI remain open on this revision.

## Compile the detached byte budget with its only caller

The Windows cross-build of `make lint` on `fa565dc` reports that the reservation total has no caller. Windows holds its own byte lock and closes synchronously. The only use of the byte budget is in the Unix eviction path, where Linux can close a detached handle in the background. Keep both limits and the existing cross-platform completion protocol.

- [x] Reproduce the unused method with the complete Windows linter. Also record the independent Windows lock dependency violation.
- [x] Move the byte total and its 64 MiB limit alongside the Unix eviction code.
- [x] Verify Linux accounting and release, portable macOS lint, bounded mutation and the repository checks.
- [ ] Resolve the independent Windows import rule and verify native Windows and macOS jobs.

| Coverage | Scenario |
| --- | --- |
| Unit | Sum held reservations and release by handle |
| Integration | Lock, unlink and close real Linux segments, compile the native file adapters |
| Positive | Permit two handles whose combined size reaches the exact limit |
| Negative | Preserve synchronous close above the size limit and report late failures |
| Stress | Block at file and byte pressure while segments change size |
| Chaos | Fail a close and recover without losing the retained reservation |
| Load | Retain and rotate at the original test limits while releasing pending files |
| Mutation | Detect changing addition into subtraction or dropping either guard |

Only the Unix build now compiles the 64 MiB limit and the function that totals reservations. The two-file bound and completion channel are unchanged. Windows `make lint` first reported two issues. The unused method is gone. The existing `golang.org/x/sys/windows` dependency in `segment_windows.go` still fails the store import policy. Portable Darwin and Linux lint passed.

Ten 32-worker race runs covered all five retirement tests, simultaneous stalls, replacement and resize, late close errors and recovery. The large write test took at most 2.08 s. Cap stress took at most 0.62 s. Both new source mutations removed one guard and triggered the expected premature unlink assertion. The two generated arithmetic mutations since `1ea26cb` were killed under 4 GiB without swap. Uncached `make check` passed at 97.9% coverage, along with strict docs, read-only mounts, summary, terminal, export, shutdown and pipeline checks. The separate [capture evidence](../indexed-load/plan.md#five-minute-full-retention-with-competing-writes) still rules out a performance pass.

## Ownership of decoded frames under simultaneous load

The fifth uncached 32-worker race run on `24df490` failed `TestLiveCaptureDrops`. The same 10,000 frames took 3.40, 3.74, 3.44, 3.79 and 5.58 seconds against a five-second limit. The capture package in isolation passed in 1.02 seconds for that test. Its allocation profile attributed about 598 MB to the two large descriptor stress tests. Keep every parallel case and deadline. Measure the cost of carrying each live packet from the source to the consumer.

- [x] Record the original deadline failure, profile the capture suite and check the pinned packet source and libpcap buffer contracts.
- [x] Measure frame allocation for short and 1 KiB payloads and prove whether the decoder copies an already owned frame.
- [x] Keep a source frame valid across repeated reads, delivery, backpressure, cancellation and handle shutdown. Do not use a reusable libpcap buffer.
- [ ] Check real private loopback, injected faults, mutation, ten full race runs and the local gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Verify that the frame owned by a successful read reaches the consumer with the expected timestamp and decoding. |
| Integration | Read real packets on private Linux loopback and compare capture counters. |
| Positive | Preserve each TCP frame and its independently owned storage after later packets arrive. |
| Negative | Keep read errors, malformed frames and missing statistics separate from valid capture. |
| Stress | Saturate the input pipeline and close with blocked senders. |
| Chaos | Hold the producer, verify previously delivered packets, resume it and verify the entire stream. |
| Load | Keep the original deadlines including 10,000 frames in five seconds under race detection. Exercise 1 KiB payloads at the live target rate. |
| Mutation | Restore unnecessary copying or break delivery, counters or cancellation and require the tests to detect it. |

Before the change, the new ownership test failed for both a short TCP packet and a 1 KiB payload. In gopacket v1.8.1 the libpcap handle's `ReadPacketData` makes an independent copy. The packet decoder then made another one. Using the first allocation for `Raw` preserves the original data across subsequent reads and handle close. Do not substitute `ZeroCopyReadPacketData`, whose buffer is only valid until the next read.

Five `make benchmark-live-decode` samples per input on the Ryzen 7 3800X used a source with one independent allocation per frame. Times are medians. The input and receiver still run concurrently.

| TCP payload | Before, ns/frame | After, ns/frame | Before, B/frame | After, B/frame | Allocations before / after |
| --- | ---: | ---: | ---: | ---: | ---: |
| 11 bytes | 1,239 | 1,190 | 1,594 | 1,514 | 9 / 8 |
| 1 KiB | 1,697 | 1,561 | 3,738 | 2,586 | 9 / 8 |

The 1,152-byte saving at 100,000 frames/s corresponds to 115.2 MB/s less heap allocation in this benchmark. It has no effect on the archive byte rate. Full capture still needs a separate HDD trial.

| Coverage | Result |
| --- | --- |
| Unit, positive | Passed for both packet sizes. Kept the original data and decoded metadata after another frame arrived and the source closed. |
| Integration | Passed. Private loopback matched libpcap at zero and at 8,161 kernel drops. The file handle reported unavailable statistics. |
| Negative | Passed with missing statistics, read failures, malformed frames and finite input. |
| Stress, chaos | Passed with a held source, a saturated producer, rapid closes and recovery. |
| Load | Ten focused 32-worker race trials passed. The 10,000-frame test took 0.09 to 0.12 seconds. Two full runs passed this test at 2.74 and 4.60 seconds. The second full run failed on the PCAPNG clock deadline. The ten-suite requirement remains open. |
| Mutation | Passed all explicit faults, including the three checks for frame ownership, counter refresh and sender cancellation. Gremlins selected no mutations in this option argument. No changed-line mutation was skipped. |

`make check` passed with 98.0% aggregate coverage. Pipeline, shutdown and both Linux lint profiles passed. The separate 30,000-section PCAPNG test missed its ten-second deadline by 15 ms in the second full run. Complete the clock fix, all ten full race trials, full mutation and rotational qualification before assigning a performance score.

## Reduce live decode work under simultaneous load

At `b01cf95` with the CLI diagnostics patch, `make check` at 32 workers took 5.094 seconds to decode 10,000 live frames and 10.736 seconds for the indexed read/write trial. Both failed. Do not change either deadline, reduce traffic or serialize the load. The detailed trace reproduced 2.79 and 8.11 seconds respectively. Eight isolated race samples of live decode took 60–110 ms. Over those 80,000 packets the general packet decoder allocated about 56 MiB in TCP objects and another 30 MiB constructing packets.

- [x] Prove whether the normal live Ethernet path constructs a second set of decoded layers for each frame. Check non-Ethernet inputs separately.
- [x] Compare reuse of typed gopacket layers against the original decoder. Keep raw frame ownership, packet order, metadata, link types and capture loss reporting unchanged.
- [x] Test rapid switching, truncated data, fallback to full decoding, shutdown and cancellation, including differential fuzzing.
- [x] Compare repeated benchmarks, the race detector, isolated loopback, queue load and bounded mutations. Keep both original deadlines.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare packet fields, borrowed bytes and decode calls to the general decoder. |
| Integration | Run the real capture path over an isolated libpcap device. |
| Positive | Check ordinary TCP and UDP, link type, capture time and wire length. |
| Negative | Verify short, malformed, fragmented, nested and unsupported inputs. |
| Stress | Alternate packet types and reuse after malformed data. Test cancellation with a saturated reader. |
| Chaos | Keep a blocked handle, late read errors and recovery with an independent source. |
| Load | Keep the 10,000-frame deadline and compare short and 1 KiB frames. |
| Mutation | Force duplicate decoding, change dispatch and corrupt endpoint fields. |

At `5404d4d` the new test saw one eager general decode for every input. TCP and UDP on unassigned ports now reuse the consumer's layer objects. The general decoder still supplies partial layers, other link types and nested protocols. The capture source keeps one owned copy of each raw frame.

| Five Linux samples per input | Previous median | New median | Heap bytes/frame before and after | Allocations before and after |
| --- | ---: | ---: | ---: | ---: |
| Short TCP | 5,563 ns | 952 ns | 1,514 to 512 | 8 to 3 |
| TCP with 1 KiB payload | 3,135 ns | 1,179 ns | 2,586 to 1,584 | 8 to 3 |

CPU contention varied across runs. The heap reduction at 100,000 frames/s is 100.2 MB/s. The disk format and rate are unchanged.

| Coverage | Result on Linux |
| --- | --- |
| Unit, positive and negative | Passed. TCP, UDP, DNS, fragments, ICMP, IPv6, ARP, IP in IP, VXLAN, link mismatch and every prefix of four frames matched the general decoder. |
| Stress and chaos | Passed ten 32-worker race runs, including saturation, read failure, held input, reuse and shutdown. Differential fuzzing passed 1,398,283 cases. |
| Integration | Passed. Libpcap and the source counted 8,161 deliberate loopback drops. Windows vet and compilation passed. |
| Load | Passed the private loopback million at 104,159/s through shutdown. Zero drops or write failures. Help and live p95 were 16.71 and 16.12 ms. The 10,000-frame race trial took 0.10 to 0.18 s in isolation and passed in the full suite. |
| Mutation | Passed seven targeted faults, the explicit suite and all six generated changes relative to `5404d4d` with 4 GiB and no swap. No changed line was among the 1,729 unselected sites. |

The full `make check` run failed the separate live index deadline at 11.208 s. Ten full suites, independent hosts, native CI and rotational acceptance remain open.

## Refresh Linux retention sizes through an open directory

A fresh profile attributed roughly 770 MiB of short-lived allocations to repeated file metadata reads. The full race suite on the busy host missed the live index budget. Windows lint also rejected the existing segment lock import under the standard library rule.

- [x] Reproduce the Windows policy failure and invalid retention names. Measure the existing writer with 32, 273 and 1,024 files.
- [x] Report failed fixture closes in both Windows publication tests. Preserve the sync counter mutation under the approved identifier while keeping credential scanning enabled.
- [x] Limit the existing pinned system packages to the Windows segment lock and Linux listing adapter in production store code. Check both platforms and other production files by name.
- [x] Reject path components before a relative lookup. Read every current file size without following a final symlink. Keep snapshot identities and writer ownership checks.
- [x] Verify retained sizes, races, architecture, failure recovery, lint and mutation coverage. Compare like-for-like scans.
- [ ] Verify concurrent live indexing and lossless HDD throughput independently.

| Coverage | Scenario |
| --- | --- |
| Unit | Check enumerated basenames, the live size and file type. |
| Integration | Scan mixed JSONL and binary files through the real directory, run strict lint on representative modules and cross-build both adapters. |
| Positive | Observe growth and shrinkage on every scan. Allow single Linux names with a backslash or a non-UTF-8 byte. |
| Negative | Reject absolute and relative paths, missing components, invalid descriptors, embedded zero bytes, overlong names and misplaced imports. |
| Stress | Inspect 1,024 entries, invalidate burst listings and exercise rotating segments under contention. |
| Chaos | Move or replace the directory, unlink entries during a scan and confirm recovery with a valid directory. |
| Load | Benchmark retention scans and keep the ten-second live index and physical HDD requirements. |
| Mutation | Follow a final symlink, trust an invalid name, skip an inspection error or substitute an old size. |

At `8c4f5f0` the Windows lint target rejected the lock import and found two unchecked test closes. The original retention scan failed eight invalid-name cases, including counting an alias twice, and both allowed adapter fixtures failed. The [decision](../../docs/adr/0004-store-system-imports.md) keeps the dependency version unchanged. Windows publication tests report cleanup failures. The sync-counter mutation still catches a late completion. A separate run with the legacy test exclusion removed found no G101 result and 245 other gosec findings to address.

All twelve name cases passed together with descriptor failure, disappearing files, directory replacement and recovery. Ten focused 32-worker race runs covered the index and both retention formats. The 65,536-packet live index workload took 0.89 to 1.94 seconds in this group.

The [three-run scan comparison](../../docs/performance.md#linux-directory-scan-experiment) showed lower allocated bytes for all three sizes. The median time fell by 28% on 273 files and rose by 3% on 1,024. Snapshot readers still check file identities.

Strict documentation and the complete `make check` passed at 98.1% aggregate coverage. Linux and Windows lint passed, as did the Darwin storage, filter and export checks. Cross-compilation does not exercise native locks. The six focused retention and sync mutations passed. Against `189b4f8`, all explicit suites passed and the generated checks killed all eight new storage sites and nine UI sites with no skipped changed lines in the 4 GiB no-swap scopes.

## Render packet detail within the navigation deadline

At `378e4fd`, a 32-worker full race run exceeded the existing ten-second load budget. The 100 navigation cycles on a 16 MiB packet took 12.87 s. A separate race profile attributed 630 of 660 ms of CPU samples to hex formatting and 550 ms to `fmt.Fprintf`. Each visible byte currently goes through that formatter.

- [x] Compare the current renderer with the standard hex dump over every partial row, the whole byte alphabet and nonzero offsets. Measure ordinary and race builds.
- [x] Reduce work per visible byte, preserving offsets, printable characters, alignment, the final newline and the existing view limits.
- [x] Check extreme terminal heights before multiplying row counts by the line width. Compare complete views after resizing.
- [x] Check page navigation during a resize, the selected packet after returning, real PCAP and PCAPNG detail, bounded mutation and the complete race suite with the original deadlines.
- [ ] Verify ten consecutive higher-concurrency suites and the full HDD result.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare the text and the exact output length to the standard library. |
| Integration | Read selected frames from real PCAP and PCAPNG files and exercise the terminal. |
| Positive | Check padded offsets, printable characters, halves of a full row and nonzero pages. |
| Negative | Check missing bytes, control characters, high bytes and a partial final row. |
| Stress | Navigate the maximum offline frame through 100 cycles and check first and last pages. |
| Chaos | Shrink the terminal to one line, grow it beyond the frame and restore it without losing the selection. |
| Load | Measure a 40-line terminal and a full datagram. Keep the ten-second navigation deadline and the 100 ms p95 response target. |
| Mutation | Change a hex digit, a row boundary, an offset or the ASCII range and require the tests to fail. |

Before the fix, `TestDetailHeight` reproduced a slice bound of −192 at the maximum integer height. The model now limits page rows to the content before calculating byte offsets. The normal terminal-height case and a return to a one-line view exercise the same code. The formatter reserves exactly the emitted size and writes digits directly.

On this Linux amd64 host with Go 1.27.5, `make benchmark-detail` compared `d717caa` with the new implementation. The extra race samples used the same benchmark with a 250 ms measurement interval. These are individual local samples, separate from the end-to-end deadlines.

| Input | Ordinary before | Ordinary after | Race before | Race after | Ordinary allocations before / after |
| --- | ---: | ---: | ---: | ---: | ---: |
| 624 bytes, second page | 70.94 µs | 6.87 µs | 1.240 ms | 0.095 ms | 51 / 1 |
| 623 bytes, last page | 88.64 µs | 7.19 µs | 1.287 ms | 0.099 ms | 51 / 1 |
| 65,535 bytes | 8.34 ms | 0.70 ms | 134.59 ms | 13.65 ms | 4,109 / 1 |

| Coverage | Result |
| --- | --- |
| Unit, positive and negative | All 771 size and offset cases matched `encoding/hex.Dump` with adjusted absolute offsets. Every predicted size matched. |
| Stress and chaos | Ten 32-worker race runs passed, including the one-line resize and recovery. Each 100-cycle navigation of a 16 MiB packet took 0.09–0.11 s including setup. |
| Integration | The compiled terminal passed 14 cases on read-only mounts and the same 14 on writable mounts. These include browsing and truncation for PCAP and six PCAPNG variants. |
| Load | Two live Linux loopback trials of one million frames on the rotational workspace each had zero queue and final libpcap drops. JSONL reached 104,342/s with 17.51 ms detail p95. Binary reached 104,303/s with 17.16 ms. The retained suffixes reopened. Full-retention checks remain independent. |
| Mutation | The five explicit faults in height, address, alphabet, padding and printable characters all failed their intended assertions. |

`make performance-offline-hdd` passed on the rotational Linux workspace. For three million frames and 20 distant selections per file after cache eviction advice, detail p95 was 9.66 ms for PCAPNG and 44.22 ms for PCAP. During a deliberately delayed read, movement, queued input and cancellation stayed below 17.32 ms p95.

`make docs` and the uncached 32-worker `make check` passed with 98.1% aggregate coverage. The 4 GiB no-swap mutation stages passed both explicit suites. All 18 generated mutations since `d717caa` were killed. A separate diff check verified that the other 1,779 sites were outside the changed lines.

## Browse large and untimed packets in the compiled terminal

A 16 MiB export round trip and the existing small-fixture terminal trials passed at `cc73250`. The latter cannot exercise the large-packet adapter. Add an exported capture with a small packet on a second interface and two large matches. The final match must be an untimed simple block so the detail view rereads its complete body.

- [x] Require the new browse and rejection trials in the make target and show that their absence fails the CI evidence check.
- [x] Drive a real PTY through filtering, selection, detail and dashboard, including a late truncated block on ordinary and read-only mounts. Resolve staged executables before changing the fixture directory. Verify the source and reject any incidental writes.
- [x] Exercise both terminal and summary binary selection through a relative path and a symlink followed by a parent step. Preserve caller ownership.
- [x] Verify the staged static executable and exercise mutation and repository checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Check generated record lengths, interface names, timing and the untimed final block and executable path resolution. |
| Integration | Exercise a real export and the built executable in Linux PTYs on ordinary and read-only mounts. |
| Positive | Filter two large matches, move to the second and open detail and dashboard. |
| Negative | Cut the final trailer by one byte and require the correct record diagnostic, empty stdout and exit 1. |
| Stress | Exercise the large-read boundary, an ordinary frame and the maximum frame in one file. |
| Chaos | Verify exact behavior on intact and damaged files alongside the six existing large-framing fault and recovery cases. |
| Load | Keep the unchanged detail navigation budget and the compiled response trial. |
| Mutation | Omit the two cases from the recipe, bypass restored packet data and require failures. |

At `cdc22e5`, a relative path to a real staged executable failed with a missing file after the subprocess changed directory. A test using a private build under `/tmp` happened to reach the same file from both directories. Checking the exact path reproduced the defect reliably. A symlink followed by a parent step also chose the wrong target. The independent summary harness selected the wrong file with no error when both paths existed.

The test harnesses now follow symlinks before resolving the absolute file. The terminal keeps the capture directory as the child's working directory. It reads and verifies private fixtures through an open directory and passes each argument separately. The new three-frame capture contains a 262,145-byte enhanced packet, a packet on another interface and a 16 MiB untimed packet. A filter matches the first and last.

The recipe check failed when a successful process omitted the large browse case. Both compiled browser modes now require 18 named results each. The staged static Linux executable also passed all 18 cases and the summary script. The tagged lint probe with the test exemption removed reported no new issues. It cleared four findings in the terminal harness and still reports 240 elsewhere.

The four read-only performance targets ran on the Linux workspace HDD with a 4 GiB scope and swap disabled. Each private file contained three million frames. Startup is separate from the timed keyboard actions. In the last two trials the PTY sent movement keys during export and requested exit before publication. Both outputs contained exactly three million matching frames. Initial export and quit feedback took 15.84 to 17.01 ms.

| Trial | Startup (s) | Slowest interaction | p95 (ms) |
| --- | ---: | --- | ---: |
| pcap | 8.86 | back | 17.316 |
| pcapng | 8.04 | left | 17.504 |
| mixed-pcap | 6.81 | back | 17.300 |
| mixed-pcapng | 7.49 | close | 17.282 |
| jump-pcap | 6.22 | back | 17.499 |
| gap-pcapng | 19.41 | filter | 17.278 |
| export-pcap | 12.41 | down | 17.159 |
| export-pcapng | 7.71 | up | 17.192 |

| Coverage | Result |
| --- | --- |
| Unit | Passed. Staged file, path and argument checks passed under the race detector. |
| Integration | Passed. All 18 cases ran on both ordinary and read-only mounts. The static build and the summary harness also passed. |
| Positive | Passed. The filtered terminal selected the untimed maximum frame and opened detail and dashboard. |
| Negative | Passed. The truncated trailer reported record 3 and exit 1 with no normal output. A competing executable could not change the selected file. |
| Stress | Passed. The 256 KiB boundary and 16 MiB frame were exercised together. The focused browser and resolver race checks passed ten runs. |
| Chaos | Passed. The staged executable disappeared and recovered. The read-only tests checked the input after success and rejection. |
| Load | Passed. All 64 interaction p95 values stayed below 100 ms. Ten runs of 100 maximum-frame detail moves also passed. |
| Mutation | Passed. Both explicit mutation stages passed and the tests killed the one generated mutation at the resolver. No generated mutation on changed lines was skipped. |

The ordinary repository checks passed with 98.1% aggregate coverage. This change adds Linux evidence. The complete branch mutation gate, the 10-run race series and native Windows and macOS runs are separate checks.

### Interrupted live input

In the shared HDD run on `be5dee9`, verification stopped after 2.06 seconds. The kernel drop count was 955. The PTY continued waiting for a recent snapshot until the 310-second deadline. The trial lost the verifier's sequence diagnostic. See [the HDD evidence](../hdd-check/plan.md#recheck-after-grouping-index-updates-at-be5dee9).

- [x] Force a gap in private loopback and confirm that the response loop loses the source diagnostic.
- [x] Interrupt the waiting screen only when verified input ends short. Stop sending and collect worker results. Preserve the source error, progress and original teardown deadline.
- [x] Keep all confirmations, syncs, replay and reporting for complete streams, including late verification failures. A shortened trial must always fail.
- [x] Verify transient failures and recovery as well as normal capture and the bounded mutation gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Distinguish incomplete input, complete input with a late error and normal completion. |
| Integration | Use a private Linux PTY and private loopback with a deliberate gap. |
| Positive | Preserve every scheduled response and normal teardown on complete input. |
| Negative | Report the sequence error and pending counts when a response cannot arrive. |
| Stress | Repeat blocked readers and completed inputs concurrently under the race detector. |
| Chaos | Interrupt a missing redraw, collect the input error and complete a fresh exchange. |
| Load | Run the original million-frame archive and history targets without relaxing time or loss budgets. |
| Mutation | Detect a missing signal, a swallowed diagnostic and interruption of an ordinary late failure. |

The private loopback fault changed sequence 10,000 to 10,001. The original run failed after 20.34 seconds with only a PTY timeout, 9,999 packets forwarded and zero reported kernel or device drops. With the verifier signal the same trial failed in 0.17 seconds with both sequence numbers, the pipeline counts and missing historical queries. It still failed the capture requirement. No response or duration budget changed.

| Coverage | Result |
| --- | --- |
| Unit, positive | Passed for a complete stream, a late error, zero frames and a missing last frame. |
| Integration, negative | Passed the expected-failure check on private loopback. The output included the first gap and pipeline status. |
| Stress, chaos | Passed ten race-enabled PTY runs including interrupted reads, final redraw, ordinary shutdown and source recovery. |
| Load | Passed both one-million-frame tests with 47 transitions per view, zero drops and zero outstanding frames. Ordinary loopback reached 104,397/s with 20.33 and 21.16 ms p95. With rotation and history it reached 104,088/s with 19.63 and 21.67 ms p95. All 13 live history queries finished at 5.68 ms p95. |
| Mutation | Six explicit changes were detected under 4 GiB with swap disabled. They changed the count boundary, discarded the source error or stop signal, lost the final redraw, stopped on a late history error or dropped that error. |

The complete explicit mutation stages passed. This test-only change produced no Gremlins targets, and all 1,847 skipped locations were outside changed lines. The strict guide and static checks passed. At 32 workers `make check` failed live indexing at 13.435 seconds, untimed navigation above ten seconds and rewind at 118.76 ms p95. The full race gate remains open. The improved failure report does not recover any dropped packets.

## Preserve snapshot key bindings without redrawing empty rows

A complete parallel race run reached 118.76 ms p95 for a tick, Down and a full view during rewind. The fixed snapshot renderer already supplies packet text. Compare the extra cost of drawing placeholder cells with the pinned table component. Inspect key precedence and focus at the same time. The bounded window must never change the selected packet just because a disabled or overridden key matches a Home or End label.

- [x] Compare the current bounded selection with an independent full Bubbles table at a middle page, including disabled, unfocused and overlapping bindings.
- [x] Compare allocations and elapsed time for isolated navigation and the original load, in both ordinary and race builds. Keep the established key bindings, movement, view and row budget.
- [x] Verify scroll margins, resize, transitions to live and offline rows, packet details and independent model copies at both edges.
- [x] Run the real terminal, simultaneous rewind, bounded mutation and full suite checks.
- [x] Open 50,000 rows under live capture within the 100 ms p95 budget.

| Coverage | Scenario |
| --- | --- |
| Unit | Exact line, page, half-page, Home and End positions from a middle selection. |
| Integration | Compare with the pinned Bubbles table and replay capture under a PTY. |
| Positive | Navigate a multi-page selection and open the selected packet after each movement. |
| Negative | Disabled, unfocused, colliding and unknown keys, empty snapshot and clipping. |
| Stress | Interact while receiving 50,000 rows and during simultaneous redraws. |
| Chaos | Block an archive write and recover while resizing, changing selection and resuming capture. |
| Load | Keep the 100 ms p95 limit for tick, Down and complete view. Measure repeated moves and navigation under capture. |
| Mutation | Exercise focus, key precedence, page and margin arithmetic, clamping and handoff. |

The full reference table disagreed on six keys. Starting at 512, a disabled or unfocused Home or End moved the bounded table to 0 or 1,023. A line binding sharing Home selected 1 instead of 513. A page binding sharing End selected 1,004 instead of 493. All four tests of staying within the same prepared page also found a replacement table. The default bindings agreed on the original comparison.

Use the key matcher from the pinned Bubbles dependency for the fixed snapshot. The UI import rule now permits that exact package. The isolated architecture test first rejected the new import on Linux and Windows. It now accepts that package and still rejects the unrelated list component. Ordinary tables continue to use the component's update method.

Six alternating pairs on the same 50,000-row window measured the following medians. The p95 samples include a capture tick, Down key and the full view.

| Build | Time per move | Bytes per move | Allocations per move | Isolated p95 |
| --- | ---: | ---: | ---: | ---: |
| Original | 43.54 µs | 29,199 | 125 | 52.67 µs |
| Fixed cursor | 24.41 µs | 13,542 | 72 | 34.91 µs |
| Original with race detector | 254.86 µs | 29,704 | 130 | 331.92 µs |
| Fixed cursor with race detector | 162.78 µs | 14,057 | 77 | 239.28 µs |

| Coverage | Result |
| --- | --- |
| Unit, positive and negative | Passed all 16 bindings, selection, unchanged prior view, margin, clamp, empty table, live handoff and detailed row comparisons. |
| Integration | Passed compiled PCAP and PCAPNG terminal tests. Help and live p95 were 19.13 and 17.82 ms with all one million frames recorded at 104,714/s. Opening the large archive missed the separate latency gate. |
| Stress | Passed all ten focused 32-worker races, worst navigation p95 15.82 ms. Worst p95 in 32 simultaneous windows was 7.99 ms. |
| Chaos | Passed blocked writer, loss and recovery, resize and arrival tests. |
| Load | Failed. A million frames recorded at 104,850/s with no loss. The 50,000-row rewind opened at 117.57 ms p95. Live return took 35.99 ms p95. |
| Mutation | All eight new and five existing explicit faults detected under 4 GiB with no swap. |

A private timed build reproduced the failure during 20 scheduled rewind and live key pairs. It recorded a million frames at 104,873/s with 118.21 ms rewind and 36.57 ms return p95. The two segments held 28,951 and 21,049 records. Median decode took 59.61 ms, concatenation 18.55 ms, sorting on disk results 4.20 ms and final ordering 2.49 ms. Applying a result took 0.99 ms. These separate medians do not determine the end-to-end p95.

The first `make check` passed at 98.1% aggregate coverage. The bounded mutation driver passed 400 source faults in 440.493 seconds. Gremlins killed 24 of 25 mutations. The survivor made End return row 1,025 for a 1,024-row table. Clamping hid the invalid destination in the rendered result. A check of the target before clamping caught the exact edit for both standard and customized End. Ten focused 32-worker races then passed on the original code.

The revised test suite passed `make check` with 98.1% overall coverage, the strict guide build and both explicit mutation stages. The first mutation stage took 296.669 s. Gremlins killed all 25 generated mutations since `fe7e43c`. All 1,845 skipped locations were outside the changed lines. The 50,000-row opening latency remains a separate failure.

### Share the result of an indexed rewind across segment boundaries

The full PTY at `fe7e43c` with the navigation change took 117.57 ms p95 to open 50,000 rows. Phase timings on the same HDD attributed a median 18.55 ms to copying the two segment results into a third allocation. Avoid that copy where the session index already proves how many records to reserve. Keep storage private to the request, with disjoint worker capacities. Recheck every file and every record, even on a repeat query.

- [x] Reproduce the extra allocation across two segments. Measure both the repeated timestamp workload and changing timestamps and summaries.
- [x] Compare reserving a result across segments, reusing repeated labels and the combination in private builds. Retain only changes with measured benefit.
- [x] Bound the reservation, preserve the small-window and JSONL rules and check correctness on corruption, stale counts, repair and cancellation.
- [x] Check the real terminal, reader benchmarks, concurrent race and bounded mutation gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Exact reservation limits, whole-group matches, disjoint worker storage and unchanged neighboring slots. |
| Integration | Reopen an actual rotated binary session and compare counts, bytes, timestamps and order across segments. |
| Positive | A complete result and repeated windows before and after further appends. |
| Negative | Exclude partial groups, missing indexes, uncertain sizes, oversized reservations and mixed formats. |
| Stress | Reserve near the cap and run multiple parallel readers with independent outputs. |
| Chaos | Damage a length or header between queries, recover the serial prefix, ensure no uncommitted tail and verify the repaired result. |
| Load | Compare 50,000 rows and 1 KiB frames. Check 20 scheduled key pairs during one million incoming frames through PTY output. |
| Mutation | Break the size bound, worker storage, spill isolation, corrupted prefix and label equality rules. |

The initial tests on `0230e3e` found no shared storage at 2,048, 2,049 and 65,536 rows. Each parallel decode allocated again even with an exact destination. The first shared-buffer prototype left successful workers’ packets in an uncommitted tail after a short read. A separate length-only text comparison returned eth0, TCP and alpha for eth1, UDP and omega. The new tests caught both faults before correction.

Each reader now checks every record and owns one previous immutable string per label. The session uses at most 2,048 index groups to plan a shared result. For a parallel-sized window it requires whole groups in at least two contributing binary segments and at most 65,536 packets. A stale count that spills to private storage cannot change its neighbor. No result survives as a cache for future queries.

Four builds each completed four 1,000,000-frame terminal runs in different orders. All 16 passed under lighter contention, including the control. Each run used 20 timed rewind and return pairs. The previous 117.57 ms failure remains evidence of contention.

| Variant | Four rewind p95 results in ms | Median in ms |
| --- | --- | ---: |
| Original | 49.87, 49.29, 66.03, 66.75 | 57.95 |
| Share output | 49.52, 49.25, 51.39, 49.74 | 49.63 |
| Share identical labels | 49.13, 49.52, 49.20, 49.58 | 49.36 |
| Both | 33.41, 33.68, 49.64, 33.07 | 33.55 |

The new rotated benchmark measures both ends of a 50,000-frame query. Four ordinary and four race samples per build used identical 1 KiB frame data. Median allocations for tied timestamps fell from 151,032 to 1,076 and from 151,025 to 51,054 with changing summaries. Time rose slightly in the ordinary advancing case. Retain both changes for lower allocations, the terminal results and the smaller result during race tests.

| Workload | Baseline ms | Both ms | Baseline MB | Both MB |
| --- | ---: | ---: | ---: | ---: |
| Tied | 19.99 | 18.65 | 75.61 | 65.21 |
| Advancing by 10 µs | 17.41 | 17.93 | 75.88 | 66.01 |
| Tied with race | 148.26 | 86.53 | 86.82 | 65.21 |
| Advancing with race | 127.36 | 77.80 | 86.82 | 66.02 |

The integrated history benchmark passed. On the workspace HDD the updated terminal opened 50,000 rows at 34.63 ms p95 and returned live at 17.51 ms. Across all 47 transitions per view p95 was 34.29 and 17.67 ms. Both recent-ready checks passed at 83.84 and 51.51 ms p95. The three runs completed a million frames each at 104,860, 104,825 and 104,813/s through shutdown without loss.

A second injected failure truncated the file after a worker detected a damaged header. The test returned the expected short-read error but found the replay prefix in an uncommitted slot. A failed replay now clears those slots. A successful recovery still returns its complete valid prefix and reports the damaged record.

| Coverage | Verification |
| --- | --- |
| Unit | Passed reservation limits, label ownership, disjoint capacities and neighboring sentinels. |
| Integration | Passed two 8,192-frame segments and an append past the frozen read boundary. |
| Positive | Passed byte, timestamp and summary comparisons in concurrent reads after private result edits. |
| Negative | Passed different labels of the same length, missing bounds, mixed formats, one contributing segment, partial groups and one record past the cap. |
| Stress | Passed ten focused race suites with 32 workers. The independent 4 GiB no-swap run drained 124,507 frames and verified a million exported packets. |
| Chaos | Passed cancellation, header damage, a truncated range, truncation during replay and both directions of stale counts, followed by repair. |
| Load | Passed recorded PTY checks and integrated history benchmarks. Four adjacent million-frame window updates responded in 120–168 µs through View. Full loads took 4.76–12.40 seconds. |
| Mutation | Passed all six new source faults and 18 of 18 generated mutations. |

The 4 GiB no-swap fuzz runs passed 5,477,932 binary clock cases and 3,990,469 binary summary cases.

The strict guide and `make check` passed at 98.1% aggregate coverage. The 4 GiB no-swap mutation target from `0230e3e` passed all 406 source probes in 442.967 seconds, the separate installer, release and workspace fault suite and all 18 generated changes. None of the 1,867 skipped sites intersected this diff. Full branch verification and sustained HDD qualification remain separate.
