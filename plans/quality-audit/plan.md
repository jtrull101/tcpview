# Branch quality audit

Validate the combined mutation baseline from origin/main, make offline and performance workflows discoverable and verify documentation builds in CI.

- [x] Run make mutation against the fetched default branch and examine every survivor.
- [x] Build the Material guide with locked tools, link the accepted ADR and update README navigation.
- [x] Check links, documented flag examples, workflow lint and make check.

Integration uses the actual strict documentation build. Positive and negative checks cover rendered pages and invalid links in a disposable copy. Existing product tests cover command behavior. Static pages have no live service, runtime stress, chaos or sustained load target. The full-branch mutation audit covers production Go changes.

## Evidence

- Strict build rendered five indexed pages. An invalid link in a temporary copy failed the build. README anchors and actionlint passed.
- Equivalent single-frame PCAP and PCAPNG files produced identical TCP SYN reports with the documented commands. Both input checksums remained unchanged.
- make check passed with 96.1% aggregate coverage.
- Material reports support ending May 5, 2027. Leave the notice visible pending the migration decision.
- Against origin/main at cc189b0, make mutation killed 372 of 372 selected mutants with 349 skipped by the tool. No survivors, timeouts, errors or uncovered mutants.
- At 0a56051, make performance-history handled one million 1 KiB UDP payloads at 102,423 frames/s including shutdown. Across 47 transitions per view, p95 was 16.51 ms for help and 16.12 ms for live, rounded up. No reported drops, failed writes or pending frames.
- Windows amd64 CLI and macOS arm64 store tests cross-compiled. Native runs remain unverified.

## Combined audit at 8602246

With the offline benchmark extensions in the working tree, make mutation against freshly fetched origin/main at cc189b0 killed 720 of 720 selected mutants in 17 minutes 40 seconds. The tool skipped 322. No selected mutant survived, lacked coverage, timed out or errored. Performance-tagged test logic requires separate fault injection.

## Combined audit at f14fa0c

- [x] Run make mutation with MUTATION_BASE=origin/main after refreshing cc189b0. Gremlins killed 755 of 755 selected mutants in 20 minutes and skipped 318. No selected mutations survived, lacked coverage, timed out or errored.
- [x] Cross-build the cgo-free Windows amd64 CLI. Vet and compile all eight Windows test packages both with and without the performance tag.
- [x] Vet and compile the store, filter and export tests on macOS amd64 and arm64 with and without the performance tag.

The builds ran on Linux. Native execution and the Material support decision remain open. Performance-tagged fault injections are recorded separately in the terminal-rate plan.

## Native rotation recovery

- [x] Confirm the failure on Windows in job 157692446321 at 86b0cab. Windows denied a rename while the active segment was open.
- [x] Inject an unavailable destination for the next segment without moving the active file. Preserve rollback, exact history, retry and acknowledgment checks.
- [ ] Verify native Windows and macOS CI. Job 157692446348 never acquired a macOS runner.

Twenty race-enabled Linux repetitions passed. The store suite cross-compiled for Windows amd64 and macOS arm64. Local make check passed with 97.3% aggregate coverage.

## Linux offline timing failures at c7aabb6

- [x] Reproduce in job 157792913287 with atomic coverage and race detection. TestOfflineWholeSeconds exceeded ten seconds and TestFlowNavigation failed the 100-toggle budget.
- [x] Bound initial PCAPNG index allocation to 32,768 records and reuse one immutable flow selection within the active filter.
- [x] Verify index capacity and exact record identity, selection changes, directional filter isolation, stale file handling, repeated navigation, large HDD inputs, mutation and repository checks. Preserve deadlines.

The first repeat-selection regression failed on c7aabb6. The browser now retains the most recent flow offsets and original selection only until the next filter or replacement flow. Reopening a flow still reads detail and export bytes from the source. The four-core Linux run with atomic coverage and race detection took 4.70 s for TestFlowNavigation, down from 9.01 s on the same host.

The pointer-per-record prototype allocated less but slowed indexing under contention. The bounded reservation instead estimates one record per 128 input bytes after PCAPNG reader initialization. In alternating four-core runs of TestOfflineWholeSeconds (two repetitions per allocation profile), measured allocations fell from 718 to 590 MiB. The timing ranges overlapped at 2.21–2.57 s before and 2.25–2.47 s after. The full concurrent suite took up to 7.14 s for the four variants. These measurements do not establish a reliable indexing speedup. All four selected mutants were killed in a 4 GiB scope.

Local make check passed with 97.2% aggregate coverage. All eight fuzz targets and terminal read-only tests passed. HDD detail p95 was 9.40 ms for PCAPNG and 13.17 ms for PCAP on three million records each. Native CI verification remains open.

### Archive encoder fuzz coverage in CI

- [x] Reproduce the gap between the seven commands in the Linux workflow and eight local targets.
- [x] Run the existing make fuzz recipe from CI, keeping all ten-second budgets and failure propagation.
- [x] Check the expanded recipe, failure controls, workflow lint, all eight fuzzers, branch mutation baseline and make check.

At ee3711e the Linux workflow omitted FuzzArchiveEncoder. TestWorkspaceFuzz failed against the old workflow and passed after switching to make fuzz. Three isolated controls removed the encoder, replaced the CI command and shortened FUZZTIME. Each failed the intended assertion. Workflow lint and make check passed with 97.3% aggregate statement coverage. The eight ten-second fuzz targets completed 3,011,381 executions, including 601,170 for the encoder.

The production diff at ee3711e against cc189b0 killed all 820 selected mutants in a 4 GiB scope with swap disabled. Gremlins skipped 317 and reported no survivors, uncovered mutants, timeouts or errors. The CI-only changes were checked separately by the controls above. Three local runs with four Go processors, race detection and atomic coverage passed TestFlowNavigation in 1.49–1.62 seconds and TestOfflineWholeSeconds variants in 2.33–2.59 seconds. Native CI remains pending.

## Disk-backed mutation runs

- [x] At 68a205f against cc189b0, the 4 GiB scope ran out of memory with 2,192,629,760 bytes of shared memory and 1.9 GiB of Gremlins fixtures in tmpfs. A private directory under /var/tmp on ext4 with the same limits and two workers passed in 22m28s. All 878 selected mutations died, 317 skipped by the diff filter.
- [x] Provide a bounded Linux command and verify equivalent test selection.

Workspace tests failed on missing targets before implementation. Race-enabled command checks and injected changes to temporary storage and snapshot selection passed. The bounded command ran all stages against HEAD with no Go mutants selected for the tooling-only change. Strict docs and make check passed with 97.3% aggregate coverage.

## PCAPNG clock allocation under concurrent indexing

- [x] Measure alternating binary and signed decimal clocks and verify timestamps on each iteration.
- [x] Reuse arithmetic storage within one scanner and check precision, overflow and recovery across section changes.
- [x] Verify under race and coverage instrumentation, mutation, stress, fault recovery and repository checks.

Compared with 8fd8d3, the three-clock benchmark fell from 728 B and 24 allocations to 248 B and 6 allocations per iteration. Four-core race and atomic coverage profiles of TestOfflineWholeSeconds sampled 32 MiB then 9 MiB in math/big.nat.make. Package times were similar (3.041 and 3.029 seconds). Two joint runs with TestFlowNavigation took 2.51–2.63 seconds per clock case and 1.48–1.51 seconds per navigation test. Both retain the ten-second budget. Local make check passed (97.3% aggregate), including malformed-clock recovery. Bounded Gremlins selected no mutations. All four clock cases rejected an overlay retaining stale offsets when a zero offset followed a nonzero one. Hosted CI remains unverified.

