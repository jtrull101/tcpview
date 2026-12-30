# Performance checks

The target is at least 100,000 frames/s with 1 KiB payloads, zero loss and p95 key response below 100 ms. Throughput includes shutdown. The short check allows ten seconds for one million frames. The sustained check allows sixty seconds for six million frames per workload. Run benchmarks separately on an idle host with enough free space for the temporary archive.

For the Linux acceptance run, start with [the full HDD archive check](#full-archive-on-a-linux-hdd). It needs 48 GiB free and reopens all 66 million frames across three captures. To time interactions with data already on disk, use the [read-only file tests](#offline-response) or the [million-frame rewind test](#filter-a-million-archived-frames). The [full queue test](#rewind-with-a-full-archive-queue) measures feedback and the time to load a complete history window separately.

A rotational HDD is required for acceptance. SSD results are supplementary. Verify the checkout and temporary archive are on the HDD. Record the drive, queue settings and competing writes with each result. At the target rate, payloads alone require 102.4 MB/s before headers and encoding. See the [HDD storage budget and timing results](#exact-summaries-in-hdd-mode). A queue absorbs short stalls only. If the writer consistently falls behind, any finite queue will fill.

Workspace trials clear `GOTMPDIR` for the test process and point `TMPDIR` at the checkout's `internal` directory. Go 1.27 uses `GOTMPDIR` for `t.TempDir()` when set, so a compiler scratch directory on tmpfs can silently move the archive into RAM. Keep both settings when overriding `WORKSPACE_EXEC`. Run `go test -count=1 . -run '^TestWorkspaceTempDir$'` to check the launcher with a conflicting scratch directory.

## Linux capture benchmark

```fish
make performance-default
make performance-loopback
make performance-history
```

All three tests require libpcap, `unshare`, `ip`, unprivileged user namespaces and a pseudo-terminal. The test creates a private network namespace with only loopback. It sends numbered UDP datagrams, checks delivery order and archive losses, and measures scheduled key input through the final terminal cursor command. The source offers 105,000 frames/s to allow time for the final drain.

The default test uses JSONL with the standard 1 GiB directory limit. On a Ryzen 7 3800X with 62 GiB usable RAM, Linux 7.3.6 and ext4, three trials sustained 102,109 to 102,825 frames/s including shutdown. The worst p95 across both views was 17.82 ms. All three verified one million consecutive datagrams without reported drops. The last two trials also matched the archive counter to the sizes of all 32 retained files.

The other two tests enable binary storage. The history variant rotates 4 MiB binary segments under a 128 MiB cap. Every 75,000 packets it requests the previous sample twice, verifies one copy per lookup, and checks that the first sample eventually expires.

| Linux history trial | Frames/s with drain | Help p95 | Live p95 |
| --- | ---: | ---: | ---: |
| 1 | 102,545 | 17.60 ms | 19.11 ms |
| 2 | 102,580 | 17.27 ms | 18.28 ms |
| 3 | 102,372 | 17.61 ms | 18.54 ms |

The history trials used the opt-in binary archive. They exclude physical NIC delivery, graphical painting and remote transport. History measurements were recorded for commit `2486082`.

## Sustained recording on Linux

Acceptance requires lossless capture on a rotational HDD. SSD and memory-backed runs provide additional comparisons only. Run `make performance-sustained` to test three private-loopback workloads in sequence on the workspace filesystem. A fast UI can coexist with archive loss. Check the acknowledged count as well as the input rate and latency. Each trial must acknowledge all six million records, finish with no pending writes and pass both terminal latency checks.

Run `make performance-entropy` for a second pass with deterministic pseudorandom payloads. Each 1 KiB datagram contains 1,016 pseudorandom bytes and the same eight-byte sequence number used by the original workload. The live verifier checks all 1,024 bytes of every incoming datagram before forwarding it. After shutdown the archive reader separately regenerates and verifies each retained payload. The two runs use identical limits. Run them separately to avoid competing for the same disk.

Run `make performance-shared-hdd` separately on a Linux HDD with at least 2 GiB free in the workspace. This additional stress test uses the high-entropy history workload and a second temporary file on the same filesystem. A worker writes and syncs 16 MiB starting at frame zero and every 75,000 frames thereafter. All 80 syncs and capture shutdown must finish within the original deadline. The test checks the competing file's 1.25 GiB size, archive counts, live history, retained payloads and UI latency. Other applications sharing the drive can experience slower I/O during this test.

Run `make performance-shared-defaults` on the same HDD with at least 3 GiB free to compare default JSONL against binary with only the format changed. Both trials use the default 32 MiB rotation and 1 GiB retention, with the same competing writes and acceptance checks as `make performance-shared-hdd`. Each trial runs in a separate process so the two captures do not compete with each other. Both must pass. Keep the 4 MiB rotation and 128 MiB retention test as a separate check for frequent eviction.

Run `make performance-soak-hdd` for 30 million high-entropy frames in a single capture with a five-minute deadline. Allow 8 GiB free on the workspace drive. The competing file grows to 6.25 GiB over 400 syncs. This workload can cause significant I/O contention. The capture deadline also stops the competing writer. A filesystem call already in progress can still take longer to return. Once the worker observes cancellation it starts no further writes and gives no credit for a late sync. Every required sync must finish within the original budget.

Run `make performance-soak-defaults` to test 30 million frames each in JSONL and binary with default queue limits. Run `make performance-soak-defaults-buffered` separately to compare the opt-in 125,000-slot queue with its 128 MiB pending payload limit. Both commands keep 32 MiB segments, 1 GiB retention and the same 400 competing syncs per format. Allow 8 GiB free and about ten minutes per command. Both formats must pass. Use `-archive-buffered` to select this queue during live capture.

### Test a 1 GiB archive on a shared HDD

On the development host's rotational ext4 drive, both the default and buffered queues sustained both archive formats with a 16 GiB Linux memory ceiling and swap disabled. Each trial used 30 million high-entropy 1 KiB payloads over isolated loopback, 400 competing 16 MiB writes with sync and 399 live rewind queries. Every trial passed retained-history checks after reopening. The UI column shows the slower p95 for opening help and returning live.

| Queue | Format | Records/s including shutdown | Dropped | UI p95 | Complete rewind p95 |
| --- | --- | ---: | ---: | ---: | ---: |
| Default | JSONL | 104,977 | 0 | 16.70 ms | 6.90 ms |
| Default | Binary | 104,967 | 0 | 15.91 ms | 2.27 ms |
| Buffered | JSONL | 104,976 | 0 | 16.12 ms | 5.39 ms |
| Buffered | Binary | 104,972 | 0 | 17.33 ms | 1.84 ms |
| Buffered repeat | JSONL | 104,978 | 0 | 16.06 ms | 6.41 ms |
| Buffered repeat | Binary | 104,977 | 0 | 15.98 ms | 2.61 ms |

The default queue handled this workload. Test with the expected competing disk activity before choosing a queue. The buffered option gives a stalled writer more time to catch up and uses more memory when backlogged.

To reproduce, run from a checkout on the HDD with a user systemd session and cgroup v2 memory controls. Use a checkout path without spaces for this command.

```fish
make performance-soak-defaults WORKSPACE_EXEC="systemd-run --user --scope -p MemoryMax=16G -p MemorySwapMax=0 env -u GOTMPDIR TMPDIR=$PWD/internal"
make performance-soak-defaults-buffered WORKSPACE_EXEC="systemd-run --user --scope -p MemoryMax=16G -p MemorySwapMax=0 env -u GOTMPDIR TMPDIR=$PWD/internal"
```

The ceiling includes filesystem cache. Expired segments can leave the cache before reaching the platter. This measures rolling history and clean reopen on this host. It establishes neither a minimum RAM requirement nor power-loss durability. Under a 4 GiB ceiling with the same retention, even a 256 MiB Go runtime memory target left 1,431,182 JSONL and 185,682 binary records dropped in six million arrivals per format. Both queues filled while UI p95 stayed below 16 ms.

### Dedicated HDD control

Run `make performance-soak-dedicated` on Linux with a user systemd session, cgroup v2 memory controls and the loopback prerequisites above. Allow five minutes and 4 GiB of free HDD space. The test uses a 4 GiB memory ceiling with swap disabled, `-archive-binary -archive-buffered`, 1 GiB of rolling history and the default 32 MiB segments. Keep other disk activity low. This control omits the competing writer so you can measure its effect separately.

On the development HDD, the target acknowledged all 30 million frames at 104,974 frames/s including shutdown. Across 1,428 transitions each way, p95 was 65.76 ms to open the complete recent snapshot and 15.93 ms to return to live capture. All 399 rewind queries passed and the archive reopened with 871,184 consecutive frames. A later 30-million-frame trial without the competing writer lost 137,921 records when the queue filled and timed out opening a snapshot. Repeat the control before relying on a dedicated drive. Under the same memory ceiling with competing writes, binary lost 342,054 of six million frames in a separate shared trial. Test the shared workload before deploying on a busy drive.

At `4e84cd2` two more private loopback runs on the same rotational ext4 volume used the buffered queue and 1 GiB retention. Both received 30 million frames with zero sampled kernel and interface drops. The lower memory ceiling produced 439 incomplete snapshots, so it has no valid snapshot p95.

| Memory ceiling | Acknowledged records/s | Queue drops | Snapshot p95 | Device writes | Device busy / elapsed |
| --- | ---: | ---: | ---: | ---: | ---: |
| 4 GiB | 82,646 | 6,379,702 | Unavailable | 33.09 GB | 290.45 / 291 s |
| 16 GiB | 104,821 | 0 | 51.06 ms | 25.08 GB | 288.54 / 295 s |

Device counters span the entire command, including other host activity. The passing run wrote less than the 30.72 GB of incoming payload alone. Its rolling archive benefited from cache and expiration. Use the result to assess short-term rewind. It cannot establish sustained storage of every frame on disk. Repeat on the intended volume with the expected background activity.

### Full-stream disk comparison

A separate Linux experiment at `5db58fd` kept all six million 1 KiB UDP payloads and their metadata on the rotational HDD. It used private loopback, an 8 GiB binary archive cap, the buffered queue and no competing test writer. A temporary test build timed explicit file and directory syncs after shutdown. It verified the archived sequence separately after timing. Normal capture acknowledges batches after flushing to the operating system and checking retention.

| No-swap ceiling | Queue drops | Final sync | Acknowledged/s through sync | Snapshot p95 | Reopen |
| --- | ---: | ---: | ---: | ---: | --- |
| 4 GiB | 1,421,691 | 19.44 s | 57,754 | Incomplete | Gap at sequence 2,389,533 |
| 16 GiB | 0 | 16.64 s | 81,084 | 65.64 ms | All 6,000,000 verified |

At 16 GiB the archive occupied 7,360,666,798 bytes in 220 segments. Finishing within 60 seconds would require at least 122.68 MB/s of archive writes, before filesystem overhead. Input and interactions took 57.31 seconds. The full run through sync took 74.00 seconds. Neither trial met 100,000 frames/s through sync. Successful reopen after clean shutdown does not establish power-loss recovery.

### HDD writeback trials

At `4ae6ee3`, an unpaced sequential control wrote six million independent 1 KiB payloads to one file on the same rotational ext4 drive. Including file and directory sync, it sustained 127.26 MB/s at 4 GiB and 133.08 MB/s at 16 GiB. Every payload matched on reopen. This measures sequential writes alone. The 122.68 MB/s archive requirement leaves little margin for concurrent history reads, filesystem overhead or other disk activity.

The full-stream experiment above then used 512 MiB segments. Temporary Linux builds requested writeback for complete 8 MiB ranges with `SYNC_FILE_RANGE_WRITE`. The inline version issued requests from the writer. The background version coalesced ranges while one request was outstanding and waited before closing each segment. All versions retained the final file and directory sync in the timed interval.

| Writeback | Memory ceiling | Queue drops | Final sync | Acknowledged/s through sync | Incomplete snapshots of 285 |
| --- | ---: | ---: | ---: | ---: | ---: |
| OS default | 4 GiB | 1,485,578 | 9.271 s | 67,466 | 112 |
| OS default | 16 GiB | 0 | 8.874 s | 90,618 | 0 |
| Inline | 4 GiB | 169,791 | 0.188 s | 101,400 | 20 |
| Inline | 16 GiB | 0 | 0.197 s | 104,221 | 0 |
| Background | 4 GiB | 2,620,052 | 5.569 s | 52,262 | 138 |
| Background | 16 GiB | 2,354,552 | 1.418 s | 61,872 | 119 |
| Inline repeat | 16 GiB | 891,117 | 0.918 s | 86,885 | 105 |

Every trial failed at least one requirement. The first inline 16 GiB run verified all six million records on reopen with a 51.36 ms snapshot p95, but one of 158 live history reads missed its record. The repeat lost data despite spending under a second in final sync. Host I/O varied between trials. These results cannot isolate the effect of scheduling alone. Keep the existing writer and measure stalls during capture alongside disk contention before changing the writeback policy.

### Where the archive queue filled

Temporary Linux builds based on the same full-stream experiment added an atomic writer phase marker. Each queue rejection sampled the marker once. The following 4 GiB trials used 512 MiB segments, varying the size of each inline writeback request. All six million frames reached the capture pipeline in every run.

| Range | Acknowledged/s through sync | Queue drops | During writeback phase | Failed disk reads out of 158 | Snapshot p95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 MiB | 96,767 | 306,550 | 281,479 | 62 | Incomplete |
| 8 MiB | 101,549 | 0 | 0 | 0 | 82.55 ms |
| 8 MiB repeat | 103,527 | 0 | 0 | 1 | 66.29 ms |
| 32 MiB | 99,761 | 137,177 | 132,194 | 27 | Incomplete |

The writeback phase covers the range eligibility check, the Linux request when due and offset bookkeeping. It coincided with 91.8% and 96.4% of rejections at the two extremes. Retention checks coincided with 1,056 and 195 rejections respectively. These counters locate the writer when the queue filled. They cannot separate disk service time from scheduling delays or earlier backlog.

Both 8 MiB runs verified all six million frames on reopen. In the first, live rewind p95 reached 208.16 ms. In the repeat, live rewind p95 was 65.46 ms, but the first disk-only read of sample 48 missed the frame. Its live preview succeeded. A fast preview, an immediate disk read and recovery after shutdown exercise different guarantees. All three remain required.

### Disk activity during slow writeback

Three further 4 GiB trials measured the 8 MiB inline requests that took at least 50 ms. The Linux test sampled whole-device sector counters before and after each slow request. The last two trials also measured process storage reads from `/proc/self/io`. Device counters include other processes. Process counters can include read-ahead and use slightly wider sampling intervals. Their difference cannot identify other workloads precisely.

| Historical read path | Slow requests | Device reads | Process reads | Drops during slow requests | Total drops |
| --- | ---: | ---: | ---: | ---: | ---: |
| Full active segment | 241 | 1,281 MB | Unmeasured | 860,981 | 861,792 |
| Full active segment | 211 | 375 MB | 352 MB | 126,936 | 127,632 |
| Private active index experiment | 300 | 1.90 MB | 1.06 MB | 1,263,872 | 1,317,388 |

The longest request in the first trial took 1.43 seconds and overlapped 145,030 drops. Across 79 live point queries the longest measured commit lock wait was 52.90 ms. The slowest archive read took 344.34 ms after 0.55 ms of snapshot preparation. Live rewind p95 was 2.71 ms. A short p95 can coexist with a slow individual read and archive loss.

The experimental reader copied timestamp groups for the current segment under the writer lock. It avoided scanning the entire active segment for each historical point lookup. With OS-managed writeback instead, that reader still lost 1,300,040 frames and final sync took 12.91 seconds. Keep the full validation path for active files. Reducing read traffic alone did not establish reliable capture, and the experiment did not prove safety under external file changes.

### Binary record overhead

The standard binary archive used about 1,227 bytes per frame for the 1 KiB UDP workload. An isolated test build at `0be5d52` omitted a stored summary only when the packet fields reproduced it exactly. A flag in the checksummed body requested reconstruction on read. A separate experimental signature kept the format distinct. Focused race tests checked canonical, empty and custom summaries, frame bytes and timestamps.

The compact run retaining all six million records used 6,869,333,184 bytes, about 1,145 bytes per frame. That reduces the sustained disk requirement at 100,000 frames/s from 122.68 to 114.49 MB/s before filesystem overhead. These private loopback trials used the buffered queue and a 4 GiB no-swap ceiling. The 8 MiB column value denotes inline writeback requests. Every run included final file and directory sync.

| Encoding | Segment | Writeback | Acknowledged/s | Queue drops | Missed disk reads of 158 |
| --- | ---: | --- | ---: | ---: | ---: |
| Standard | 32 MiB | OS | 84,879 | 530,559 | 38 |
| Compact | 32 MiB | OS | 86,924 | 208,941 | 18 |
| Standard | 128 MiB | 8 MiB | 100,149 | 194,838 | 19 |
| Compact | 128 MiB | 8 MiB | 101,475 | 0 | 6 |
| Compact | 512 MiB | 8 MiB | 101,719 | 113,817 | 9 |

With compact 128 MiB segments, all six million payloads matched on reopen. Snapshot p95 was 65.67 ms, return p95 15.78 ms and live rewind p95 3.94 ms. Each failed disk snapshot preceded acknowledgment of the requested sequence. For example, query 49 required 3,675,001 records and the first snapshot covered 3,649,146. The backlog exceeded the disk query deadline by 25,855 records even though the live view could use pending frames.

Host activity varied between runs. The byte savings are measurable, but these trials cannot establish a reliable throughput gain. The experiment failed the disk gate and lacks compatibility with existing readers. The shipping binary format remains unchanged.

### Deferring writeback during backlog

A temporary Linux build based on `e1bd89d` used the existing binary format and buffered queue with a 4 GiB no-swap ceiling on the rotational ext4 HDD. Before each batch it sampled pending records. Below 3,072 pending records it requested asynchronous Linux writeback for at most one complete 8 MiB range after flushing. At or above that threshold it left writeback to the OS for the batch. A 129 MiB rotation threshold left room to request the sixteenth range before rotation. No queue capacity, disk sample interval or latency threshold changed.

| Trial | Frames | Acknowledged/s | Peak pending | Snapshot p95 | Return p95 | Live rewind p95 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Full archive through sync | 6,000,000 | 101,370 | 34,259 | 49.40 ms | 16.12 ms | 5.33 ms |
| Rolling | 6,000,000 | 104,837 | 46,539 | 49.42 ms | 16.14 ms | 1.36 ms |
| Rolling with competing writes | 6,000,000 | 104,732 | 40,974 | 50.04 ms | 16.89 ms | 2.23 ms |
| Rolling with competing writes | 30,000,000 | 104,978 | 43,336 | 49.35 ms | 16.12 ms | 2.30 ms |

All four trials passed the history checks with zero dropped or failed archive records. The full archive used an 8 GiB cap and verified every payload after reopening. Its timed shutdown included 1.92 seconds of file and directory sync. The rolling trials used a 1 GiB cap and timed normal shutdown. The longest run completed 400 competing synced writes, 1,428 transitions per view and 399 live rewind queries. Reopening verified the retained suffix from sequence 29,219,430 through 29,999,999.

Earlier tracing with compact summaries found consecutive 376 ms and 240 ms requests while the gap between received and acknowledged counts grew from 35,050 to 94,471 records. A disk query targets a packet 75,000 frames behind capture. Limiting optional requests when behind gives the writer time to catch up. The threshold and segment size remain experimental. The trials used private loopback on one host. Qualification still requires independent repetitions, error handling and platform checks before changing the shipping writer.

### Exact summaries in HDD mode

Only `-archive-hdd` enables the [summary flag](adr/0003-hdd-summaries.md). Six million UDP records occupied 6,869,334,615 bytes on the rotational ext4 workspace. That is about 1,145 bytes per frame, including the 1 KiB payload, link and network headers and archive fields. Record sizes depend on your traffic.

| Workload | Minimum sustained writes before filesystem overhead |
| --- | ---: |
| Payloads alone at 100,000/s | 102.40 MB/s |
| Ordinary binary records at 100,000/s | 122.68 MB/s |
| HDD records at 100,000/s | 114.49 MB/s |
| HDD records at the offered 105,000/s | 120.21 MB/s |
| HDD records at 100,000/s plus 400 competing 16 MiB writes in 300 seconds | 136.86 MB/s |

Average bandwidth alone cannot establish lossless operation. With 4 GiB and swap disabled, a single sequential file of the same size reached 146.79 MB/s through sync. All 6,552 blocks matched on reread, but one 1 MiB write took 10.40 seconds. Starting empty at 105,000 frames/s, the buffered queue fills in about 1.19 seconds for this traffic. The live disk readers need records no more than 75,000 arrivals behind input, about 714 ms.

| Six-million-frame run | Acknowledged/s through sync | Queue drops | Snapshot / live p95 | Final sync | Reopen |
| --- | ---: | ---: | --- | ---: | --- |
| Regular build | 76,620 | 568,005 | 8 snapshots incomplete | 6.87 s | First gap at 5,156,195 |
| With timing probes | 94,793 | 0 | 32.18 / 15.62 ms | 5.60 s | All records verified |

Both runs failed the 60-second gate. Whole-device writes averaged 89.41 and 109.96 MB/s through sync. The second run spent 37.73 seconds in writeback requests, 9.20 seconds in batch flushes and 3.91 seconds checking retention. One request took 595 ms while the queue grew from 11,911 to 74,528 frames. These runs took place during other host activity without the benchmark's competing writer.

The five-minute trial with the same writer reached 100,541 acknowledged records/s through sync. A single gap of 116,394 frames began at sequence 20,693,404. Seven snapshots were incomplete and eight live disk reads failed. The test rejected the run even though throughput exceeded 100,000/s.

Two later individual trials of `40e3003` on a WDC WD6003FZBX rotational drive with ext4 passed every check. Both used the buffered queue, a 4 GiB limit without swap and private loopback at 105,000 high-entropy UDP frames/s. Each trial verified all 30 million records after sync, passed 798 live archive reads and measured 1,428 transitions in each direction.

| Workload | Frames/s through sync | Snapshot p95 | Live p95 | Peak pending | Final sync |
| --- | ---: | ---: | ---: | ---: | ---: |
| Dedicated | 104,228 | 49.02 ms | 15.92 ms | 58,797 | 1.98 s |
| Shared, 400 of 400 competing syncs | 103,167 | 48.93 ms | 15.76 ms | 90,890 | 0.43 s |

Throughput varies with other disk activity. A separate six-million-frame trial at `5bd2a3d` replayed every frame at 100,325/s but failed one live read. Use the [full HDD check](#full-archive-on-a-linux-hdd) on the intended drive.

### Integrated HDD tests

On Linux with the loopback prerequisites and a user systemd session, run `make performance-hdd-writeback` for six million frames or `make performance-soak-writeback` for 30 million. Allow 8 GiB free for the longer run. Both use the 4 GiB no-swap scope, 1 GiB rolling cap, buffered queue, binary format and competing synced writes. The integrated writer rotates before a record crosses the segment threshold.

| Frames | Competing syncs | Acknowledged/s | Queue drops | Incomplete snapshots |
| ---: | ---: | ---: | ---: | ---: |
| 6,000,000 | 80/80 | 104,808 | 0 | 0/285 |
| 30,000,000 | 338/400 | 93,547 | 1,933,143 | 139/1,428 |
| 30,000,000 | 307/400 | 94,155 | 1,746,786 | 126/1,428 |

The short trial passed with snapshot p95 of 49.29 ms. Both longer trials failed. Whole-device counters in the repeat recorded 37.00 GB written and 298.45 seconds busy. Writing all records plus the competing file would total about 43.51 GB before filesystem overhead. Rolling eviction can remove dirty data before physical writeback, so the device count alone cannot measure archive loss.

The `40e3003` writer with compact summaries subsequently passed `make performance-soak-writeback` on the same rotational workspace. It acknowledged all 30 million records at 104,956/s through shutdown, completed 400/400 competing syncs and passed 798 live disk reads. Snapshot and live p95 were 33.80 and 17.18 ms. The first sample expired as required. Reopening the eight retained segments verified the last 935,735 frames in order under the 1 GiB cap. To verify every original frame after a final sync, use the full archive check below.

A separate temporary full-archive test retained all six million payloads and passed at 100,104 frames/s including 2.67 seconds of explicit final sync. Snapshot p95 was 49.21 ms. This single run does not establish sustained performance on a shared drive.

### Full archive on a Linux HDD

Run **`make performance-hdd-check`** with 48 GiB free in the checkout. It requires the private loopback setup and a user systemd session. It runs three capture trials and a separate export test in the order below, even with parallel Make jobs. Each has its own 4 GiB memory limit with swap disabled. Allow time for replay after each capture. The command stops at the first failure, including a skipped or missing test.

The combined check always requires rotational storage. Each capture checks the archive directory before opening the source or starting the competing writer. If Linux reports nonrotational storage or cannot identify the device, the trial fails. The export test uses the same workspace drive after the first capture.

To investigate a failure, run the corresponding command below. To compare storage devices, omit `REQUIRE_ROTATIONAL=true` on an individual capture command. The flag accepts only `true` and `false`. The standalone export command measures the workspace drive without identifying its medium.

| Command | Frames | Free workspace space |
| --- | ---: | ---: |
| `make performance-hdd-full REQUIRE_ROTATIONAL=true` | 6 million | 9 GiB |
| `make performance-export-load` | 100 exports of 1,000 frames each | 10 MiB |
| `make performance-soak-hdd-full REQUIRE_ROTATIONAL=true` | 30 million | 41 GiB |
| `make performance-soak-hdd-shared-full REQUIRE_ROTATIONAL=true` | 30 million plus 400 competing syncs | 48 GiB |

The export test must finish 100 consecutive PCAPNG files, including a sync on each, within ten seconds. This uncached run measures the drive independently of `make mutation-bounded`, which leaves test fixtures in the usual temporary directory and places Go build files in `/var/tmp`. Both gates must pass.

All three capture trials must sustain at least 100,000 frames/s through shutdown and final sync, lose no frames and keep p95 response under 100 ms for both opening the recent snapshot and returning to live view. Every sampled history read must find the requested record, every frame must match on replay and the shared trial must finish every competing sync on time. Preserve the full output from one invocation.

The retention check compares the writer’s byte count with the sum of the segment sizes. A disagreement indicates an accounting or file change. If the counts agree, the report gives the allowed range when the total is too small or too large. Full captures require at least 6,144,000,000 or 30,720,000,000 bytes for the payloads alone. Check queue losses and the first missing sequence on replay even when both counts agree.

Before the separate export step was added, one `make -j8 performance-hdd-check` run with the `40e3003` writer on a WDC WD6003FZBX and ext4 passed all three captures. Each used 1 KiB high-entropy UDP payloads, private Linux loopback, a 140 × 40 terminal, buffered binary HDD mode and a 4 GiB memory limit without swap.

| Workload | Frames/s through sync | Snapshot p95 | Live p95 | Live disk reads | Final sync |
| --- | ---: | ---: | ---: | ---: | ---: |
| 6 million dedicated | 103,436 | 32.42 ms | 15.86 ms | 158/158 | 0.72 s |
| 30 million dedicated | 104,366 | 48.85 ms | 15.76 ms | 798/798 | 1.58 s |
| 30 million shared | 101,851 | 48.96 ms | 15.81 ms | 798/798 | 0.61 s |

All 66 million frames matched on replay with zero reported kernel, device or archive drops. The shared workload completed all 400 competing 16 MiB syncs by 293.89 seconds. These results apply to this drive and workload. Separate trials [missed deadlines or lost records](#exact-summaries-in-hdd-mode) under heavier I/O stalls.

With earlier writeback near segment rotation, a second combined check on the same drive verified all 66 million records. Rates were 102,412, 104,327 and 103,335 frames/s respectively. The slowest snapshot p95 was 48.96 ms. All 1,754 disk reads and 400 competing syncs passed. A separate 30-million-frame rolling trial acknowledged 104,931 frames/s and verified the last 935,727 frames under the 1 GiB cap.

The log names the Linux block device, reports the kernel's rotational flag and shows average read and write rates in decimal MB/s. The runner samples [completed 512-byte sectors](https://docs.kernel.org/block/stat.html) before input and after final sync, excluding replay. For a partition it samples the parent disk. The figures include other users of that disk. They cannot establish the bandwidth available to tcpview alone. Check the physical backing separately for virtual or layered storage.

Run `make performance-hdd-full` with the same private loopback and user systemd prerequisites. Allow at least 9 GiB free on the workspace drive. The test uses the buffered binary HDD writer with an 8 GiB retention cap under a 4 GiB no-swap ceiling. It sends six million high-entropy 1 KiB UDP payloads without a competing test writer. It performs 79 live rewind queries and 158 independent disk reads. The first sample must remain available. The rolling targets still require eviction.

The 60-second budget includes input, terminal interactions, shutdown and an explicit sync of every segment followed by the directory. The final sync time is part of shutdown. A separate untimed reopen checks every payload in order from zero through 5,999,999. A contiguous suffix fails. Allow several minutes for verification. These extra syncs apply to the benchmark only.

| Run | Frames/s through sync | Snapshot p95 | Shutdown including sync | Reopened |
| --- | ---: | ---: | ---: | ---: |
| First | 94,013 | 105.64 ms | 6.45 s | 6,000,000 |
| Repeat | 88,541 | 49.20 ms | 10.45 s | 6,000,000 |
| Final runner | 98,980 | 49.21 ms | 3.44 s | 6,000,000 |

All three runs missed throughput with zero queue drops and zero failed writes. The repeat spent 6.06 seconds in final sync and the final runner spent 2.72 seconds. A separate shared rolling trial lost 147,262 frames and failed retained sequence verification. Run both targets when evaluating a change to scheduling or retention.

### USB HDD sizing

The input rate and the rate through final sync answer different questions. On one rotational USB 3 HDD using exFAT, tcpview accepted six million 1 KiB UDP payloads in 57.35 seconds. It reopened all six million frames. Snapshot and live response p95 were 48.88 and 16.15 ms. The file and directory sync took 25.08 seconds of the 27.84-second shutdown. The resulting 70,425 frames/s **failed** the 100,000 frames/s target. The separate 100 synced exports took 1.15 seconds.

On this drive, writing just the 6.144 GB of payloads to one file and syncing it took 70.47 seconds, or 87.19 MB/s. The raw payloads alone require 102.4 MB/s. The measured binary HDD archive requires 114.49 MB/s before filesystem overhead and competing writes. Allow headroom for those writes, syncs and other programs. A USB link speed or a fast return from a buffered write cannot establish that the disk can sustain the load. Run the full check on the intended HDD.

### What full replay checks

The full HDD targets check each generated UDP payload and its sequence number. They also compare SHA-256 digests of ordered JSON records, computed as live frames arrive and again during replay. This covers the complete raw frame including link headers, timestamps, addresses, ports, interface, protocol, summary, length and link metadata. The synthetic fixture uses UTF-8 text and no offline-only fields. The benchmark keeps a running digest instead of saving a second capture. The comparison does not change the archive format.

The three missed runs above predate the digest. A separate six-million-frame control using tmpfs with a 12 GiB no-swap limit verified matching digests at 104,814 frames/s. The 4 GiB rotational HDD trial rejected 1,177,669 frames and stopped replay at sequence 1,804,115. Two subsequent runs at `2ed4c31` passed the same one-minute deadline with digest verification on rotational ext4 under 4 GiB without swap.

| Trial | Frames/s through sync | Capture through sync | Final sync | Snapshot p95 | Live p95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| First | 102,106 | 58.76 s | 1.50 s | 49.15 ms | 15.90 ms |
| Repeat | 102,916 | 58.30 s | 1.05 s | 49.13 ms | 15.88 ms |

Both private loopback trials used the buffered queue without a competing test writer. Each completed 285 transitions per view and 79 rewind queries, with zero drops, failed writes or pending records. Replay verified all six million records across 55 segments per trial. The slower trial had 1.24 seconds to spare before the sync deadline.

### Full five-minute HDD replay

Run `make performance-soak-hdd-full` with the same Linux prerequisites and at least 41 GiB free on the workspace drive. The test keeps the entire stream under a 40 GiB archive cap with a 4 GiB memory limit and no swap. It generates 30 million 1 KiB UDP payloads over private loopback without a competing test writer. The capture, terminal interactions, shutdown and final file and directory sync must finish within five minutes. The 20-minute process budget also covers sequential replay, which checks each payload in order. A shorter build or a missing buffered queue fails the trial.

On this rotational ext4 drive the first run retained 36,803,334,018 bytes across 273 segments. All 30 million records were acknowledged and verified after reopening. Capture through sync took 286.63 seconds (104,666 frames/s) including 803 ms of final sync. Across 1,428 transitions per view the snapshot p95 was 65.71 ms and live p95 was 15.98 ms. All 399 rewind queries passed. The entire test took 692 seconds. This measures a single host with synthetic traffic. Shared-drive rolling trials exercise competing writes and eviction separately.

At `9e589be`, the same control passed with live record digest verification. All 30 million records reopened across 273 segments (36,803,329,060 bytes). Capture through shutdown took 288.07 seconds at 104,142 frames/s with zero drops, failures or pending records. Final sync took 2.22 seconds. The queue peaked at 72,327 frames. Across 1,428 transitions per view, snapshot p95 was 65.68 ms and live p95 was 15.85 ms. All 399 rewind queries completed with p95 of 16.00 ms. The full test including replay took 743.94 seconds. Linux reported system-wide I/O pressure before launch (60-second some average of 52.22%). This does not quantify contention on the archive device.

With the 12,000-frame catch-up threshold at `a589d70`, the buffered queue sustained 104,400 frames/s through shutdown and final sync on rotational ext4. All 30 million records were acknowledged and verified after reopening 273 segments (36,803,330,032 bytes). No records were dropped, failed or left pending. The queue peaked at 63,715 frames. Across 1,428 transitions per view, snapshot p95 was 65.78 ms and live p95 was 15.97 ms. All 399 rewind queries completed with p95 of 15.99 ms. Final sync took 1.51 seconds. The full trial including replay took 746.97 seconds. This private loopback run measures the local capture and archive path. Physical NIC performance remains unverified.

### Full replay on a shared HDD

Use `make performance-soak-hdd-shared-full` with the same Linux setup and at least 48 GiB free on the workspace drive. In addition to full five-minute capture and replay, a second file on that filesystem receives 400 writes of 16 MiB, each followed by a sync. The runner checks both the number of completed syncs and the final 6,710,886,400-byte file size. The five-minute budget includes the competing worker and the archive’s final sync. Both reads at each of 399 history queries must find the requested frame in the archive during capture. Replay cannot compensate for a missed read.

| Writeback request | Acknowledged/s through sync | Queue drops | Missed reads | Snapshot p95 | Reopen |
| --- | ---: | ---: | ---: | ---: | --- |
| Existing 8 MiB | 91,606 | 2,598,278 | 190 of 798 | 159 incomplete | First gap at 16,137,234 |
| Temporary 16 MiB | 100,086 | 0 | 12 of 798 | 49.11 ms | All 30 million verified |

Both trials completed all competing syncs and failed the combined gate. The temporary build retained the 32 MiB threshold for deferred ranges. Its 12 missed reads were 46 to 15,358 acknowledgments short at snapshot time. The first needed 5,475,001 acknowledgments and saw 5,459,643. These sequential measurements on one rotational HDD do not isolate the effect of request size. The writer still uses 8 MiB requests.

Combining 16 MiB requests with the temporary compact summary encoding also failed. The shared trial acknowledged 28,062,411 frames in 32,128,342,590 bytes, about 1,145 bytes per record. It dropped 1,937,589 frames, missed 209 reads and completed 372 competing syncs. At this size, writing all 30 million frames plus the competing file within 300 seconds would require about 136.86 MB/s before filesystem overhead. The current binary format requires about 145.05 MB/s for the same workload.

The shared repeat at `5077a7f` used the same executable source as the passing full HDD control at `9e589be`. It acknowledged 27,808,142 frames at 93,471/s through shutdown. All 400 competing syncs finished, including 60 after input verification. The queue rejected 2,191,858 frames because it was full. No writes failed and the last libpcap sample reported zero drops. Replay found the first gap at sequence 13,806,689. With 135 of 1,428 snapshots incomplete, snapshot p95 was unavailable.

Of 798 disk reads, 149 missed. The first miss targeted sequence 13,500,000 with zero drops and 89,433 pending. Only 13,485,209 records had been acknowledged at that snapshot. By query 326 the drop counter had reached its final value. Between queries 180 and 326 the writer acknowledged about 85,450 records/s over 104 seconds. This interval spans multiple rotations. A larger queue alone cannot make a pending record visible on disk.

### Shared HDD writeback threshold

The Linux binary HDD writer defers catch-up writeback at 12,000 pending frames. This leaves space for 63,000 arrivals before a 75,000-frame history sample falls behind, about 600 ms at the offered 105,000 frames/s. The regular threshold remains 3,072 frames. The [current policy](capture.md#retention) also allows catch-up near segment rotation.

The writer checks the queue immediately before each eligible submission. Capture can continue during a file flush. In a six-million-frame diagnostic on `c92d57c`, ten requests crossed a pressure limit between the start of the batch and the end of the flush. The longest of those requests took 227 ms.

These trials used the updated writer with no tracing, the existing binary format, a 4 GiB no-swap ceiling and `REQUIRE_ROTATIONAL=true`. The workspace was on the Linux ext4 partition sda4 of a WDC WD6003FZBX. Each input was a numbered 1 KiB UDP payload sent over private loopback. All three archives reopened with matching ordered digests, zero drops and two successful disk reads per history sample.

| Frames | Competing syncs | Frames/s through sync | Snapshot / live p95 | Whole-drive writes | Result |
| ---: | ---: | ---: | ---: | ---: | --- |
| 6 million | None | 103,787 | 49.74 / 17.18 ms | 128.59 MB/s | Passed |
| 30 million | None | 104,432 | 48.80 / 15.65 ms | 128.72 MB/s | Passed |
| 30 million | 330 of 400 | 99,725 | 49.35 / 16.42 ms | 141.85 MB/s | Missed throughput and competing syncs |

The shared trial required 36.80 GB of archive records and 6.71 GB of competing writes in 300 seconds. Together they require at least 145.05 MB/s before filesystem overhead. The queue drained without loss, but the final sync ended 826 ms past the deadline. The benchmark still requires all 400 competing syncs.

A temporary trace at `0b81673` measured 1,250 batches lasting at least 5 ms. Of their 143.31 seconds, writeback accounted for 132.53 seconds and file writes for 9.57 seconds. Rotation took 0.35 seconds including any writes during rotation. The longest writeback took 558 ms with 19,812 pending frames. The next history snapshot missed sequence 16,050,000 with 16,043,546 records acknowledged.

| Pending threshold | Frames/s through shutdown | Peak pending | Successful reads | Snapshot / live p95 |
| --- | ---: | ---: | ---: | ---: |
| 24,000 traced | 102,197 | 84,836 | 797/798 | 49.01 / 15.75 ms |
| 12,000 traced | 101,475 | 54,034 | 798/798 | 49.13 / 15.87 ms |
| 12,000 without tracing | 100,963 | 74,016 | 798/798 | 49.12 / 15.87 ms |

All three trials completed 400 competing syncs and verified 30 million records after reopening. The uninstrumented trial finished capture and shutdown in 297.14 seconds with 668 ms of final sync. Less than 1% throughput margin remains. These sequential trials on one drive cannot establish repeatability under varying host load.

Two sequential runs at `9f5f9f7` used the committed writer without instrumentation on the same rotational ext4 drive. Each acknowledged 30 million frames with zero drops or failures and completed 400 competing syncs under 4 GiB without swap.

| Run | Frames/s through shutdown | Peak pending | Snapshot / live p95 | Rewind p95 | Verified after reopening |
| --- | ---: | ---: | ---: | ---: | --- |
| `make performance-soak-writeback` | 104,977 | 31,143 | 49.41 / 16.14 ms | 1.84 ms | 780,837 retained records in 8 segments |
| `make performance-soak-hdd-shared-full` | 100,249 | 53,799 | 49.32 / 16.06 ms | 15.17 ms | All 30 million records in 273 segments |

The rolling run retained sequences 29,219,163 through 29,999,999 under the 1 GiB cap. In the full run, 332 competing syncs had finished when input verification ended at 285.72 seconds. The remaining 68 finished by 298.82 seconds. Shutdown brought the total to 299.26 seconds, leaving 0.74 seconds of the five-minute budget. The separate readback brought total test time to 767.38 seconds.

### Retention scans in a full archive

At `a1bcc08` a sequential control on the same rotational ext4 drive wrote six million synthetic 1,227-byte records in one file. With a 4 GiB memory ceiling and no swap, writing took 37.99 seconds and file and directory sync took 6.33 seconds. All records matched on reread. The resulting 166.11 MB/s measures a single sequential stream. The six-million-frame capture with full digest verification then passed at 101,711 frames/s through sync and 66.49 ms snapshot p95.

The five-minute shared run creates around 273 segments. The writer previously allocated another file list on every batch above 33 entries. It now reuses up to 512 slots, still refreshing sizes on each scan. Larger directories are scanned fully without retaining the oversized list. Reader snapshots keep separate storage.

| 273-file writer scan | Median time | Allocated per scan | Allocations |
| --- | ---: | ---: | ---: |
| Before | 680 µs | 132,682 bytes | 1,108 |
| With reuse | 465 µs | 68,986 bytes | 834 |

These are medians of three workspace runs of the 273-file case in `make benchmark-retention-workspace`. A separate temporary benchmark with 100,000 frames in an active segment measured 43.23 ms for a fresh all-session point lookup and 0.21 ms for a session-indexed lookup. All-session readers still scan unsealed files when they lack verified bounds.

| Shared full replay | Acknowledged/s | Queue drops | Missed reads | Competing syncs | Digest |
| --- | ---: | ---: | ---: | ---: | --- |
| Before | 95,172 | 1,277,224 | 90 | 323/400 | Replay stopped at first gap |
| With reuse | 99,753 | 0 | 6 | 345/400 | All 30 million matched |

Both shared trials failed. With reuse, snapshot p95 was 49.99 ms and live p95 was 17.14 ms. Each missed read preceded acknowledgment of the requested frame. Host activity varied between trials, so these results cannot isolate the effect of the allocation change on losses.

### Linux directory scan experiment

A temporary Linux build at `8bf35f7` compared the writer’s `os.Root.Lstat` calls with `Fstatat` on the open archive directory. The prototype checked each basename and used `AT_SYMLINK_NOFOLLOW`. Both builds refreshed sizes on every batch. The table gives medians of three `BenchmarkRetentionWriter` runs per size on the workspace filesystem.

| Entries | Original scan | Prototype scan | Original allocations | Prototype allocations |
| ---: | ---: | ---: | ---: | ---: |
| 32 | 80 µs | 53 µs | 111 | 52 |
| 273 | 572 µs | 303 µs | 834 | 293 |
| 1,024 | 2,617 µs | 1,889 µs | 4,112 | 2,069 |

At 273 entries, allocated bytes per scan fell from 68,826 to 7,876. The prototype passed the focused archive and retention race tests. Shared full replay failed at 99,597 acknowledged records/s. It dropped 55,903 frames, missed 14 disk reads and completed 385 of 400 competing syncs. Five incomplete snapshots prevented a valid p95 measurement. The first missing sequence was 10,133,502.

The [Linux storage adapter](adr/0004-store-system-imports.md) now checks each candidate by basename on an open directory and reads the current size and type. It never follows a final symlink. Snapshot readers continue to capture file identities.

The following medians compare `8c4f5f0` with the integrated adapter on the same ext4 workspace HDD. Each column comes from three runs of `make benchmark-retention-workspace` with 32 workers. Byte and allocation counts are per writer scan.

| Files | Before | After | Bytes before | Bytes after | Allocations before | Allocations after |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 32 | 77 µs | 70 µs | 10,364 | 3,430 | 123 | 64 |
| 273 | 499 µs | 357 µs | 70,134 | 9,214 | 846 | 305 |
| 1,024 | 2,252 µs | 2,322 µs | 510,463 | 281,359 | 4,124 | 2,081 |

At 273 files, allocated bytes fell by 87% and the median scan dropped from 499 to 357 µs. At 1,024 files, allocations fell but median time rose 3%. Host activity varied. These checks cover directory inspection alone. Lossless capture still requires the full HDD workload through final sync and replay.

### Active binary history lookups

Run `make benchmark-history` to compare a fresh all-session point lookup with an indexed session lookup over 100,000 frames in an unsealed file. The all-session reader checks each record, including checksums and field lengths. It now reuses a parsed calendar second only when both the timestamp prefix and time zone match. It validates every fractional digit, including those beyond nanosecond precision. A different clock prefix or zone goes through Go’s timestamp parser. The cache belongs to one scan.

In three workspace samples the median time for a fresh all-session lookup fell from 40.69 ms at `183ced6` to 31.24 ms. A separate run of the repository benchmark measured 37.40 ms for all sessions and 0.23 ms for the session index.

The shared full HDD trial verified all 30 million records and their live digest with zero drops. Snapshot p95 was 50.19 ms and live p95 was 17.19 ms. The trial failed at 98,209 frames/s through shutdown with 366 of 400 competing syncs. Seven of 798 disk reads preceded acknowledgment by 159 to 27,967 records. Faster decoding cannot make an uncommitted record available in an earlier disk snapshot.

### Rewind across binary segments

`make benchmark-history` also reads 50,000 archived frames with 1 KiB of data each across two segments. One case has tied timestamps and repeated summaries. The other advances by 10 µs and changes every summary. Both check the first and last frame on each read.

A single query can reserve space for up to 65,536 matching rows across indexed binary segments. At 2,048 rows or more, the reservation requires at least two contributing segments and complete groups. Each worker owns a separate slice. Missing bounds, large windows and partial groups still use the ordinary read path. Each decoder can reuse identical interface names, protocols and summaries after comparing every byte. It checks all records again on each query.

| 50,000 rows | Before | Shared result and labels | Allocated per read, before → after |
| --- | ---: | ---: | ---: |
| Tied | 19.99 ms | 18.65 ms | 75.61 → 65.21 MB |
| Advancing | 17.41 ms | 17.93 ms | 75.88 → 66.01 MB |

These are medians of four local samples per version. The advancing case used less memory and took slightly longer. In four separate live terminal trials per version, median rewind p95 fell from 57.95 to 33.55 ms. Each trial included 20 scheduled rewind and return pairs during a million incoming frames. Run `make performance-rewind` to measure the full key-to-display delay.

### Shared HDD queue exhaustion

A temporary build based on `af6b878` issued 16 MiB requests only below 3,072 pending records, even when 32 MiB remained unsubmitted. The shared full replay failed. It completed 352 of 400 competing syncs, missed 18 of 798 disk reads and lost 124,608 records at the queue. The trace timed writer phases lasting at least 20 ms and recorded queue depth at batch entry.

| Phase | Elapsed | Pending at entry | Already acknowledged |
| --- | ---: | ---: | ---: |
| Writeback submission | 1,230 ms | 3,002 | 536,179 |
| Batch flush | 2,077 ms | 24,594 | 3,420,825 |

The first missing sequence was 661,307, exactly 536,179 plus the 125,000 waiting slots and 128 in-flight records. The next stored sequence was 668,194. This 6,887-frame gap and the longest rejection run of 117,721 frames account for every drop. At the offered 105,000 frames/s, the flush interval alone spans roughly 218,000 arrivals. Even an empty buffered queue cannot absorb that interval.

Run `make performance-stall` to reproduce individual and clustered stalls with the race detector. Linux CI requires all three groups to pass. They use the measured arrival and rejection counts, with full and partial batches held until the test releases them. Checks include a preview 75,000 frames back, exact gap boundaries, ordering after recovery and full release of queued bytes.

The budget and recovery cases give each arrival independent storage. In the burst simulation each case reuses its own 256 read-only payloads, one per repeating marker. Each arrival still has its own timestamp and incurs the full queue charge. To measure retention with independently filled payloads, use `make performance-stall-reopen` and `make performance-stall-live`. Sustained disk throughput and immediate disk history availability remain separate requirements.

### Limiting deferred HDD writeback

At `6fa925d`, a traced full run rotated or closed 41 of 55 segments with at least one complete 8 MiB range outside the writer’s explicit writeback requests. Those ranges totaled 3.42 GB including partial tails. The OS could already have written some of those bytes. The memory cgroup reported 498 MB dirty at the last close. Final sync took 4.28 seconds. Submitting the entire remainder during rotation reduced sync to 0.21 seconds but dropped 182,525 frames. That strategy was discarded.

The earlier experimental profile kept requests at 8 MiB. With four or more complete ranges outstanding, the writer could submit one range below 24,000 pending frames. Otherwise it kept the 3,072-frame threshold. The corresponding traced trial left 10 segments with a full unsubmitted range and 172 MB dirty at the last close. The queue itself retains the same frame and payload limits.

| Full six-million-frame trial | Frames/s through sync | Snapshot p95 | Final sync | Result |
| --- | ---: | ---: | ---: | --- |
| Traced prototype | 100,423 | 82.65 ms | 2.47 s | Passed |
| Prototype | 95,333 | 49.35 ms | 4.35 s | Missed throughput |
| Prototype repeat | 100,567 | 49.83 ms | 0.98 s | Passed |
| Integrated | 103,411 | 65.78 ms | 0.78 s | Passed |

All four trials reopened every payload. Under rolling retention with 400 competing syncs, the prototype passed at 104,931 frames/s. The integrated 30-million-frame run acknowledged 100,797 records/s but dropped 265,021 frames and missed 19 of 798 disk reads. The first miss occurred with 83,502 frames pending and no reported drops yet. The scheduling change remains experimental. These runs do not establish reliable shared-drive performance.

### Full retention under writeback stalls

At `9c31c1c`, temporary Linux overlays timed `make performance-hdd-full` on rotational ext4 with 4 GiB and no swap. Each run targeted six million private loopback frames, with no competing test writer. The final file and directory barriers and complete replay checks stayed enabled. Host I/O varied. All four trials failed a required gate.

| Trial | Records acknowledged | Frames/s through shutdown | Final sync | Failure |
| --- | ---: | ---: | ---: | --- |
| Current writer with timing probes | 6,000,000 | 94,871 | 3.80 s | Exceeded 60 seconds. All records verified on reopen |
| Sync one completed segment in the background when idle | 4,645,438 | 68,815 | 6.48 s | 1,354,562 queue drops and 63 missed history reads |
| One outstanding 8 MiB range request, joined before rotation | Incomplete | Unavailable | Unavailable | 987 kernel drops and terminal timeout |
| Same range experiment with a 32 MiB capture buffer | 5,907,142 | 92,404 | 6.58 s | 92,858 queue drops, five incomplete snapshots and six missed reads |

For the current writer, 246 batches took at least 5 ms. Their elapsed time totaled 37.02 seconds, including 35.64 seconds in range submission. At rotation or close, 42 of 55 segments had at least one full 8 MiB range outside explicit writeback. The 3.89 GB outside those requests may include bytes already written by Linux.

In the last experiment, one buffered file flush blocked for 2.08 seconds. At the 105,000 frames/s input rate, that interval can bring about 218,400 frames into a queue with capacity for 125,000 waiting frames plus 128 in flight. The kernel reported no drops in that trial. Enlarging the capture buffer alone cannot protect the archive from a stall of that duration. No experimental changes were adopted.

### HDD throughput during full retention

At `0da1c01`, temporary probes sampled whole-drive counters from `/sys/block/sda/stat` and the benchmark cgroup's dirty and writeback bytes. The counters include other disk users. Samples cover the first batch through close entry, before the final sync. Rates use decimal MB.

| Capture buffer | Disk writes | Disk busy | Peak dirty + writeback | Pending at close | Final sync | Result through sync |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| 16 MiB | 123.99 MB/s | 92.96% | 758 MB | 520 MB | 4.08 s | 96,759 frames/s, all six million verified |
| 32 MiB | 119.46 MB/s | 99.99% | 780 MB | 427 MB | 3.85 s | 92,610 frames/s, 82,009 queue drops and 20 missed reads |

The first archive required 7,360,669,356 bytes, or 122.68 MB/s through sync to finish within 60 seconds. During the 371 ms interval containing the longest buffered flush (312 ms), the disk wrote at 17.25 MB/s. The longest range submission (546 ms) fell in a 557 ms interval at 30.13 MB/s. Snapshot and live p95 passed at 48.91 and 15.88 ms. Shutdown brought elapsed time to 62.01 seconds.

A separate placement run lost 1,883 frames in the kernel before sync. Moving the extent inspection to cleanup in the 32 MiB run showed 182 extents across 54 files. Only 16 files occupied a single extent. This shows fragmented placement, but cannot isolate its cost from other drive traffic. The larger capture buffer still failed the loss gate.

### Queue growth during HDD capture

Temporary probes at `1c22452` sampled the archive queue, cgroup dirty and writeback bytes, process I/O and whole-drive counters on rotational ext4. The full-retention control received all six million frames but rejected 196,330 at the queue. The first history miss occurred near sequence 4,800,000, with 75,737 pending and no drops yet. The first sampled full waiting queue occurred at 47.67 seconds. In total, 21 of 158 reads failed.

Between the first samples after seconds 37 and 47 the drive wrote 1,141.59 MB in 10.02 seconds and reported no reads. The process accounted for 1,186.98 MB of new writes. Dirty and writeback bytes grew by 417.32 MB, giving an estimated 76.8 MB/s of capture data reaching disk. This estimate depends on asynchronous counter updates. The host exposed no per-cgroup `io.stat`, so the 37.1 MB/s difference from whole-drive throughput cannot be attributed to a specific process. The largest range submission took 476 ms and the longest batch flush took 372 ms.

A temporary Linux build reserved each 129 MiB segment with `FALLOC_FL_KEEP_SIZE` before binding its index. It retained all existing history, replay, sync and latency checks. Only 14 of 55 segments were contiguous in the traced trial.

| Build | Frames offered | Result |
| --- | ---: | --- |
| Traced control, 16 MiB capture buffer | 6,000,000 | 91,880 acknowledged/s, queue loss and incomplete replay |
| Traced reservation, 16 MiB | 6,000,000 | Passed at 100,242/s, snapshot p95 49.08 ms, all frames verified |
| Reservation, 16 MiB | 6,000,000 scheduled | One kernel drop and a terminal timeout after 278,009 received |
| Reservation, 32 MiB | 6,000,000 | Passed at 101,961/s, snapshot p95 51.04 ms, all frames verified |
| Reservation, 32 MiB | 30,000,000 scheduled | Zero reported kernel drops, 2,259,713 queue drops and a terminal timeout on response 1,427. No full replay result |

The five-minute trial rejected the combined change. The production writer and capture buffer remain unchanged.

### Rotating sequential writes and ordered writeback

At `287adc5`, three temporary controls wrote 878 aligned 8 MiB blocks to 55 private files on rotational ext4 (`/dev/sda4`). Each file held up to 128 MiB. All ran under 4 GiB without swap and verified every block on reread against the original 16-block random pattern. Rates include file and directory sync. Single-outstanding trials copied each block into an aligned buffer. The two-outstanding trial reused aligned buffers and joined outstanding writes at rotation. No capture, indexing, history queries or competing workload generator ran in these controls.

| Control | MB/s | Write p95 | Longest write | Final sync |
| --- | ---: | ---: | ---: | ---: |
| Buffered | 132.74 | 71.62 ms | 14.355 s | 17.16 s |
| Direct, one outstanding | 122.85 | 134.15 ms | 282 ms | 0.56 s |
| Direct, two outstanding | 124.22 | 225.05 ms | 613 ms | 3.11 s |

The ordinary binary archive needs about 122.68 MB/s through sync at 100,000 frames/s and 128.82 MB/s at the 105,000 frames/s offered rate. Both direct runs fell below the offered rate. The buffered run exceeded it on average but its longest write exceeded the buffered capture queue's roughly 1.19 seconds of capacity. These single trials include varying host traffic and cannot establish a drive limit.

Two temporary builds ran `make performance-hdd-full` with one worker processing completed 8 MiB ranges and segment closes in order across rotations. Each retained the 125,000-frame waiting queue, 128 in flight and the full six-million-frame requirement. Both filled the 30-entry work queue, reported zero kernel drops and failed replay at a sequence gap.

| Worker operation | Acknowledged/s | Queue drops | Missed history reads out of 158 | Worker drain | Final sync |
| --- | ---: | ---: | ---: | ---: | ---: |
| Submit range | 64,097 | 1,766,919 | 113 | 4.52 s | 1.59 s |
| Wait before and after submission | 73,010 | 1,456,681 | 116 | 2.18 s | 0.59 s |

Reject both worker variants. Their shorter final sync times reflect less archived data and additional time draining work during shutdown. Neither result supports changing the production writer.

### Writeback request size

At `8aef947`, three consecutive `make performance-hdd-full` runs held the catch-up threshold at 32 MiB, rotation at 129 MiB and memory at 4 GiB without swap. Temporary Go overlays changed only request size and the equivalent number of requests at the catch-up threshold.

| Request | Acknowledged/s through sync | Final sync | Queue drops | Incomplete snapshots out of 285 | Reopen |
| --- | ---: | ---: | ---: | ---: | --- |
| 16 MiB | 85,620 | 4.64 s | 404,866 | 24 | First gap at sequence 2,162,966 |
| 4 MiB | 87,731 | 4.95 s | 271,041 | 31 | First gap at sequence 3,434,173 |
| 8 MiB control | 88,971 | 9.00 s | 0 | 0 | All 6,000,000 verified |

All three failed the 60-second gate with zero reported kernel drops. Both alternatives filled the queue and wrote less data, so their shorter sync times do not establish an improvement. The control passed snapshot and live p95 at 65.68 and 16.57 ms. Input and interactions took 57.52 seconds, leaving 2.48 seconds for shutdown, which took 9.92 seconds. Keep the 8 MiB setting. One trial per size cannot establish a stable ranking under varying drive load.

### Binary timestamps and reproducible summaries

At `fc4fb76`, a temporary format with a distinct signature used Go binary timestamps and a checksummed flag for summaries matching `Packet.String()` exactly. It stored other summaries verbatim. Two `make performance-hdd-full` trials retained the 129 MiB rotation threshold and 8 MiB writeback requests. Both verified six million live and reopened records with zero drops under the 4 GiB memory limit.

| Trial | Bytes | Frames/s through sync | Snapshot / live p95 | Final sync | Overall |
| --- | ---: | ---: | ---: | ---: | --- |
| First | 6,750,000,000 | 100,505 | 83.12 / 17.90 ms | 1.46 s | Passed in 59.70 s |
| Repeat | 6,750,000,000 | 94,626 | 82.61 / 18.77 ms | 3.81 s | Failed in 63.41 s |

Each frame took 1,125 bytes on this workload, lowering the archive bandwidth requirement to 112.5 MB/s. The repeat spent 6.17 seconds shutting down, including 2.36 seconds outside final sync. A diagnostic run with an 8 GiB segment threshold lost 797,940 frames at the queue and failed the rotation assertion. Removing rotation did not prevent stalls.

The experimental timestamp format did not reliably meet the deadline. The [HDD summary flag](#exact-summaries-in-hdd-mode) keeps the existing timestamp field and has separate compatibility tests.

### Shared HDD writer timing

Three consecutive runs of `make performance-soak-writeback` at `9c26272` used a rotational ext4 drive, 4 GiB without swap, 1 GiB rolling retention and 400 competing file syncs per run. Each acknowledged all 30 million synthetic frames, passed both history reads per sample and reopened the retained suffix. The rates include shutdown. Snapshot and live p95 measure the loopback harness.

| Build | Frames/s | Snapshot p95 | Live p95 | Peak queued frames |
| --- | ---: | ---: | ---: | ---: |
| Temporary timing probes | 104,975 | 49.10 ms | 15.83 ms | 56,044 |
| Same probes | 104,973 | 50.49 ms | 17.24 ms | 26,885 |
| Unmodified checkout | 104,978 | 50.62 ms | 17.31 ms | 32,999 |

The temporary build recorded elapsed times of at least 20 ms during lock and index setup, append, flush, writeback submission and retention. Writeback submissions accounted for 65.87 of 70.79 seconds in the first run and 24.77 of 30.79 seconds in the second. Their longest calls took 427 and 234 ms. Retention peaked at 47 and 33 ms. These successful trials identify where the writer waited. They cannot attribute losses in the earlier untraced failure to a specific call.

In the unmodified run the competing worker spent 178 seconds in sync calls, compared with 221 seconds in the failed run. Contention varied. Keep the profile experimental until it also passes under repeatable heavy contention. Rolling retention only verifies the surviving history on reopen.

### Competing write size on a shared HDD

Temporary builds using the writer at `c218ae5` increased the competing write above the usual 16 MiB. Each run kept the same five-minute deadline, 400 syncs required, 30 million 1 KiB frames, 1 GiB rolling archive and 4 GiB scope without swap. All runs acknowledged every frame and reopened the retained suffix. Elapsed time includes the competing worker and shutdown.

| Write | Segment | Syncs completed | Peak pending | Frames/s | Snapshot p95 | Result |
| ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 20 MiB | 129 MiB | 400 | 27,999 | 104,952 | 49.22 ms | Passed |
| 32 MiB | 129 MiB | 400 | 50,588 | 104,918 | 49.18 ms | Passed |
| 40 MiB | 129 MiB | 400 | 93,148 | 102,937 | 49.43 ms | Passed |
| 44 MiB | 129 MiB | 350 | 97,154 | 99,988 | 49.14 ms | Failed deadline |
| 44 MiB | 64 MiB | 209 | 90,649 | 99,987 | 32.70 ms | Failed deadline |

At 40 MiB a retention call took 636 ms with 26,709 frames pending at batch entry. At the nominal 105,000 frames/s input rate that interval adds about 66,780 frames, enough to cross the 75,000-frame history sample spacing. Both history reads still passed at each sample.

For the 44 MiB trials, extra probes timed the directory listing, open and lock, unlink and synchronous close separately. All 42 eviction operations measured at 20 ms or longer in the 129 MiB run were closes. The longest took 506 ms with 32,410 frames pending at batch entry. The 64 MiB variant allowed background closes within the existing limit. No retention call reached 20 ms, but the longest writeback submission grew from 486 to 634 ms and fewer competing syncs finished. Keep 129 MiB segments. These sequential trials cannot isolate changes in host activity or explain the earlier queue overflow.

### Repeatability on a rotational HDD

Run `make performance-soak-writeback-dedicated` on the same Linux workspace drive as `make performance-soak-writeback`. Both use the buffered queue, binary HDD writer, 4 GiB no-swap scope, 1 GiB rolling cap and 30 million high-entropy frames. The dedicated control omits the competing test writer. Other host activity can still use the drive. Record both runs, including failures. Only the shared test exercises the 400 competing syncs.

| Dedicated control at `f465da2` | Acknowledged/s | Queue drops | Snapshot p95 | Device reads | Device writes | Device busy |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| First | 104,974 | 0 | 49.76 ms | 0.05 GB | 35.90 GB | 208 s |
| After two shared tests | 95,018 | 2,470,405 | Incomplete | 1.72 GB | 32.46 GB | 290 s |

The first run reopened every retained frame from 29,219,160 through 29,999,999. The repeat received all frames with zero reported kernel or device drops, but the queue filled and 159 of 1,428 snapshots were incomplete. Whole-device counters cover the command including post-capture verification. They cannot attribute reads to the writer or establish why the runs differed.

Three isolated shared-drive experiments also missed the target. Reserving segment space before writing dropped 2,211,242 records and completed 311 syncs. Omitting exactly reconstructible summaries dropped 1,073,143 and completed 342 syncs. Rotating at 65 MiB dropped 3,514,174 and completed 298 syncs. Each experiment changed one setting from the integrated writer. None qualified for use. Preserve the 129 MiB experimental profile and verify the target on the intended drive under sustained load.

### Interpreting a missed history sample

Each failed disk read reports the requested sequence, pending frames, cumulative drops and failed writes sampled just before requesting the snapshot. It also reports acknowledgment counts at the snapshot and after reading. Both attempts still run. On a lossless ordered stream, sequence N requires at least N + 1 acknowledgments. Once a gap occurs, the count alone cannot locate a record. Queue counters and the disk boundary are separate observations. The writer can advance between them.

A temporary trace at `85ae93f` sampled Linux device and process I/O during the 399 live rewind requests, before reopening history. Over the two intervals ending with the first observed drops, the dedicated run went from 55,465 pending frames to 125,128 in 1.43 seconds. The device wrote 3.03 MB/s and was busy throughout. The shared run went from 29,585 to 125,128 in 0.93 seconds at 49.2 MB/s. Process storage read bytes stayed flat in both intervals. These samples locate congestion during capture but cannot identify the source of other device activity.

With the new failure reporting and no device trace, the shared 30-million-frame trial passed at 104,976 frames/s with zero drops, 400 completed competing syncs and 101,053 peak pending frames. Snapshot p95 was 66.87 ms and live rewind p95 was 2.49 ms. The diagnostics do not change the writer. Prior losses still prevent a repeatability claim.

### Completed snapshots under sustained capture

An incomplete-history banner fails the snapshot trial. The test continues sending scheduled keys, then checks shutdown, acknowledged records and the reopened archive. It reports the incomplete count and first affected response and withholds p95 because a preview cannot establish snapshot latency.

The table lists passing 30-million-frame trials on a rotational ext4 HDD using private Linux loopback. Each listed trial completed all 400 competing writes and 1,428 snapshot openings with zero dropped or failed archive records. Snapshot timing includes loading and rendering the latest 250 ms. The return column measures switching back to live capture.

| Queue | Memory ceiling | Archive cap | Format | Frames/s including shutdown | Snapshot p95 | Return p95 |
| --- | --- | --- | --- | ---: | ---: | ---: |
| Default | 16 GiB | 1 GiB | JSONL | 104,974 | 82.74 ms | 16.31 ms |
| Default | 16 GiB | 1 GiB | Binary | 104,969 | 49.22 ms | 15.84 ms |
| Default | 12 GiB | 1 GiB | JSONL | 104,978 | 82.41 ms | 15.82 ms |
| Default | 12 GiB | 1 GiB | Binary | 104,976 | 50.19 ms | 16.11 ms |
| Default | 4 GiB | 256 MiB | JSONL | 104,977 | 82.40 ms | 15.88 ms |
| Default | 4 GiB | 256 MiB | Binary | 104,978 | 49.48 ms | 16.16 ms |
| Buffered | 16 GiB | 1 GiB | JSONL | 104,980 | 83.23 ms | 16.93 ms |
| Buffered | 16 GiB | 1 GiB | Binary | 104,976 | 49.28 ms | 15.96 ms |
| Buffered | 12 GiB | 1 GiB | JSONL | 104,973 | 82.87 ms | 16.40 ms |
| Buffered | 12 GiB | 1 GiB | Binary | 104,978 | 49.18 ms | 15.79 ms |
| Buffered | 10 GiB | 1 GiB | JSONL | 102,836 | 82.90 ms | 16.55 ms |
| Buffered | 10 GiB | 1 GiB | Binary | 104,973 | 50.28 ms | 16.32 ms |
| Buffered | 9 GiB | 1 GiB | JSONL | 103,840 | 82.25 ms | 15.84 ms |
| Buffered | 9 GiB | 1 GiB | Binary | 104,969 | 49.18 ms | 15.84 ms |
| Buffered | 4 GiB | 256 MiB | JSONL | 104,965 | 82.40 ms | 15.89 ms |
| Buffered | 4 GiB | 256 MiB | Binary | 104,975 | 49.67 ms | 16.17 ms |

The 12 GiB trials used the default queue at `178bb7a` and the buffered queue at `5434a60`. Each trial ran in a separate no-swap scope on the same shared HDD, completed 399 live rewind queries and reopened the retained sequence without gaps. The ceiling limits each test process and its filesystem cache. These measurements do not establish a minimum RAM requirement or physical NIC performance.

At `44b5e13` the 10 GiB buffered runs each completed 399 live rewind queries. JSONL had 31 competing syncs outstanding when input verification ended. Finishing those took another 5.96 seconds, included in throughput. Binary had one outstanding sync. Both reopened the retained records without gaps.

At `8ba9fd9` both formats passed once in a shared 9 GiB no-swap scope on the rotational ext4 drive. Each acknowledged 30 million frames with zero drops, completed 399 live rewind queries and reopened its retained sequence. JSONL finished eight outstanding syncs in 3.14 seconds after input verification. Binary finished one in 17 ms. Timing starts at scheduled key arrival and ends when the Linux pseudo-terminal receives the final cursor command for the requested view. This includes rendering and terminal output. Physical NIC performance remains unverified.

At `c45b6fd` both default-queue trials failed in a shared 9 GiB no-swap scope with 1 GiB retention. Each received all 30 million frames with zero reported kernel or device drops. The archive queue filled in both runs. Incomplete snapshots invalidate the response p95.

| Format | Acknowledged records/s | Archive drops | Incomplete snapshots | Competing syncs |
| --- | ---: | ---: | ---: | ---: |
| JSONL | 99,664 | 94,544 | 16 of 1,428 | 369 of 400 |
| Binary | 99,983 | 1,863 | 2 of 1,428 | 326 of 400 |

The buffered queue gives the writer more time to recover from short stalls. The runs used different disk loads in practice, so the earlier buffered pass cannot establish a reliable memory threshold. Test both settings with the expected competing writes and check the full archive count before relying on either.

Allow ten minutes and 8 GiB free per command. The compact target applies its own 4 GiB ceiling and disables swap. It shortens rewind history. At 4 GiB with the default 1 GiB archive, both formats dropped frames and timed out waiting for a complete snapshot in shorter trials.

```fish
# Default queue
systemd-run --user --scope -p MemoryMax=9G -p MemorySwapMax=0 make performance-soak-recent shared_args='-args -shared-recent'
systemd-run --user --scope -p MemoryMax=16G -p MemorySwapMax=0 make performance-soak-recent shared_args='-args -shared-recent'
make performance-soak-recent-compact shared_args='-args -quarter-gib-retention -shared-recent'

# Buffered queue
systemd-run --user --scope -p MemoryMax=9G -p MemorySwapMax=0 make performance-soak-recent
systemd-run --user --scope -p MemoryMax=16G -p MemorySwapMax=0 make performance-soak-recent
make performance-soak-recent-compact

# Buffered queue with a separate 10 GiB scope per format
make performance-soak-recent WORKSPACE_EXEC="systemd-run --user --scope -p MemoryMax=10G -p MemorySwapMax=0 env -u GOTMPDIR TMPDIR=$PWD/internal"

# Default queue, then buffered queue, with a separate 12 GiB scope per format
make performance-soak-recent shared_args='-args -shared-recent' WORKSPACE_EXEC="systemd-run --user --scope -p MemoryMax=12G -p MemorySwapMax=0 env -u GOTMPDIR TMPDIR=$PWD/internal"
make performance-soak-recent WORKSPACE_EXEC="systemd-run --user --scope -p MemoryMax=12G -p MemorySwapMax=0 env -u GOTMPDIR TMPDIR=$PWD/internal"
```

### Estimate rewind time

For 1 KiB UDP payloads at 100,000 frames/s, the binary archive saved about 50 MB/s of logical writes. Use `-archive-binary` when you need more rewind time for the same disk cap. The default-queue trials above retained the following contiguous frame counts after shutdown.

| Archive cap | JSONL frames | JSONL at target rate | Binary frames | Binary at target rate |
| --- | ---: | ---: | ---: | ---: |
| 1 GiB | 605,006 | 6.05 s | 871,185 | 8.71 s |
| 256 MiB | 138,110 | 1.38 s | 214,761 | 2.15 s |

These durations divide the reopened frame count by 100,000. Actual retention changes with traffic, metadata and the point at which a whole segment expires. A successful zero-drop run still expires older records.

To estimate your own workload, divide retained file bytes by retained frames and multiply by frames per second. The trials averaged 1,725 bytes per JSONL record and 1,227 bytes per binary record. That gives 172.5 and 122.7 MB/s respectively at the target rate, before competing writes. Physical drive traffic can differ because the filesystem can discard expired data before writing it. A drive speed rating alone cannot predict whether the queue will drain in time.

The shared test also writes 16 MiB and requests a sync every 75,000 frames. Over the 60-second budget that adds 22.37 MB/s, bringing the combined logical demand to about 145 MB/s for binary or 195 MB/s for JSONL. At the offered rate of 105,000 frames/s the combined demand during input is about 152 MB/s or 205 MB/s respectively. Test with the expected concurrent writes and check that all 80 syncs finish. The benchmark reports cumulative time in returned write and sync calls. A call still blocked at the deadline is absent from those totals.

### Capture with limited memory

Run `make performance-soak-compact` on a rotational HDD with the same prerequisites, disk space and time as the buffered endurance run. This additional Linux test requires a user systemd session with cgroup v2 memory controls. Each test process runs in its own scope with a 4 GiB memory limit and swap disabled. The scope includes the test generator and filesystem cache charged to it. The compiler runs outside the scope. The limit does not simulate every property of a physical 4 GiB machine.

The test uses the equivalent of `-archive-buffered -archive-cap-gib 0.25` with 32 MiB segments. All 400 competing syncs, history reads, throughput, loss and response deadlines still apply to each format. A smaller archive expires old segments sooner, which can reduce writeback. At 105,000 frames/s on the test fixture, 256 MiB retained roughly 1.3 seconds of JSONL or 2 seconds of binary history. Keep the 1 GiB run as a separate acceptance check.

For a small rewind window, start by testing `-archive-binary -archive-buffered -archive-cap-gib 0.25` on the intended HDD. Binary passed two 30-million-frame runs in a 4 GiB Linux scope on the development host. JSONL passed once and dropped 109,183 frames on repeat. The failed run still acknowledged 104,583 records/s and finished every competing sync. Check the drop count and history results even when throughput passes.

Repeat endurance tests after increasing retention. In the same scope both formats passed short six-million-frame runs at 384 and 512 MiB, but three of the four corresponding longer runs failed. The memory limit includes charged filesystem cache, so a larger archive can cause more writes to reach the drive before older segments expire. These observations do not guarantee lossless capture on another drive.

On Linux, check the test scope's `io.pressure`, `memory.pressure` and `memory.events` alongside peak memory. In six shared HDD trials with 1 GiB history, peak usage stayed below 2.5 GiB with zero memory stalls. Both 4 GiB trials still filled the queue and lost frames. The drive wrote 7.37–8.34 GB during those runs and 1.36–1.38 GB during the passing 16 GiB controls. Device totals include other host activity. A low memory peak alone cannot establish that a smaller scope will sustain capture.

### History verification

Each history trial checks the same sample through two independent paths every 75,000 frames. Disk history must return exactly one copy on both passes. Live rewind must return one complete copy and make the frame available within 100 ms at p95 through either the buffered preview or the complete query. The live timer starts at enqueue and excludes rendering. A separate worker handles previews while earlier complete reads wait for disk. The report gives p95 for preview processing, first availability and complete results. An empty preview counts toward first availability only when the complete query returns the requested frame. Compare the logged preview query numbers with disk misses. The keyboard-to-terminal gate remains separate.

Run `make performance-stall-live` to block the buffered writer for the first 105,000 arrivals, then resume writes while offering 105,000 frames/s. Both formats run concurrently on the workspace drive. Each must read the frame 75,000 positions behind the 420,000-frame checkpoint before the final handoff, average at least 100,000 frames/s through shutdown and reopen all 500,000 payloads in order. Allow 2 GiB free on the drive. The recorded recovery time covers acknowledgment of the original backlog. It excludes any newer arrivals still pending at that point.

Run `make performance-stall-reopen` to block the archive writer through source shutdown with 201,168 queued frames. Each has an independent 1 KiB payload. The test checks pending rewind, releases the writer, closes the archive and verifies every payload in order with a fresh reader. JSONL and binary run concurrently on the workspace drive using the test-only million-frame queue. Allow 1 GiB of workspace disk space and additional RAM for the two backlogs. This checks recovery without measuring sustained capture speed.

Run `make benchmark-queue` to measure memory from idle through saturation and the cost of draining and replacing 128 queued frames. The writer and rewind share one set of pending records. A single notification wakes an idle writer, which takes up to 128 frames at a time without waiting for a full batch. Frames remain available for preview until the write completes.

Run `make performance-soak-hdd-buffered` to compare 125,000 waiting frames plus 128 in flight with a 128 MiB pending payload ceiling. The same buffered profile is available for the default JSONL and binary retention trials via `make performance-shared-buffered` and for blocked-writer navigation via `make performance-rewind-preview-buffered`. Live previews do not count as successful disk reads. A larger backlog can preserve a frame in memory while both disk queries still miss it.

Run `make performance-shared-recent` on Linux to measure completed 250 ms snapshots during six million private loopback frames per format. It keeps the buffered queue, default retention, independent history queries and 80 competing 16 MiB synced writes. Each of 285 openings must show more than the 1,000 live rows. The timer starts at scheduled input and includes rendering. Run on a rotational workspace to evaluate HDD performance. This target does not impose a memory cap.

To measure completed snapshots with the default queue, run `make performance-shared-recent shared_args='-args -shared-recent'`. For the default queue with help and live views, run `make performance-shared-defaults`.

At `d73dcc0` on rotational ext4, each trial completed all 80 competing syncs and 79 rewind queries with zero drops, failed writes or pending records. Rates include shutdown. Each trial reopened the retained suffix of its six million frames under the 1 GiB rolling limit. JSONL retained 611,242 records and binary retained 858,012.

| Queue | View | Format | Frames/s | View p95 | Live p95 |
| --- | --- | --- | ---: | ---: | ---: |
| Default | Help | JSONL | 104,724 | 16.17 ms | 16.26 ms |
| Default | Help | Binary | 104,893 | 15.84 ms | 15.96 ms |
| Default | Snapshot | JSONL | 104,735 | 82.48 ms | 15.94 ms |
| Default | Snapshot | Binary | 104,839 | 49.33 ms | 16.01 ms |
| Buffered | Snapshot | JSONL | 104,745 | 82.85 ms | 16.48 ms |
| Buffered | Snapshot | Binary | 104,848 | 49.21 ms | 15.80 ms |

Use `make performance-soak-hdd-large` to compare the same workload and assertions with a larger test queue. It permits 1,000,000 waiting frames plus 128 in flight and caps pending payloads at 1 GiB. Allow extra memory for queue metadata, summaries, live frames and the Go runtime. Packet records grow in batches and stay allocated until the pipeline is released. The normal application and the standard endurance test retain the limits below.

Run `make performance-rewind-preview` and `make performance-rewind-preview-large` to measure repeated rewind keys through model rendering while archive writes are blocked. The tests use 50,001 and 1,000,001 queued frames respectively, including the first blocked write. Both require the complete preview count, a loading indicator, p95 below 100 ms and a lossless drain. The larger test uses the experimental queue and a fixed scrub point. Both reuse a synthetic payload and exclude terminal transport.

Run `make performance-rewind-navigation` to exercise 32 independent 140 × 40 views with the race detector. Each loads a 50,000-frame snapshot, then measures 100 capture ticks, down keys and full renders as more packets arrive. Every view must stay below 100 ms p95. Set `GOMAXPROCS=32` for 32 simultaneous test workers. This measures the model and renderer. Use `make performance-rewind` for a real terminal.

At 32 workers with 4 GiB and no swap, the original rendering path exceeded the limit in three views, with a worst p95 of 104.27 ms. Caching the visible page reduced the worst p95 to 33.49 ms. The separate terminal check opened 50,000 archived rows at 33.36 ms p95 and returned live at 16.82 ms p95.

During live recording press `?` to inspect archive losses. The queue drop total includes both full-queue and payload-limit rejections. The longest drop run counts consecutive rejected evictions. Accepting a frame into the queue ends the run, even if its write later fails. Failed writes count separately. These counters remain visible after the queue drains. Check the live screen for kernel and interface drops.

Press `?` during capture to compare current pending frames and payload bytes with their independent peaks. The current byte count includes the batch being written. It measures the capacity of retained packet buffers, which can exceed the captured lengths. A rising count indicates that the archive writer is falling behind. Check the queue-full and payload-limit counters separately from source drops.

Use the archive peaks to distinguish a quiet queue from a near miss after shutdown. By default, the frame peak includes up to 50,000 waiting frames plus 128 in the current write. The payload peak counts the backing buffer capacities of accepted frames against the selected payload limit. These peaks can occur at different times. Rejected frames contribute to drop counters only. A zero final pending count means the writer drained.

A record counts as acknowledged after the writer flushes its batch to the OS and checks retention. Records that later expire still count. Acknowledgment does not guarantee recovery after power loss.

The ext4 HDD trials recorded at `67845d6` failed all three workloads. The worst terminal p95 was below 16.81 ms, but the archive queue filled in every trial.

| Workload | Acknowledged records/s | Queue drops |
| --- | ---: | ---: |
| Binary history queries | 103,135 | 69,578 |
| JSONL packet inspection | 83,144 | 1,222,797 |
| Binary packet inspection | 101,657 | 183,989 |

A repeat at `50fc385` on the shared HDD recorded all six million frames in history and JSONL inspection at 104,614 and 104,689 records/s. Binary inspection acknowledged 84,622 records/s and dropped 1,121,959 records. Worst p95 across the three trials was 23.22 ms. Larger binary segments passed once and lost records on repeat. Check the results on the intended storage under representative contention before relying on lossless capture.

On the same shared HDD at `af7c6b3`, all three numbered trials passed. Two high-entropy trials filled the queue and had gaps in the retained data. Each trial received six million frames. The drive also served other applications, so the results do not isolate the effect of payload content.

| Trial | Acknowledged/s | Peak pending | Queue drops | Worst UI p95 (ms, rounded up) |
| --- | ---: | ---: | ---: | ---: |
| Numbered, binary history | 104,825 | 2,329 | 0 | 16.83 |
| Numbered, JSONL detail | 104,853 | 3,330 | 0 | 16.03 |
| Numbered, binary detail | 104,861 | 12,839 | 0 | 16.72 |
| High entropy, binary history | 93,580 | 50,128 | 597,997 | 17.41 |
| High entropy, JSONL detail | 57,878 | 50,128 | 2,610,576 | 16.26 |
| High entropy, binary detail | 104,592 | 41,117 | 0 | 16.18 |

### Seven HDD trials at `9d18bbd`

On Linux with a rotational workspace drive, each private-loopback trial acknowledged all six million 1 KiB datagrams. Every trial drained the archive queue, verified the retained payloads after rotation and reported zero archive failures, queue drops and sampled libpcap drops. Rates include shutdown. The latency column takes the slower p95 of opening help or packet detail and returning to live.

| Trial | Acknowledged/s | Peak pending | Worst UI p95 (ms, rounded up) |
| --- | ---: | ---: | ---: |
| High entropy, binary history | 104,822 | 6,148 | 16.26 |
| High entropy, JSONL detail | 104,829 | 3,989 | 15.94 |
| High entropy, binary detail | 104,895 | 15,066 | 16.04 |
| Numbered, binary history | 104,832 | 2,420 | 16.61 |
| Numbered, JSONL detail | 104,836 | 1,050 | 16.74 |
| Numbered, binary detail | 104,867 | 1,309 | 16.30 |
| High entropy, binary history with competing synced writes | 104,813 | 1,331 | 15.94 |

Each run covered about 57 seconds of input. History trials read records while the drive rotated segments. The separate `make performance-rewind` test measured 83.27 ms p95 opening 50,000 recently written rows during synthetic TCP capture. Cold reads and physical network interfaces remain unverified.

### Uninterrupted HDD capture at `01b6ae0`

The longer `make performance-soak-hdd` run failed the zero-loss requirement on Linux. It received all 30 million frames, acknowledged 29,834,104 and rejected 165,896 at the queue limit. History query 251 missed its target. The final 108,360 archived frames were contiguous. Checking only the retained suffix or the average acknowledgment rate of 104,387/s would have missed the loss.

A separate diagnostic run counted queue rejections immediately before and after waits for a file close slot. Of 736,067 rejections, 652,218 occurred during those waits. The longest wait lasted 890 ms and coincided with 66,919 rejections. At 100,000 frames/s even an empty 50,128-frame queue can absorb only about 501 ms without writer progress. Both runs kept the two-file and 64 MiB close limits. Neither reported failed writes or sampled kernel or device drops.

## Cross-platform retention

The Linux, macOS and Windows jobs require explicit passes for both timed workloads, the TCP frame generator and its individual zero-filled and high-entropy cases. Each runs in its own process. Use `make performance-retention` on Linux or macOS, or `CGO_ENABLED=0 sh scripts/retention.sh` from Git Bash on Windows. A missing or skipped test fails the suite. The remaining workloads still run.

`make performance-retention` feeds synthetic TCP frames through decoding, a rotating binary archive and model rendering. The fixed and high-entropy trials check timestamps and compare every reopened frame with its expected bytes. The earlier fixed-payload [native CI run for 510c6a0](https://github.com/jtrull101/tcpview/actions/runs/50553471395) acknowledged one million records on every platform with zero drops, failures or pending writes.

| Runner | Frames/s including drain | Model p95 |
| --- | ---: | ---: |
| Linux | 104,997 | 2.931 ms |
| Windows | 104,957 | 3.090 ms |
| macOS | 104,985 | 3.723 ms |

The [Windows job at c7aabb6](https://github.com/jtrull101/tcpview/actions/runs/51100168034/job/157792913734) recorded both payloads and both generator subtests. The later Linux run used the archive and pipeline at `5714bf7` with the stricter result check. Each trial processed one million frames with zero drops, failures or pending writes.

| Platform and revision | Payload | Frames/s including drain | Model p95 | Verified retained sequences |
| --- | --- | ---: | ---: | --- |
| Windows `c7aabb6` | Fixed | 104,963 | 4.42 ms | 975,555–999,999 |
| Windows `c7aabb6` | High entropy | 104,820 | 3.97 ms | 975,555–999,999 |
| Linux `5714bf7` | Fixed | 104,973 | 4.28 ms | 974,078–999,999 |
| Linux `5714bf7` | High entropy | 104,964 | 3.95 ms | 974,078–999,999 |

The revisions differ in the archive writer and capture pipeline. Windows results predate the offline response job and cannot establish current native performance.

These short runs used temporary storage. Latency ends when the model finishes rendering. Use the Linux terminal tests to include terminal I/O and live loopback capture.

For mixed directories, compare the [Linux listing strategy](adr/0002-linux-archive-listings.md) with full scan costs. The workspace tests write temporary files under the checkout. Verify the checkout is on the intended disk. A small rotating archive can expire files before writeback, so also run the live sustained tests.

## Offline response

Run `make performance-offline` with at least 4 GiB of free temporary storage and several GiB of available memory. It indexes PCAPNG and classic PCAP in separate processes. Each format uses three million TCP frames with 1 KiB payloads. One file spans 30 seconds at 100,000 frames/s. A second spans three seconds so a ten-second seek lands at the opposite end of the file. The test sets the file to read-only before indexing. After close it verifies the file identity, permissions, modification time and SHA-256 digest and checks that no extra files remain in the capture directory. These final checks cannot detect transient changes that were reversed. The separate Linux terminal trials use read-only mounts. Each action has 20 samples and must stay below 100 ms at p95. The test checks port and multi-field filters, empty results, clearing, ten-second seeks in both directions, flow selection and the dashboard. Timing covers the key event through model rendering. Initial indexing and terminal output are outside this measurement.

The Linux, macOS and Windows CI jobs request eight workloads. Four use chronological captures and four exercise clock resets or missing timestamps as described below. From a Windows checkout with Git Bash and the pinned Go toolchain, run `CGO_ENABLED=0 sh scripts/offline-response.sh`. The script runs each workload in a separate process and fails if any named test is absent, skipped or unsuccessful. These model tests use synthetic files and require no live capture device.

When all timestamps are present and in chronological order, tcpview uses binary search within the current selection. On the development HDD under 4 GiB, the slowest directional p95 across the four chronological trials was 1.63 ms. If any timestamp is missing or moves backward, seeking scans in file order to preserve navigation semantics. The chronological timings do not apply to that case.

Run `make performance-offline-clock` on Linux with at least 4 GiB free on the workspace drive and a user systemd session. The four workloads run separately under 4 GiB without swap. Each contains three million frames spanning three seconds. The first three reset the clock halfway through. The third also omits every other interior timestamp in PCAPNG. The fourth PCAPNG capture has timestamps only on its first and last frames. The test confirms that chronological search is disabled, measures 20 seeks per direction through rendering and verifies the source digest and directory after close.

| Format | Original forward / reverse p95 | Indexed forward / reverse p95 |
| --- | ---: | ---: |
| PCAP | 45.83 / 69.43 ms | 1.08 / 1.61 ms |
| PCAPNG | 64.10 / 100.77 ms | 0.95 / 1.22 ms |

For a timed starting frame, the browser uses the earliest and latest timestamps already stored for each complete block of 32,768 records. When the whole block falls short of the ten-second target, the browser keeps the last selected frame in the seek direction as a fallback and skips the rest of that block. When a skipped block ends on an untimed selection and no later frame qualifies, the browser searches back through selected frames for the nearest timed fallback. A complete block with no timestamps can be skipped even from an untimed starting position. Blocks with possible hits or incomplete summaries still require individual checks.

The table measures one clock reset on rotational ext4. In a separate trial with alternating missing timestamps, the previous fully timed block requirement gave forward and reverse p95 of 68.55 and 70.82 ms. Reusing the timed extrema of mixed blocks reduced those times to 0.77 and 1.03 ms. With 2,999,998 consecutive untimed records, skipping empty timestamp ranges reduced forward and reverse p95 from 61.30 and 74.43 ms to 1.32 and 1.72 ms. A sparse selection that excludes all timed records in mixed blocks can still require a linear fallback scan.

On Linux, run `make performance-offline-hdd` from a checkout on the drive under test. Allow 4 GiB free on that drive and several GiB of RAM. Each three-million-frame capture is indexed before the test requests eviction of that fixture from the filesystem cache. Linux may retain cached pages. The test measures Enter through packet detail rendering at 20 nonsequential positions, including the first and last records. Timing includes the loading screen, the complete read, integrity checks and the final detail screen. It checks the selected timestamp and exact frame bytes, verifies the original file digest and requires p95 below 100 ms. Positioning, indexing and terminal transport are outside this timing.

The same target separately holds back a detail reply in a two-frame browser running in a Linux pseudo-terminal. It measures 20 movements, 20 replacement requests and 20 cancellations through the last cursor command of each screen. Each action must finish below 100 ms at p95. The test quits before releasing the reply and verifies that the delayed packet stays closed.

### Read-only terminal response

Run `make performance-offline-terminal` on Linux from a checkout on the intended disk with at least 4 GiB free. It requires a systemd user session, private user and mount namespaces, util-linux and a pseudo-terminal. Each format runs in its own 4 GiB no-swap scope, including fixture creation and the compiled browser. The test mounts the capture directory read-only and checks for transient writes and changes to the file digest.

Run `make performance-offline-mixed` with the same prerequisites to alternate TCP and UDP frames with equal payload sizes and matching endpoints. The mixed trial verifies the UDP row shows 1,500,000 frames. Its filter selects both protocols by network, address and ports. The TCP-only trial adds the protocol constraint.

Run `make performance-offline-terminal-clock` on Linux to exercise the same terminal sequence across irregular timestamps. In classic PCAP the clock resets halfway through and only the endpoints are ten seconds apart. In PCAPNG all 2,999,998 interior frames lack timestamps. Each trial checks that the right arrow selects frame 3,000,000 and the left arrow returns to frame 1, including after applying a filter.

| Capture on rotational ext4 | Startup including indexing | Right p95 | Left p95 | Filter p95 |
| --- | ---: | ---: | ---: | ---: |
| PCAP clock reset | 9.93 s | 17.21 ms | 17.20 ms | 66.70 ms |
| PCAPNG untimed gap | 19.81 s | 17.06 ms | 17.16 ms | 66.67 ms |

Each three-million-frame workload measures key input through the last cursor command of the updated terminal frame. Each action has 20 samples and a p95 limit below 100 ms. Startup includes indexing and is measured separately. On two Linux cores (taskset -c 2,3) with 4 GiB and no swap, all four workloads passed on the rotational HDD after block reuse. Dashboard p95 ranged from 17.22 to 17.30 ms and filter p95 from 67.35 to 97.81 ms. The index adds one pointer per frame and shares up to 256 field combinations per block. A separate three-million-address comparison produced identical totals but took 3.13 s versus 2.93 s before reuse in one trial.

Earlier results on the shared rotational HDD follow.

| Capture and traffic | First screen | Dashboard p95 | Multi-field filter p95 |
| --- | ---: | ---: | ---: |
| PCAP, TCP | 7.03 s | 82.72 ms | 82.97 ms |
| PCAPNG, TCP | 7.39 s | 66.63 ms | 67.66 ms |
| PCAP, alternating TCP and UDP | 9.89 s | 66.66 ms | 67.13 ms |
| PCAPNG, alternating TCP and UDP | 6.74 s | 67.50 ms | 67.72 ms |

The index stores metadata in blocks of 32,768 frames so growing it leaves completed blocks in place. Memory still grows with frame count. The 4 GiB test covers offline browsing. Live archiving has separate writeback and retention costs.

### Navigation during export

Run `make performance-offline-export` on Linux with the read-only terminal prerequisites and 8 GiB free on the workspace drive. The compiled browser reads three million TCP frames from a private read-only mount and exports to a separate directory on the same drive. Each format runs separately with a 4 GiB memory limit and no swap.

| Source | First response to `e` before | First response to `e` after | Down p95 | Up p95 | Quit message |
| --- | ---: | ---: | ---: | ---: | ---: |
| PCAP | 44.28 s | 16.18 ms | 17.20 ms | 16.20 ms | 14.94 ms |
| PCAPNG | 45.73 s | 12.32 ms | 17.69 ms | 17.31 ms | 16.97 ms |

The WDC WD6003FZBX results measure the first complete terminal frame after one export and one quit keypress per format. The earlier browser at `d07bb20` responded only after finishing the write. The new browser shows the pending export immediately. Each direction has 20 navigation samples during the write. The quit message confirms that tcpview is waiting for the export. Total write time depends on the source and disk. After exit the test checks every output timestamp, wire length and payload with an independent PCAPNG reader. It verifies the source digest and watches the input directory for temporary writes.

### Filter a million archived frames

Run `make performance-rewind-filter REQUIRE_ROTATIONAL=true` on Linux with a user systemd session, a pseudo-terminal and 2 GiB free on the workspace drive. The test loads ten seconds of TCP traffic at 100,000 frames/s with 1 KiB payloads. One frame in a hundred comes from a second interface. It times editor entry and each submitted expression through the final cursor command of a frame showing the new count. Each action must meet the 100 ms p95 budget across 20 trials in a 4 GiB scope without swap.

The test measures editing after the history window loads. The [integrated HDD tests](#integrated-hdd-tests) separately measure capture, replay and contention. On a WDC WD6003FZBX, editor entry stayed at or below 17.41 ms p95. The table compares one baseline run with the slowest p95 from three consecutive runs with decoded TCP summaries.

| Filter | Matches | Before at `2484c33` | Indexed matches, worst of three |
| --- | ---: | ---: | ---: |
| Second interface | 10,000 | 67.21 ms | 17.50 ms |
| All TCP | 1,000,000 | 183.22 ms | 33.99 ms |
| Primary interface | 990,000 | 83.90 ms | 33.65 ms |
| Both addresses, both ports and protocol | 1,000,000 | 182.37 ms | 34.23 ms |
| Unused destination port | 0 | 66.97 ms | 17.54 ms |
| Clear | 1,000,000 | 17.46 ms | 17.44 ms |

The table, packet details and export use the same selection. A new filter replaces the selection and checks the matching packets for metadata-only records. A pending export keeps its original window and positions.

### Export from rewind

Run `make performance-rewind-export REQUIRE_ROTATIONAL=true` on Linux with a user systemd session, a pseudo-terminal and 3 GiB free on the workspace drive. The test writes an indexed HDD archive containing ten seconds of TCP traffic at 100,000 frames/s with 1 KiB payloads. It loads the entire window before timing the export key. A single new packet arrives during export. This checks live intake during a write. The [HDD workload](#integrated-hdd-tests) measures sustained capture separately.

Before loading the final selection, the test moves left and right 100 times and dispatches the abandoned requests in reverse order. Each must return no result. It times key handling through the model's view separately from the terminal. During export it then measures the first complete terminal frame after each arrow key and after returning to live capture. The arrow keys measure feedback while a new window may still be loading. The completed export must contain every original packet.

| WDC WD6003FZBX, 4 GiB limit, no swap | Time |
| --- | ---: |
| First response to `e` at `0b28c7e` | 6.08 s |
| First response to `e` with background export | 16.35 ms |
| Return to live capture with `L` | 16.85 ms |
| Open help, p95 over 20 requests | 17.33 ms |
| Return to live capture from help, p95 over 20 requests | 17.40 ms |
| First response to `q` while writing | 16.26 ms |

Times end at the complete terminal frame. The first response confirms the request. The test quits, verifies that the new packet reached the archive and checks all one million exported packets against their original timestamps, lengths and bytes.

### Rewind with a full archive queue

Run `make performance-rewind-memory REQUIRE_ROTATIONAL=true` on a Linux HDD with 6 GiB free and a systemd user session. The test loads three consecutive ten-second windows of TCP traffic at 100,000 frames/s with 1 KiB payloads. It holds an export of the newest window, blocks the archive writer and fills the 128 MiB queue with separate frame buffers. The test moves back twice and forward twice. Each move waits for and checks one million complete records. It then releases the writer, checks the drain and verifies every exported byte and timestamp with a separate PCAPNG reader.

The test runs under a 4 GiB limit without swap. On a WDC WD6003FZBX, the longest key-to-model feedback time across three runs of four moves each was 0.65 ms. Loading the full window took 3.39 to 9.13 seconds per move. All 124,507 new frames per run reached the archive, including 124,506 in the queue. This is a memory and recovery test. The [integrated tests](#integrated-hdd-tests) separately measure sustained capture and completed recent snapshots through the terminal.

When a window has at least 524,288 records, the next background read requests a Go garbage collection before decoding. This helps the runtime reclaim discarded frames while a pending export can still own a different window. Collection affects the process as a whole. Frame size, available memory and concurrent work can change the results.

### Export during sustained capture

Run `make performance-hdd-export REQUIRE_ROTATIONAL=true` with the [full HDD prerequisites](#full-archive-on-a-linux-hdd) and 10 GiB free. The six-million-frame test adds 20 exports of complete 250 ms snapshots to the scheduled keyboard input. Each extra key leaves the next return to live view on its original schedule. The timer includes syncing the archive, the exports and both directories. After reopening the archive, the test checks the live digest and compares each PCAPNG file with the row count on screen and the archived timestamps, lengths and bytes.

On the same WDC drive, the first two trials with background export missed the 60-second limit at 99,407 and 98,567 frames/s. Both verified every frame. Syncing each private export before publication moved some disk work earlier. The integrated trial then verified 522,891 exported packets and all six million archive records at 100,043 frames/s. Snapshot, live and export feedback p95 were 32.30, 15.69 and 16.70 ms. The trial finished only 26 ms inside the deadline. Other disk traffic can consume that margin.

The writer now [requests writeback earlier](capture.md#retention) near rotation. Repeating this trial verified all six million frames and 523,680 exported packets at 101,761 frames/s. Snapshot, live and export p95 were 33.47, 16.63 and 16.70 ms. Two earlier paired comparisons also reduced outstanding disk work, at the cost of more queued frames.

## Isolate a failure

| Command | What it checks |
| --- | --- |
| `make performance-retention` | TCP model response and recovery of all retained frames after rotation |
| `make performance-retention-entropy` | Six million distinct TCP frames through a 32 MiB rotating archive on workspace storage |
| `make performance-retention-mixed` | One million distinct TCP frames beside 4,096 unrelated files on workspace storage |
| `make benchmark-retention-workspace` | Full directory scan costs on workspace storage, including unrelated files |
| `make performance-detail` | Live UDP capture with default JSONL storage, Enter through first hex row and back to the live table |
| `make performance-terminal` | Synthetic Ethernet TCP decoding, binary archive and terminal response |
| `make performance-recent` | Press `r` to view the latest 250 ms and `L` to return live during one million synthetic TCP arrivals. Measures the first terminal response, which may show a preview while disk reads finish. The arrows step by 250 ms until live mode resumes. Older rows are available only while retained. |
| `make performance-recent-ready` | Measure the completed 250 ms snapshot in separate binary and JSONL runs on Linux. Each run offers one million synthetic TCP frames. The timer includes archive decoding and terminal rendering. A preview does not count. |
| `make performance-rewind` | Open 50,000 indexed binary frames during one million synthetic TCP arrivals. Measure the scheduled key through the completed terminal frame for 20 rewind and live pairs. Recently written history may be in the filesystem cache. |
| `make performance-rate` | Synthetic TCP workload with JSONL and model rendering |
| `make performance-binary` | The same model workload with compact archive segments |
| `make test-loopback` | Deliberate kernel overflow, drop reporting and recovery |
| `make test-ssh-live` | SSH half-close, silent replies and isolated link loss |

The Linux SSH test also requires OpenSSH client and server tools, tcpdump and `nsenter`. It uses ephemeral keys and synthetic traffic. The link-loss case connects two private network namespaces with a virtual Ethernet pair. It takes one end down and restores it after the client reports a timeout.

## Archive encoding and payload entropy

Run `make benchmark-archive-blocks` to compare JSONL and binary encoding with independent 128-record blocks. Each synthetic frame has 42 placeholder header bytes and a 1 KiB payload ending in an eight-byte sequence. The remaining payload bytes are either zeros or deterministic pseudorandom data. The test resets the DEFLATE dictionary between blocks and verifies the final compressed block against the original encoded bytes.

Use bytes/frame to estimate the output rate for each distribution. For example, 1,156 bytes/frame at 100,000 frames/s requires 115.6 MB/s before filesystem overhead. The frames/s column measures encoding and optional compression in memory. Compression is an experiment only. The live HDD gate still exercises the original archive formats.

## Linux physical adapter counters

On an authorized Linux host with existing capture permissions, replace `eno1` with the intended adapter name.

```fish
env TCPVIEW_TEST_NIC=eno1 make test-nic-stats
```

The check requires a device entry under `/sys/class/net`. It opens libpcap without promiscuous mode, sets a one-byte snapshot length, installs a reject-all filter and compares a single statistics sample with tcpview's reported kernel and interface drops. It never calls a packet read, transmits traffic or writes a capture. The handle is active briefly before the filter is installed. A zero value does not establish that the driver reports losses. Host lifetime receive counters and per-capture statistics can differ.

Use `make test-loopback` for an isolated Linux comparison with deliberate kernel drops. That test does not open the host adapter.