### Full branch verification at 8ee9830

- [x] Run make mutation-bounded against the fetched origin/main merge base cc189b0b7124ed53b8055388efe2774b124ff432. Gremlins killed all 878 selected mutants in 22m49s, including 180 in internal/capture/offline.go. It skipped 317. No survivors, uncovered mutants, timeouts or errors. The explicit mutation suites passed from cache. The two earlier manual overlays remain separate evidence for changes without generated mutations.
- [x] Verify make check on Linux. Aggregate coverage was 97.3%.
- [x] Cross-compile all eight Windows amd64 test packages and the performance-tagged UI suite. Cross-compile export, filter, store and chaos tests for Darwin arm64 and amd64.
- [ ] Run native platform suites on the current branch. Full Darwin arm64 cross-compilation with CGO disabled failed at gopacket/pcap because the Darwin backend requires C bindings. The Linux host lacks the Darwin C toolchain. Native execution remains unverified.

## Native offline response gate

- [x] Share the same four uncached, isolated three-million-frame workloads across Linux, Windows and macOS.
- [x] Reject an empty test selection, a skipped case, a failed command and a missing platform step. Run the remaining workloads after failure.
- [x] Verify the full Linux workload and cross-compile Windows. Keep native results pending until CI runs on this revision.

The original command returned success when the requested test was absent, skipped or replaced. The shared shell runner requires a successful exit and an explicit pass for each selection, and still attempts all four trials. Windows uses the Git Bash shell with CGO disabled. Linux and macOS use the same script through Make.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Verify exact uncached commands and native job wiring | Passed |
| Integration | Exercise the script with the Linux Go toolchain on the rotational disk | Passed |
| Positive | Both PCAP and PCAPNG at both timestamp spacings | Passed |
| Negative | Missing, skipped and unrelated test results | Passed |
| Stress | Four separate processes, each indexing three million packets within the same 4 GiB no-swap scope | Passed |
| Chaos | The second test command exits unsuccessfully after a pass line. Both subsequent trials run and the overall status remains unsuccessful | Passed |
| Load | All four Linux trials under the original 100 ms p95 gate | Passed |
| Mutation | Nine isolated command and workflow changes caught, including one removed step per native platform | Passed |
| Native integration | Windows x64 test binary contains all four symbols. Hosted Windows and macOS results require a push and available runners | Blocked |

## Combined offline performance changes

- [x] Run `make mutation-bounded MUTATION_BASE=cc189b0` in a clean Linux checkout of ac96467 with 4 GiB per stage and no swap. Both race-enabled mutation suites passed. Gremlins killed all 959 selected mutants in 30 minutes 5 seconds. It skipped 303 and reported zero uncovered, timed out, nonviable or errored mutants. This excludes the uncommitted seek experiment.

## Repeated unnamed PCAPNG interfaces

- [x] Reproduce the 30,000-section failure at 8ba9fd9 (little-endian block 6, 10.116 seconds under race and atomic coverage).
- [x] Measure fallback label allocation and avoid repeated formatting for unnamed interface zero.
- [x] Check labels, indexing, concurrent race coverage, mutation and full repository gates without changing deadlines.

The fallback benchmark fell from 106.4 ns and 16 B per call to 6.853 ns and zero allocations. Three race and atomic coverage repetitions passed. The isolated baseline also passed after the original failure, so the allocation gain does not establish a timing fix on loaded runners.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive, negative | Missing and named interfaces, control characters, Unicode and nonzero indices | Passed |
| Integration, stress, load | Real PCAPNG files with 30,000 sections, both byte orders and packet types under the unchanged ten-second deadline | Passed |
| Chaos | Existing malformed timestamp and recovery cases in TestOfflineWholeSeconds | Passed |
| Mutation | Bounded run killed the selected branch inversion, 1,273 skipped | Passed |

## Remote subprocess coverage

- [x] Verify that shutdown tests reject a session which starts no command.
- [x] Await reported failures and a live stream before testing shutdown. Keep all shutdown deadlines.
- [x] Verify command stderr, recovery, load, concurrent coverage, fault injection and checks.

At 1f6d644 a temporary overlay returned from runLoop before starting a command. Both the rapid reconnect and blocked read tests passed incorrectly. They now reject the overlay. A second overlay stopped after one command failure. The retry and stress tests both rejected it. Production code and deadlines are unchanged.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Process output and PCAP decoding | Passed |
| Integration, negative | Real local child process emits a failure diagnostic, then exits | Passed |
| Stress | Twenty reported failures before bounded shutdown | Passed |
| Chaos | Stop packet delivery with an open pipe after one packet, close and verify no active stream or gap | Passed |
| Load | Existing 5,000-packet subprocess case, five concurrent-suite repetitions with race and atomic coverage | Passed |
| Mutation | Both injected session faults detected. Bounded Gremlins selected zero production changes and skipped 1,274 | Passed |
| Native platforms | Windows x64 cross-compiled. macOS needs cgo and libpcap. Native execution requires runners | Blocked |

The stderr test took 0.04–0.11 seconds in five runs on Linux. This does not establish the cause of the earlier five-second timeout under host I/O pressure.

Repository gate at the default 16 logical CPUs failed under atomic coverage in TestOfflineWholeSeconds (up to 11.63 s), TestIndexLiveLoad (10.67 s) and TestCommittedRetention/JSONL (11.48 s). The remote package passed. GOMAXPROCS=4 make check passed with 97.5% aggregate coverage. Capture and store coverage ran fresh, and Go reused the passing remote result. This is evidence of timing variability. The default concurrency failures remain open.

## Snapshot ordering under concurrent load

- [x] Measure the cost of sorting an already ordered archive and check stable ties, legacy slots and clock regressions.
- [x] Avoid scratch allocations on ordered snapshots. Preserve the existing stable sort for inversions.
- [x] Run rotation, load, race, changed-code mutation and normal repository checks.

Three runs of BenchmarkRotationOrder for 32 numbered segments at f78f85d measured 6.28–7.74 µs and 7,968 B in nine allocations. Checking for the first inversion before sorting measured 0.749–0.789 µs with zero allocations. A disordered listing pays for the prefix check before the existing stable sort. This saving alone cannot explain earlier multi-second deadline misses.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Empty, legacy, ordered and tied rotation numbers | Passed |
| Negative | Late inversion and reversed order across a fixed legacy slot | Passed |
| Integration, stress | Session and directory clock jumps, concurrent indexed load and committed retention under atomic race coverage | Passed |
| Chaos | Rotation failure and recovery in both archive formats | Passed |
| Load | One million synthetic TCP frames per format on the workspace HDD, 104,837/s JSONL and 104,880/s binary, completed snapshot p95 83.91 and 66.70 ms, zero archive losses | Passed |
| Mutation | Three selected changes killed in the bounded run, 1,274 skipped | Passed |

Default make check passed at 97.6% aggregate coverage with fresh capture and store tests. Keep the previous timing failures open for hosted verification.

## Require explicit retention results on all platforms

- [x] Reproduce false success for an absent or skipped retention test.
- [x] Share explicit named pass detection with the offline benchmarks. Require fixed, source and entropy checks across all native jobs.
- [x] Verify command faults, real load, workflow mutations, docs and repository gates.

At fce7ebd an unmatched Go performance test exited successfully with a PASS banner. The old retention recipe also accepted the injected missing case. The shared runner now checks the named pass and process exit for each trial. The Windows job uses Git Bash and retains CGO_ENABLED=0.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Exact command sequence for both suites and command placement in each job | Passed |
| Integration, positive | Run the actual shell drivers and Go workloads on Linux. ShellCheck and actionlint | Passed |
| Negative | Empty suite, missing result, skip and unrelated test output | Passed |
| Chaos | Fail after a pass line. Keep the failure and run the remaining trials | Passed |
| Stress | Four separate three-million-frame offline trials under 4 GiB without swap | Passed |
| Load | Million-frame fixed and entropy retention at 104,968 and 104,935 frames/s, model p95 4.47 and 4.06 ms, zero loss on temporary storage | Passed |
| Mutation | Caught nine script changes and one omitted retention step per native job. Bounded Gremlins selected no production Go changes and skipped 1,282 | Passed |
| Native CI | Windows and macOS execution requires publication and runners | Blocked |

### Combined checks at 9e589be

- [x] Run bounded mutation against origin/main at cc189b0. All 1,017 selected mutants were killed, 303 skipped by the tool. All nine fuzz targets and make check passed with 97.6% aggregate statement coverage.
- [x] Repeat TestOfflineWholeSeconds and TestFlowNavigation three times under race detection and atomic coverage. Both passed locally after timeouts on hosted Linux at c7aabb6.
- [x] Cross-compile Windows amd64 including performance tests and macOS amd64 and arm64 store, export and filter tests.
- [ ] Verify this revision on hosted Linux and native Windows and macOS. Windows passed on c7aabb6 and macOS did not acquire a runner.

### Named fuzz results

- [x] Reproduce a zero exit with missing fuzz targets and verify the workspace rejects skipped and unrelated results.
- [x] Require exact named passes for all nine targets and verify the real bounded suite.

At 46c90a5 Go returned success for an unmatched fuzz selector. The new workspace case failed against the old recipe. Each invocation now checks its own exact pass line using the existing trial verifier. A temporary Makefile selecting FuzzMissingTarget failed even though Go printed PASS.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Check package, anchored selector, ten-second budget and minimization settings for each expanded command | Passed |
| Integration | Real Make and Go under 4 GiB with no swap, including 61,347 offline round trips | Passed, nine named results and 4,590,366 executions |
| Negative, chaos | Missing target, skipped name with unrelated pass, nonzero command after pass output | Passed |
| Mutation | Replace the offline and clock targets with other valid targets | Both caught under race detection. Bounded Gremlins selected no production Go changes and skipped 1,331 |
| Stress, load | Only the build recipe and test validation changed. No capture path or workload budget changed | Inapplicable |

### Mixed-section PCAPNG fuzz coverage

- [x] Generate opposite-endian sections with varied lengths and clocks. Check random access, reversed export and unchanged source bytes.
- [x] Verify named execution in the shared suite and missing-target detection.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Both section orders, four padding lengths, truncated wire data and 65,535-byte captures | Passed under race detection |
| Integration | Real source and reversed export, reopened and compared on disk | Passed |
| Negative, chaos | Substituted target, changed source on close and altered packet fields | All detected in isolated trials |
| Stress | Ten fuzz targets under 4 GiB without swap | Passed, 4,638,953 executions including 84,378 PCAPNG and 59,351 PCAP |
| Mutation | Timestamp, payload, wire length and source overwrite overlays | Four caught. Bounded Gremlins selected no production Go changes and skipped 1,331 |
| Load | Test fixture generation only, no change to runtime performance | Inapplicable |

### Retention generator evidence

- [x] Reject a successful parent when either payload generator subtest is missing.
- [x] Check fixed and entropy retention on Linux and distinguish historical Windows evidence from current branch results.

At 5714bf7 the retention script accepted a successful generator parent with a missing fixed or high-entropy subtest. It also accepted a skipped entropy subtest alongside an unrelated pass. The runner now checks all three named results from a single invocation and still executes later trials after failure. [Platform measurements](../../docs/performance.md#cross-platform-retention) distinguish historical Windows coverage from local Linux runs.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Exact selectors, order and complete results | Passed three race-enabled repetitions |
| Negative | Missing parent or either child, skipped entropy with a similar name, unmatched output | Rejected |
| Integration, stress | Four three-million-frame offline response tests on rotational storage under 4 GiB | Passed |
| Load | Fixed and high-entropy TCP retention, one million frames each | Passed at 104,973 and 104,964 frames/s with zero loss |
| Chaos | Command failure after successful output, subsequent trial still executed | Passed |
| Mutation | Remove each child requirement, check only the parent and stop early | Four caught. Bounded Gremlins selected no production Go changes and skipped 1,346 |
| Native | Windows c7aabb6 and macOS 510c6a0 are older revisions | Current execution blocked pending publication |

### Combined checks at fb82c5a

- [x] Run bounded mutation against cc189b0. Tests killed all 1,032 selected mutants in 34m43s. Gremlins skipped 303 and reported zero uncovered, timed out or errored mutants.
- [x] Repeat both Linux CI timeout cases three times with race detection, atomic coverage, four Go processors, 4 GiB and no swap. The slowest BigEndian/block-2 run took 1.92 s and flow navigation took 1.50 s.
- [x] Cross-build Windows amd64, vet all packages and compile both standard and performance tests. Vet and compile store, export and filter tests for Darwin amd64 and arm64.
- [ ] Verify this revision in native CI. PR #28 ran c7aabb6, where Windows passed, Linux timed out in the two cases above and macOS lacked a runner.

### Mutation evidence after resuming

- [x] Run the complete bounded mutation diff at `92805a7` against `cc189b0`. Gremlins killed 1,087 of 1,087 selected mutations in 48m24s, skipped 298 and reported zero survivors, uncovered, timed out or errored. The installer, release and workspace stage reused a cached result.
- [x] Require fresh Go mutation executions and clear inherited Go scratch overrides for all bounded stages. Check the expanded recipes and inject faults in each setting.

The recipe test failed before the change. The revised bounded run with `GOTMPDIR=/tmp` executed both suites uncached (32.94 and 1.60 seconds). The Makefile fault tests detected each missing cache override and the inherited scratch override. Gremlins selected no production code on the local test-only diff. The full production result above applies to the unchanged application code. Windows amd64 cross-build, vet and standard and performance test compilation passed. Darwin amd64 and arm64 store, export and filter vet and test compilation passed. Native execution remains pending.

### Rapid SSH reconnect under concurrent disk load

- [x] Reproduce the mutation coverage failure at 4846925 with the PCAPNG changes. The stress test reported only ten failures in five seconds. An isolated set of 32 clients passed within 0.90 seconds per client. The same temporary clients in the concurrent coverage suite missed the deadline along with the original case. One failed command took 4.69 seconds to report.
- [x] Inject an absent executable in both retry tests. Both passed incorrectly without starting any child process.
- [x] Separate real empty-output failures from start errors. Keep the five-second deadline, 20 failures, actual process exits and bounded shutdown.
- [x] Verify a missing subprocess fails both tests. Repeat concurrent atomic coverage, race, outage recovery, live SSH, 5,000 packets and mutation checks.

On hosts with POSIX `false`, the rapid failure fixture now starts that small program instead of reloading the whole instrumented test binary for every attempt. The portable helper remains available. The tests require an empty stream from the child, so a failure to start the command no longer counts toward the retry target. Production retry behavior is unchanged.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Wrapped EOF and retry count | Passed |
| Integration | Actual subprocesses, fallback with no false executable on PATH and authenticated OpenSSH replay on Linux | Passed |
| Positive | Initial failure followed by retry | Passed |
| Negative | Missing executable on both retry paths | Both tests rejected the fault |
| Stress | 32 simultaneous clients, 20 failures each, full concurrent atomic coverage under 4 GiB without swap | Passed, slowest client 0.66 s |
| Chaos | Blocked stream shutdown, TCP half-close, silent replies and private link loss | Passed, 2,048 packets per live session |
| Load | 5,000 packets under the race detector | Passed |
| Mutation | Missing command in each retry test and exit after the first attempt | All three caught |

## Bound simultaneous source mutation builds

The first run for the large rewind filter change stopped in the 4 GiB no-swap scope before Gremlins started. Linux recorded 16 distinct Go compilers and 17 Go driver processes in the memory group. Two compilers were killed. This failure differs from the earlier JSONL mutation that failed to advance the encoder.

- [x] Identify the failing stage and process using the resource limit and kernel report.
- [x] Require a two-way build budget in the regular and bounded source-overlay stage. Preserve all tests, independent child race coverage where configured, worker settings for Gremlins and the same thresholds.
- [x] Reject a missing build budget in the Makefile tests and rerun the failing stage under the original 4 GiB limit with no swap.
- [x] Verify normal parallel test concurrency, the complete changed-line mutation gate and cross-compilation.

Compare two and four concurrent overlay tests, as each builds its own executable. The 16 active compilers needed roughly a quarter GiB each before accounting for Go drivers. Keep the separate general test suite at normal concurrency and verify it at twice the usual worker count.

The new recipe assertion failed on the previous unlimited invocation. With four overlay tests in parallel the original failing source mutation stage passed in 61.08 seconds. The systemd journal measured a 1.4 GiB peak for the whole stage. The workspace fault test then rejected removal of that budget. The next race-enabled stage passed in 1.63 seconds with a 680.1 MiB peak. Both ran uncached with the original per-stage ceiling.

### Concurrent file sync pressure during coverage

The next bounded coverage run failed `TestExportLoad` at 10.59 seconds against its ten-second budget. A timing overlay on the full suite measured 7.48 of 7.63 seconds waiting for the 100 file sync calls alone. Four concurrent PCAPNG clock tests each published 82 independent fixtures, repeatedly building new directories. The timing test for the competing writer also performed 400 real barriers.

- [x] Identify the affected checks and measure time inside the actual file sync operations.
- [x] Compare independent clock exports written to unique paths in the same test directory against the original setup. Preserve all individual exports, their syncs, the combined export and recovery assertions.
- [x] Keep 100 consecutive exports, the existing deadline, durable file sync and concurrent packages. Verify the fix with simultaneous coverage, a bounded mutation run and race checks.

Two temporary variants kept all 328 clock exports. Reusing the test directory for each set of independent selections took 7.49 and 8.45 seconds in the simultaneous export load. Concurrent publication of those selections took 8.79 and 8.58 seconds. The unchanged tests took 8.20 and 9.12 seconds. Neither experiment isolated the contention reliably. Both were discarded.

The export load in isolation took 2.51 seconds. Under the same 4 GiB coverage workload, the following trials varied the number of concurrent package jobs. The eight packages kept the same tests and the threshold remained ten seconds. Durations include all 100 syncs.

| Go package jobs | Trial 1 | Trial 2 |
| ---: | ---: | ---: |
| 16 | 9.34 s | 10.58 s |
| 4 | 12.77 s | 11.78 s |
| 2 | 7.04 s | 6.40 s |

Limit mutation invocations to two package jobs, including child builds. Keep the ordinary race suite and `make check` independent of this budget. The controls do not establish a latency guarantee for a drive with arbitrary competing writes.

### Cold build comparison

The initial four-overlay build passed with a warm cache. From an empty Go build cache the same source stage touched the 4 GiB ceiling. With the two-package limit it still hit that ceiling 561 times, with no swap or killed process. Limiting concurrent overlay tests to two yielded a 2,207,907,840-byte peak, no limit events and no swap. The race-enabled suite took 122.61 seconds with the empty cache. Each overlay retains its own executable, test and required assertion. Three recipe mutations remove the overlay budget, increase the package count or discard inherited Go flags.

### Bounded verification

The regular and bounded recipes share the package limit. Tests confirm that the runner inherits other Go flags, preserves the two Gremlins workers, forces both Go stages to run uncached and keeps the bounded scratch directory on disk. The two 100% mutation thresholds are unchanged.

The combined run against `2484c33` included the rewind selection changes. With a 4 GiB ceiling and no swap, peak usage was 1.1 GiB for source overlays, 664.4 MiB for workspace checks and 2.3 GiB for Gremlins. All three recipe faults failed as expected. Gremlins killed all 33 selected production mutations in 100 seconds, with 1,447 mutations outside this diff. The full comparison to `cc189b0` still requires a decision on the PCAPNG option array.

| Coverage | Scenario | Local result |
| --- | --- | --- |
| Unit | Expand both Make recipes and compare command arguments | Passed |
| Integration | Run source builds, workspace tests and Gremlins inside Linux systemd scopes | Passed |
| Positive | Keep the diff base, thresholds, uncached Go runs and other Go flags | Passed |
| Negative | Remove the overlay budget, override the job count or lose existing flags | Passed, all three faults detected |
| Stress | Start without cached build artifacts in the original 4 GiB scope | Passed, 2.06 GiB peak and zero limit events |
| Chaos | Reproduce compiler kills with unrestricted builds and recheck the failed stage with bounded jobs | Passed, both uncached stages and subsequent coverage completed |
| Load | Three eight-package coverage runs on disk with 100 serial exports each, ten-second limit | Passed in 5.97, 5.38 and 5.13 seconds for the export test, no swap or memory limit events |
| Mutation | Run the Makefile fault cases and bounded mutation against `2484c33` | Passed, 33 of 33 plus explicit faults |

The normal suite passed ten consecutive uncached race runs across eight packages with 32 workers. Strict documentation and `make check` passed with 97.8% aggregate coverage. Windows amd64 cross-compilation passed for the binary and both test modes. Darwin amd64 and arm64 storage, filter and export test programs cross-compiled. Native CI, the Material support warning and 11 module advisories without affected calls remain open.

## Enhanced packet duplicate tracking

The full comparison of `40e3003` to `cc189b0` killed 1,123 of 1,124 generated mutations on changed lines. One changed the length of the per-packet option tracker from nine to seven. Flags, drop count, packet ID and queue use indices 2, 4, 5 and 6. Verdicts and process/thread IDs can repeat and never access the tracker. The shorter array had the same behavior for all options.

- [x] Obtain approval to use the queue code as the upper bound and keep the 100% mutation gate.
- [x] Prove the tracker extends only through the last single-value option and accepts valid queue metadata. Check duplicates and repeated higher codes independently.
- [x] Use a shared queue constant for sizing and validation. Verify malformed and restored captures in both byte orders, summary generation, export and read-only browsing.
- [x] Run focused and combined mutation checks under the memory cap. Run the repository gates and the flake check on the publication candidate.

| Coverage | Planned verification |
| --- | --- |
| Unit | Exercise the last single-value code, its duplicate and repeated higher codes |
| Integration | Open real files, summarize and export both byte orders |
| Positive | Permit repeated verdicts and process/thread values |
| Negative | Reject duplicate queues and bad option lengths |
| Stress | Retain duplicate detection across thousands of intervening options |
| Chaos | Repair the second packet and recover a complete index |
| Load | Keep the four three-million-frame workloads within the response budget |
| Mutation | Fail on the reduced bound, then require zero survivors on the entire branch |

The new boundary assertion failed with nine slots, requiring seven through queue. The production tracker now uses the queue constant for size and width validation. Verdict and process/thread metadata bypass single-value tracking as before. The focused race tests, `make test-offline test-export test-summary test-offline-readonly` and formatting and lint passed. In each byte order the fault test separated a duplicate from its original with 1,024 groups of nine repeatable options. The reader rejected the damaged second packet, then reopened and exported both after restoration.

Against `3b8c5c7`, bounded mutation killed the sole arithmetic change to the tracker size. Both explicit fault suites passed. Unit, integration, positive, negative, stress, chaos and focused mutation checks passed. Load and full-branch mutation remain pending on the publication candidate.

## Combined audit at 4a67329

The baseline was `cc189b0` on `origin/main`. The explicit source and workspace faults passed. The bounded mutation run killed 1,202 of 1,202 selected mutants. A separate comparison of each reported line with the Git diff located all 288 skips on unchanged lines. There were zero survivors, uncovered mutations, errors and timeouts. Linux reclaimed file cache at the 4 GiB limit with no swap or out-of-memory kills.

All 12 fuzz targets passed 10,847,700 executions. The [ten uncached race suites](../indexed-load/plan.md#concurrent-verification-on-4a67329) passed. A fresh `make check` reported 97.9% aggregate and 99.3% UI coverage. Strict guide validation passed. Govulncheck reported no affected symbols or imported packages on Linux or in the Windows amd64 executable. It listed 11 advisories at module level on Linux and two in the Windows binary. Native Windows and macOS verification still require CI.

## Independent HDD and mutation gates

The coverage stage of a bounded run at `bf73adc` took 16.20 seconds for `TestExportLoad`. A stand-alone control on the busy drive without tcpview took 17.18 seconds for 100 small files. Syncs accounted for 17.15 seconds with a 271 ms p95. Changing the clock fixtures did not reliably fix the delay. Keep every clock fixture, sync and deadline unchanged.

Use the [combined HDD check](../hdd-check/plan.md#separate-mutation-fixtures-from-hdd-acceptance) to measure the original 100 consecutive exports on the rotational drive, in addition to the existing capture workloads. In bounded mutation, `TMPDIR=/var/tmp` places the compilers and Gremlins workspace on disk. The test launcher clears both `TMPDIR` and `GOTMPDIR` when executing the test binaries. The overlay driver and Gremlins retain the build settings for their child Go commands. All stages keep the two-package budget, memory limit, disabled swap and 100% thresholds. Neither gate substitutes for the other.

## Fresh CI results without repeated archive path checks

In [the Windows run at a1a9633](https://github.com/jtrull101/tcpview/actions/runs/52356189647/job/161936154372), the storage package reported 121.16 seconds of test time. Its result arrived almost twelve minutes after the previous package. The earlier Windows run showed a similar delay. The export failure is a separate, ten-second measurement inside the test.

The Linux control used the unmodified 100,000-write archive query test. With result caching, the test ran for 8.08 seconds but the command took 67.28. With `-count=1`, it ran for 9.21 and 12.06 seconds, with command durations of 9.44 and 12.80. Go 1.27.5 processes the test input log after the test returns and resolves paths outside the module before deciding whether to cache them. Another run with `GOFLAGS=-count=1` executed the same test again in 6.48 seconds, returning in 7.10. These comparisons establish the local cost. They do not measure the effect on a Windows runner.

- [x] Require fresh Go test results throughout CI. Keep compiled dependency caching, the original package and test concurrency, and all race, coverage and timing checks.
- [x] Exercise the policy and negative controls locally, including uncached CI-equivalent commands.
- [x] Check the native jobs and measured Windows time after publication.
- [ ] Repeat native checks after correcting the clock mutation. Require a macOS job that acquired a runner.

| Category | Scenario |
| --- | --- |
| Unit | Enforce a single CI-wide Go test count flag |
| Integration | Use the real Go toolchain, coverage, static Linux build and CI workloads |
| Positive | Repeat the cached command and require execution of the archive query |
| Negative | Reject absent or overridden settings |
| Stress | Repeated race suites with 32 workers and every package |
| Chaos | Inject a bad policy into a private workflow copy and verify the original after recovery |
| Load | Record command duration and in-test time for 100,000 writes and the end-of-archive read |
| Mutation | Drop or change the CI count setting and run the bounded production comparison |

This setting is confined to the CI workflow. Local Make targets retain the caller's choice of test count and result caching.

The workflow assertion failed on `2ba2e33`. With the workflow setting in place, the assertion and ten repeated native-job checks passed. Removing the setting, requesting two executions and shadowing it in the Windows job each failed the assertion on a private copy. All original checks passed afterward. Actionlint 1.7.12 passed.

On Linux, the uncached `make check docs` run took 43.75 seconds. It covered 98.0% of statements. The race and coverage runs reported all eight packages with fresh times. Govulncheck reported no affected calls or imported packages and 11 module advisories. The static libpcap build, both compiled summary runs, read-only browser and terminal trials, pipeline, export and shutdown tests passed. The full mutation comparison, consecutive suites, HDD and native runs are still required.

## Reclaim temporary files after each mutation

At `6212777`, the full comparison with `2b61a35` stopped after 976 of 1,227 selected mutants. The kernel recorded 3,006,562,304 bytes of shared memory in the 4 GiB scope. Temporary test directories from the same interval held 3,006,562,304 bytes across 1,631 directories when restricted to the exact Gremlins scope interval. Two UI test processes accounted for about 1.1 GiB of anonymous memory. A failed test process can exit before parallel tests run their cleanup callbacks.

- [x] Reproduce a fixture left by a failed child with the actual Go execution settings.
- [x] Give each bounded test executable a private directory under the system temporary directory. Reclaim it when the child exits and preserve the child's result.
- [x] Keep compiler and Gremlins scratch on disk, two workers, the 4 GiB limit, no swap and both 100% thresholds.
- [x] Run the full comparison on the new launcher.
- [ ] Verify disk acceptance independently and check CI after publication.

| Category | Scenario |
| --- | --- |
| Unit | Require the exact test command and both temporary directory settings |
| Integration | Run a nested Go test with real compiler and fixture directories |
| Positive | A successful child releases unclaimed fixtures |
| Negative | A child fails after creating a fixture and the parent observes the failure |
| Stress | Concurrent children leave independent directories and sibling files intact |
| Chaos | Abort before Go cleanup, check reclamation and recover with a successful child |
| Load | Complete the full comparison under the same memory ceiling |
| Mutation | Reject missing cleanup, shared scratch and changes to failure propagation |

An abrupt child exit left an unclaimed test directory with the original Go execution settings. The same check and recovery passed after giving each bounded executable its own directory under `/tmp`. The launcher owns cleanup and returns the child status. Terminating the entire process group can still interrupt the launcher.

Ten race-enabled runs with 32 workers passed the compiler and fixture location checks, abnormal exit and recovery, sibling directory protection, and controls for a missing launcher, absent cleanup, shared directory and discarded failure. ShellCheck and the uncached `make check docs` passed with 98.0% aggregate coverage. The original Linux test files accounted for the entire shared memory measurement. They were reclaimed after verifying the owner, timestamps and identities. The full mutation and load gates remain open.

At `7a12b6e` the full bounded comparison with `2b61a35` completed in 42m04s. Both explicit suites passed, all 1,231 generated mutations in scope were killed and the 287 skipped sites fell outside the changed lines. No mutation timed out, remained uncovered, errored or survived. No private mutation fixture directories remained after the run.

The 100 synced exports took 1.76 seconds on the rotational workspace. The combined HDD run stopped at the first gate. It reopened all six million frames at 97,774/s through sync with 32.44 ms snapshot and 15.90 ms live p95. A separate live export run lost 128,934 frames. The eighth concurrent race suite exposed a [slow export reply check](../live-export-response/plan.md#export-confirmation-parsing-under-contention). Verify all three gates on the corrected branch.

### Checkpoint c817c64

[Windows](https://github.com/jtrull101/tcpview/actions/runs/52573822478/job/162672592060) finished the test command in about 120 seconds with 104.645 seconds reported for the storage package. Both million-frame TCP retention tests had no losses. They reached 104,944 and 104,935 frames/s through drain with p95 of 3.6688 and 3.2373 ms. The slowest of 64 offline action percentiles was 68.4738 ms. Storage type, live adapter input and final HDD sync are separate checks.

[Linux](https://github.com/jtrull101/tcpview/actions/runs/52573822478/job/162672591534) detected every generated fault except one [equivalent timestamp assignment](../offline-browser/plan.md#negative-timestamps-after-the-windows-checkpoint). The static Linux build and guide passed. The [macOS job](https://github.com/jtrull101/tcpview/actions/runs/52573822478/job/162672592180) was cancelled before starting a step. GitHub reported unavailable hosted runner capacity. The [review record](../capture-lifecycle/reviews.md) lists five findings to address before another ten-pass review.

## Reclaim files after a whole mutation scope stops

A rotation mutation caused the kernel to stop a 4 GiB worker scope. The per-executable exit traps could no longer run. Keep those traps for fast reuse and add one owner outside each memory-limited stage. Only the test fixtures live under its private directory. Builds stay on disk.

- [x] Exercise failure after a stage worker leaves files behind and stops without running an exit trap.
- [x] Preserve the 4 GiB, no-swap, package and worker limits, normal test directory and unchanged failure status.
- [x] Reclaim only the failed stage directory, leave its siblings intact, and verify the next worker succeeds.

| Coverage | Scenario |
| --- | --- |
| Unit | Validate all three expanded mutation commands and nested temporary paths. |
| Integration | Run a real shell child and Go compiler, then the complete Linux scope. |
| Positive | Remove a successful stage after all workers finish. |
| Negative | Propagate nonzero exit status and preserve unrelated data. |
| Stress | Repeat in concurrent temporary roots with spaces in their names. |
| Chaos | Kill a test child holding unfinished data and recover in the same parent. |
| Load | Run the whole change comparison under the original resource caps. |
| Mutation | Omit the stage, omit the worker wrapper, retain abandoned files or mask failure. |

Before the change, both the stage recipe check and the interrupted worker check failed. Ten 32-worker race runs passed the new command, path, cleanup and recovery checks, including controls for a missing parent, a missing per-test wrapper, abandoned files and discarded failures. A separate run inside the actual 4 GiB no-swap user scope passed the same checks. The interrupted test worker returned status 137. Its parent removed the private stage directory and preserved its sibling. The compiler used disk-backed scratch and the nested tests used distinct directories under the stage.

ShellCheck, `make check` and the guide passed at 97.9% aggregate statement coverage. Killing the outer parent itself can still prevent its cleanup trap from running. The next full branch comparison supplies the sustained test.

A rotation fault expanded the large load fixtures to one segment per frame. After adding early segment checks, the 25 generated mutations against `c781deb` stayed within 2.1 GiB. The subsequent bounded run used the new outer cleanup parent on both explicit suites and the generated checks. No thresholds changed.

## Check fixture failures in tests

The repository-wide test exemption for unchecked errors hid fixture failures across capture, storage, remote sessions, the terminal and exports. The default local scan caught 240 unchecked results. Enabling integration, performance, loopback, hardware, architecture, mutation and soak test sources exposed 25 more. Run the same error checks in tests and production. A deferred release must still run after the assertion that owns it and should not prevent later cleanup on failure.

- [x] Make the architecture fixture fail if an unchecked close is accepted in a test.
- [x] Record an injected cleanup failure, preserve unwind order and exercise a real fixture.
- [x] Check existing deferred and direct releases, generated fixture data and test subprocess I/O. Verify that deliberate early releases and expected failures keep their original assertions.
- [x] Remove the errcheck exemption for tests. Run uncapped lint reporting and verify build-tagged paths.

| Coverage | Scenario |
| --- | --- |
| Unit | Successful and failing releases with exact call and error counts. |
| Integration | Real file on disk, actual capture and archive fixtures, lint in an isolated module. |
| Positive | Correctly checked test code and clean teardown. |
| Negative | Unchecked test call rejected, double close and failure diagnostics checked. |
| Stress | Many deferred operations unwind even after a failed release. |
| Chaos | A delayed fixture error must leave earlier registrations able to close. |
| Load | Repeated load and retention suites with checked teardown. |
| Mutation | Discard a deferred failure or skip release and verify detection. |

With the exemption in place, an isolated module accepted a test with an unchecked file close. A second test unwound 256 failing fixture releases and recorded zero errors. Both failed before the change. The isolated module now checks one rejected test call as well as production calls and all eight package boundaries. The release helper reports each failure at its call site and lets the remaining fixtures close. A completed terminal can already have released its controller to interrupt pending I/O. Only that known second close accepts the closed-file error.

The first full run rejected cleanup of two deliberately closed archive segments. Stronger assertions showed that the supposed flush, rotation and directory scan failures all stopped at initial verification. Keep the three early failures and trigger three additional faults at the intended phases. Check changes to the byte count, buffered data and handle ownership, the returned write and close errors, then a successful write and independent readback. A closed handle's stat and close errors can differ on Windows.

| Coverage | Result |
| --- | --- |
| Unit and positive | Passed ten race runs with 256 successful releases in reverse order and a real file closed last. |
| Negative | Passed ten runs with 256 delayed errors each. The isolated lint module rejected an unchecked test close. |
| Stress and chaos | Passed ten 32-worker runs of all six failure locations, shutdown and recovery, plus binary rotation and handle replacement. |
| Mutation | Both full explicit suites caught the changes, including discarded errors and lost causes. Bounded Gremlins killed its only target against `3c1d31b`. All 1,758 skipped locations were outside changed lines. |
| Integration | Passed private loopback capture, isolated device discovery, authenticated SSH replay and interruption, read-only terminal browsing, exports, backpressure and shutdown. Windows amd64 vet and test builds passed. |
| Load | Incomplete. Full concurrent runs missed live indexing and untimed navigation budgets. |

The subsequent 32-worker run hit the 10 s limits for live indexing and untimed navigation. Indexing took 12.239 s and the full navigation test took 12.35 s including setup. A separate full profile missed both and the JSONL retention deadline. Another `make check` reached the race suite and failed live indexing at 10.669 s. Keep all deadlines, fixture counts and parallelism. The ten-suite streak has not passed.

A separate audit with both test exemptions removed still found 201 security findings in default tests, 243 with additional Linux build tags. The remaining security exemption needs its own changes.

## Duplicate process builds during concurrent race tests

Run seven of the complete 32-worker series at `2106ed9` missed the live index deadline at 10.875 s. Runs one through six passed with 3,242 results each. All seven passed rewind at 23.74 to 60.07 ms p95. Two earlier index results were within 87 ms of the ten-second deadline. Run seven used 6.31 CPU threads on average across the suite, with about 4.59 used by other work. The test scope peaked at 7.05 GiB without swap. CPU contention overlapped 41.4% of elapsed time, compared with 0.1% for I/O.

Six concurrent command tests request the same build. Test whether they can share one immutable, freshly built executable for the lifetime of a test process while retaining private output, homes, arguments and working directories. Keep staged executables, the production entry point, all subtests, mutation overlays and the existing 32-worker and deadline settings.

- [x] Count the actual builds and compare CPU, memory and elapsed times with and without repeated builds.
- [x] Verify the selected change first fails on the current code. Protect staged paths and independent tests.
- [x] Verify isolated compiler failure, cleanup and command invocations on private fixtures.
- [x] Check all command suites, strict documentation, repository and mutation gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Compile on demand, keep identical input artifacts and report build or setup errors. |
| Integration | Build the real executable and run each exit, configuration and stream check. |
| Positive | Staged and fresh executables with independent inputs. |
| Negative | Reject a failed compiler or missing executable and preserve diagnostics. |
| Stress | Run all CLI test processes in parallel without package-wide serialization. |
| Chaos | Inject a build failure, then run a fresh fixture to prove recovery and cleanup. |
| Load | Compare 32-worker runs, 65,536 indexed reads and writes and the rewind p95. |
| Mutation | Force an extra build, ignore a failure or use the wrong binary. |

Both parallel callers received different executables in the regression on `2106ed9`. Building once on demand lets the process own the executable for its entire lifetime. A compiler failure is shared with all callers without publishing a partial path. An explicit staged executable never enters this lifecycle. Test cases run their own command, with independent inputs, output files and configuration directories.

Three samples per variant measured the same 56 CLI results at 32 workers including compiler time. The first two variants ran in alternating pairs. The implemented version used a temporary counter at the compiler call. The timings below are medians and include setup.

| Linux CLI fixture | Compiler invocations | CPU seconds | Peak MiB | Elapsed seconds |
| --- | ---: | ---: | ---: | ---: |
| Before | 6 | 11.68 | 1,055 | 3.42 |
| One build before launch | 1 | 3.59 | 345 | 3.03 |
| One build on demand | 1 | 3.55 | 374 | 2.94 |

| Coverage | Result |
| --- | --- |
| Unit | Passed. Each group of 32 callers observed one compile and the same outcome. |
| Integration | Passed. Native and staged command runs each produced all 86 required results. |
| Positive | Passed. The staged filename included spaces. Separate configuration locations were honored. |
| Negative | Passed. A canceled compiler returned its cause, partial output was never published and staged inputs survived cleanup. |
| Stress | Passed ten race-enabled repetitions of the artifact, release-binary and workload-evidence tests. |
| Chaos | Passed. Interrupted builds shared their failure and removed their private directory. Fresh fixtures recovered. |
| Load | Passed the 56-case comparison. The complete 32-worker series remains a separate gate. |
| Mutation | Passed. Four explicit mutations forced a second build, published a failed result, leaked a directory or bypassed a staged executable. All were detected. No production Go lines changed for Gremlins. |

The strict documentation build and `make check` passed with 98.1% aggregate coverage. Windows amd64 and 386 command tests cross-compiled. On Linux, cgo is required by the libpcap backend. The cross-builds used the same pinned, patched libpcap as the static build and linked only the C library and resolver dynamically.

On emulated Linux arm64, 430 selected checks passed across the CLI, capture, archive, export and UI. In a separate run the staged executable passed all 86 required summary cases and both configuration selections. These checks used an isolated GCC 16.2.0 cross toolchain and QEMU user mode 11.1.3. They provide no native timing evidence.

An additional Linux 386 probe built the application with cgo and passed the staged summary and configuration checks. The export test package failed to compile at the maximum unsigned original length. Both byte orders of a simple packet with one captured byte and 4,294,967,295 original bytes failed indexing on 386. The capture library and packet model use a signed native integer for this field.

- [ ] Verify the full ten-run series on the committed revision and obtain native platform evidence.

### Build temporary mutation probes inside the existing test deadline

The Linux mutation driver launches one Go test build per source fault. All seven new ownership probes passed alone. The complete first stage timed out after 600.034 s at 32 workers, with two active subtests running for zero and two seconds and 49 waiting. The process group had a 4 GiB limit with swap disabled. Leave concurrency, assertions, tool versions, all 384 faults, the race-enabled driver, coverage and the deadline unchanged.

- [x] Measure the build cost of a fixed set of successful fault detections across the packages.
- [x] Compare alternating builds of the same source edits. Keep DWARF changes confined to disposable child test programs, leaving the actual CLI, normal tests, release and race builds unchanged.
- [x] Assert exact child invocation, parent cancellation, fixture confinement and failure diagnostics. Preserve literal process arguments for filenames with spaces.
- [x] Run the entire bounded gate from `0c4783c`, including the Linux writer changes. Audit skipped and killed locations.

| Coverage | Scenario |
| --- | --- |
| Unit | Verify the child receives one literal overlay and exactly the intended package and test. |
| Integration | Use actual temporary overlays and Go test binaries. Check fixture paths and output. |
| Positive | A targeted assertion fails with its diagnostic for each known fault. |
| Negative | Reject nonlocal inputs, invalid selectors, an unrelated failure, a passing test or a missing diagnostic. |
| Stress | Run the full set within two mutation workers and the 4 GiB no-swap scope. |
| Chaos | Interrupt a probe, preserve the failed command result and run a fresh child. |
| Load | Compare the same edits in alternating order and keep the original ten-minute test budget. |
| Mutation | Alter package choice, test scope, link options, cancellation and required evidence. Keep both 100% thresholds. |

The pinned Go toolchain already omits debug information when linking ordinary disposable test executables. Two alternating pairs of 20 probes confirmed that explicit linker stripping did not improve elapsed time. A second experiment gave each of 13 fixed edits an additional unique source comment to force recompilation. Disabling compiler DWARF was less effective than bounding compiler backend concurrency. Neither debug option was retained.

The next experiment ran four groups with the same 13 edits and distinct build inputs, rotating the order of the three variants. The first two builds encountered heavy disk activity. The table gives medians across all four groups, including startup, linkage and execution.

| Disposable probe builds | Elapsed seconds | CPU seconds |
| --- | ---: | ---: |
| Go defaults with 32 workers | 16.56 | 54.73 |
| Four compiler backend workers | 14.73 | 46.17 |
| Four threads for each build tool via an external wrapper | 13.72 | 44.58 |

Use four compiler backend workers for the target package in disposable probes. The wrapper was slightly faster on Linux but requires an external command on Windows. The selected flag changes no test or runtime concurrency. Every probe still uses its own source overlay, test binary and private fixtures.

The original invocation also accepted a nested selector with only one outer pair of anchors. Five invalid targets reached command creation. A similar test suffix, printed failure example, canceled probe, expired probe and empty diagnostic all counted as detections in isolation. A canceled context still launched the Go tool. A separate reproduction accepted a replacement identical to the original source. Check the source and test before starting the probe. Match each test path component independently, require the exact failure header and keep the assertion check.

| Coverage | Result |
| --- | --- |
| Unit | Passed exact arguments for root and nested selectors, spaces in the overlay path and one distinct replacement. |
| Integration and positive | Both real close-queue mutations reached the required subtests and diagnostics. |
| Negative | Passed invalid target, wildcard, no-op and ambiguous edit, similar name, unrelated output and missing diagnostic cases. |
| Stress and chaos | Ten 32-worker race runs passed, including cancellation before starting the compiler and a fresh Go test after recovery. |
| Load | Four compiler workers reduced median CPU use by 15.6% in the repeated compilation experiment. |
| Mutation | Eight faults in test selection, path scope, compilation, evidence, replacement and cancellation were detected under 4 GiB with no swap. |

The bounded driver detected all 392 source faults in 466.384 s under the same ten-minute deadline. The sync deadline check passed. Gremlins killed all ten generated mutations since `0c4783c`. Every skipped location was outside the changed lines. No changed mutation was uncovered, timed out or errored.

The strict guide build and lint checks passed. The independent `make check` failed only on the [live index](../indexed-load/plan.md). Verification against the full remote base and ten complete race runs remain open.

## Reclaim interrupted source probes and measure build cost

The bounded source driver reached the original 600-second deadline with 146 queued cases and two still running. Its group spent 47% of one late minute waiting on disk I/O. Peak memory was 2.0 GiB with no swap. The outer wrapper removed the per-run stage. Two private overlays survived in the compiler directory. Both were verified byte for byte against the running UI probes and moved into private diagnostic storage.

- [x] Reproduce a source overlay surviving an abrupt driver exit. Check the sibling directory and the compiler scratch location.
- [x] Keep each generated source and overlay in a private fixture directory under the existing stage. Normal completion must also release each case before its siblings finish. Leave unbounded probes on the Go test directory.
- [x] Measure compiler and linker work for independent probes with two builds. Retain vet, the current timeouts, test selectors and diagnostics, and every check.
- [x] Run the full bounded gate from `fca911a` with the same 4 GiB and zero swap.
- [ ] Run separate [HDD acceptance](../hdd-check/plan.md) without competing builds.

| Coverage | Scenario |
| --- | --- |
| Unit | Private paths, fallback behavior, exact command and selector. |
| Integration | Execute a fresh test binary through the real stage wrapper with a separate build directory. |
| Positive | Clean up a completed probe before the next probe, then remove the stage. |
| Negative | Reject a missing fixture root, preserve siblings and propagate the original failure. |
| Stress | Exercise parallel probe paths and cleanup repeatedly with the race detector. |
| Chaos | Abrupt exit without Go cleanup, then a healthy child in a new stage. |
| Load | Measure repeated cold edits and complete the bounded source suite within ten minutes. |
| Mutation | Detect a misplaced, shared or leaked overlay and a changed compiler invocation. |

At the shutdown checkpoint, the new Linux test first reproduced leftover overlays in the simulated compiler directory. The same test passed after routing the fixtures through the existing stage. Unit, integration, positive, negative and chaos cases passed for this focused test under the 4 GiB limit with no swap. The repeated race, load and mutation checks remain blocked by the requested pause. Resume with these checks and `make check` before qualification.

### Interrupted source driver at `7fda8c0`

All nine focused storage, probe and cancellation tests passed ten times at 32 workers under the race detector. Four new Linux mutations were detected. Routing a fixture into compiler storage, retaining an active overlay, falling back after a missing stage and bypassing the normal test directory each tripped a separate assertion. All child test fixtures were isolated even for the intentional abrupt exit.

A local wrapper measured tool time for the same 13 probes used in the earlier build comparison. Each edit included a new source comment in the first group. The second group reused the inputs. The two workers ran within the 4 GiB limit without swap and used disk for the compiler, cache and test binaries. Times in tool columns are sums across concurrent invocations.

| Group | Compile calls / seconds | Vet calls / seconds | Links / seconds | Driver seconds | Detected |
| --- | ---: | ---: | ---: | ---: | ---: |
| New input | 17 / 11.672 | 13 / 3.182 | 13 / 23.557 | 39.655 | 13 |
| Same input | 0 / 0 | 0 / 0 | 13 / 14.581 | 9.720 | 13 |

Go reused build and vet results. Each test binary was linked and executed twice. The longest single link took 4.213 seconds. Keep the original child command, build concurrency and deadline. The temporary timing wrapper is outside the repository.

The subsequent uncached 32-worker `make check` and strict guide build passed with 98.1% aggregate statement coverage. All 444 Linux source probes completed in 466.094 seconds. No source overlay was left under the compiler directory by this run. The installer, release and workspace tests passed in 2.294 seconds. Gremlins killed all four generated changes since `fca911a`. The 1,908 skipped sites were all outside changed lines. Both gates reached 100% with zero timeouts and errors. This passes the stress, load and mutation cases for the cleanup change. Five Windows source probes and the full branch comparison remain separate.

## Verify test code with the production security checks

The current lint configuration exempts every test from gosec. A tagged trial without that rule at the earlier checkpoint found 240 issues in 65 files. Audit the current branch before changing the policy. Keep every original test case, concurrency setting, platform and workload.

- [x] Inject representative findings in both platform policy fixtures and confirm that the existing configuration misses them.
- [x] Replace unchecked fixture sampling and narrowing conversions. Preserve protocol byte order, signed offsets, deliberately invalid frames and all workload sizes.
- [x] Verify full generated exports and archives, clean EOF, exact bounded writes and error reporting for failed archive evictions. Reproduce the missing assertions with source overlays first.
- [ ] Constrain fixture files to their test directories. Preserve owner modes and reject unintended replacement. Exercise real permission failures where supported and portable failure paths on every system.
- [ ] Use explicit commands with literal arguments and test-owned program files. Check the tagged and platform builds and remove the test exemption.
- [ ] Enforce fixture scanning in the architecture test. Run all checks, targeted fault injections, the full bounded mutation comparison and ten elevated race suites.

| Coverage | Scenario |
| --- | --- |
| Unit | Check sample limits, repeatability, width boundaries, file ownership and literal command arguments. |
| Integration | Use real archive and PCAPNG files, test commands and the pinned linter on Linux and cross-platform policy fixtures. |
| Positive | Compare every packet and byte in generated round trips and confirm successful subprocess output. |
| Negative | Reject truncated reads, overflow, links outside fixtures, collisions and malformed program paths. Reject an unexpected read error after valid data. |
| Stress | Check all clock exponents and 24-bit pair fixtures. Exercise saturated queues, parallel failed opens, ownership collisions and many subprocesses. |
| Chaos | Inject short reads, archive directory failure, a lost helper and cleanup errors. Check recovery and error reporting. |
| Load | Preserve the decode, match, archive, export and UI workload budgets. Measure repeated generated draws. |
| Mutation | Require every targeted fault to fail for the intended reason. Check 100% efficacy and changed-line coverage on the remote base. |

At `44c92fb` a new scan with the Linux workload tags reported 239 findings in 66 test files. Both platform fixtures missed G101 and G306 with the test exemption present. Seven fault injections escaped the original tests, including dropped generated frames, substituted archive records, an empty diagnostic write, two truncated exports and two missing reports after an archive write failure. Recheck the exact faults after strengthening the assertions.

The new assertions compare each generated frame after reopening, the full sorted archive including raw bytes, the diagnostic prefix and retained error, clean EOF and the exact time of a lost eviction. The same model acknowledges the following healthy eviction. Every platform now exercises an invalid metadata payload. Unprivileged Unix tests also remove and restore write access to the directory.

| Coverage | Initial result |
| --- | --- |
| Unit and positive | Passed deterministic streams, split reads, full-range ports and bounded draws. |
| Integration | Passed real PCAPNG and rotating JSONL rereads and restoration of archive directory permissions on Linux. |
| Negative and stress | Passed invalid bounds, 4,096 draws per stream, short reads, reordered timestamps and full-ring eviction. |
| Chaos | Passed injected read failures, permission denial, invalid payloads and recovery with the next frame. |
| Load | Ten focused race runs passed with 32 workers. Full workloads remain pending. |
| Mutation | All seven previously missed edits and three generator faults now failed at the intended assertions under 4 GiB without swap. Full comparison remains pending. |

### Checked fixture widths

The conversion tests first accepted negative values at each width. With bounds enforced, the tagged race checks passed for both limits, sign changes, signed clock offsets and all 4,096 high and low pairs. Two additional fault probes previously escaped the checks. Removing the middle nibble and holding the sample source port constant now fail the intended assertions. The guarded run caught both edits.

A disposable copy without the test exemption reported 156 findings across fixture files and process execution, down from 239. No G115 or unchecked fixture read remained in that scan. The [concurrent offline response check](../offline-browser/plan.md#concurrent-clock-regression-check) remains open.
