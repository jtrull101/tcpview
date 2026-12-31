# Export integrity

Goal is to protect raw frames and prevent exports during pending or failed history reads.
Use exclusive file creation to preserve prior captures. Keep partial history inspectable and require a successful read to export it.

- [x] Reproduce permissive creation, collisions and incomplete rewind exports.
- [x] Gate exports and display availability. Create private files atomically.
- [x] Verify unit state transitions, real filesystem integration, successful exports, invalid states, burst input, read failure recovery, sustained export load and mutation coverage.

Open question is whether partial exports should later require an explicit opt-in.

## Untimed offline frames

- [x] Reproduce fabricated times after exporting PCAPNG Simple Packet Blocks.
- [x] Preserve untimed records, section-local interface zero and snap length without copying unselected data.
- [x] Check both byte orders, partial captures, selection order, interrupted writes, load, mutation and standard gates.

Test the block encoding in isolation and use real capture files for integration. Positive checks compare payloads and timestamps. Negative and chaos checks exercise failed output and cleanup. Stress and load cover repeated packet writes. Use the existing mutation gate.

Before the fix the exported time was March 21, 2339 for a missing timestamp. Round trips now preserve missing counts, time bounds, wire lengths, truncation, bytes and interface labels across big- and little-endian sections. The test includes an interface-one packet before the first untimed frame, plus three captured bytes from a 128-byte packet. Invalid snap lengths fail without leaving partial output.

Race-enabled export and flow checks passed alongside the compiled terminal workflow. A closed pipe surfaced an error and a fresh writer handled 20,000 packets under ten seconds. A surviving section-transition mutant led to a direct boundary assertion. All 28 mutants against fc6cb21 were then killed. Linux make check passed at 96.2% aggregate coverage. Default and historical loopback runs sustained 102,604 and 102,223 frames/s with worst PTY p95 below 17 ms.

## Exclusive publication

- [x] Reproduce a visible partial file and an intervening competing writer.
- [x] Stage owner-only output beside the destination. Close before native exclusive rename, fall back to an exclusive hard link on unsupported systems, and clean up only staging names.
- [x] Check fallback errors and collisions, concurrent publishers, race and load tests, mutation and make check.

Unit and filesystem integration cover publication and rollback. Positive round trips validate format. Negative and chaos tests interrupt input and introduce competing files. Stress and load exercise contention and large captures. Verify native paths in CI.

The old writer exposed its destination before the final frame read. Both completion and interruption cases failed first. A panic during a read also reproduced incomplete publication during development. Publication now requires a successful flush and close. Native adapters use the pinned x/sys packages, with imports confined by TestPackagePlacement. Unsupported operations fall back to rooted exclusive linking. A filesystem supporting neither operation returns a publication error.

Linux make check passed at 96.5% aggregate and 94.0% export coverage. The race suite covered one winner among 32 publishers, competing output preservation, rejected flags, unsupported operations, interrupted reads, closed pipes and recovery, and 100 exports of 1,000 frames within ten seconds. Explicit mutations caught premature publication and removal of competing files. Gremlins killed all eight selected mutants with 798 skipped. Windows amd64 and macOS arm64 test binaries cross-compiled.

- [x] Verify native CI after push at 510c6a0. Physical FAT and exFAT volumes remain untested.

## Windows directory identity

- [x] Reproduce publication through a closed root whose path has been reused.
- [x] Anchor exclusive Windows publication to the directory handle and retain collision semantics.
- [ ] Exercise fallback failure, concurrent publishers, interrupted writes, throughput and mutation tests.

Use a real filesystem for closure and path reuse. Verify the Windows adapter with the native runner. Test unavailable operations with the chaos builder and verify a subsequent publication succeeds. Existing contention, load and export checks cover concurrent writes, timing and round trips.

At 510c6a0 a temporary Linux overlay preserved the Windows pathname construction and replaced the move syscall with Linux no-replace rename. TestExportReusedDirectory failed because the adapter moved the unrelated stage under the retired pathname. The Windows adapter now opens staging and renames it relative to the same directory handle. UTF-16 lengths come from the native counted string.

Linux make test-export and make check passed, including 32 publishers, interrupted input, failed linking, recovery and the 100,000-frame export load. Aggregate coverage was 96.5%. The explicit mutation for dropping link errors was killed. Gremlins selected no changed mutants on Linux. Windows amd64 compilation, vet and export lint passed. Native directory reuse, Unicode, replacement, status mapping and three Windows overlay mutations await CI approval. Physical removable media remain untested.

### Export timestamp range

- [x] Reproduce signed and large second offsets changing during selection export and reopen.
- [x] Preserve exact nanoseconds using PCAPNG interface offsets when epochs cannot be represented directly by the packet writer.
- [x] Verify conversion boundaries, timed and untimed records, malformed sources and repair, load, stress, mutation, terminal and repository checks.

Keep packet order, labels, link types and source bytes unchanged. Separate interface descriptions are necessary when a single nanosecond timestamp range cannot cover the selection.

At ccb96e8 a packet just before 1970 reopened in 2554 and a packet from 2603 reopened in 2019. Plan the timestamp origin per section. Use signed interface offsets with 33-bit windows of whole seconds to keep the writer's relative nanoseconds representable. Frames spanning multiple windows may require more than one interface description with the same label. Reserve interface zero for untimed packets. Untimed-only sections carry no offset.

On Linux, boundary tests, both packet formats in both byte orders, selection and direct export, source integrity, malformed-file recovery, interrupted writes, contention, 100,000-frame load and offline terminal tests passed. All 11 selected mutants were killed. make check passed with 96.6% aggregate coverage. Windows amd64 and macOS arm64 export tests cross-compiled. Native execution is still outstanding.

### Clock windows and interface identity

- [x] Reproduce splitting adjacent ticks at a 33-bit clock boundary, including reordered input and another interface with a different origin.
- [x] Select the origin using the entire selected range of each interface. Keep ordinary timestamps on the Unix epoch and reserve untimed interface zero.
- [x] Check clock math, mixed files and ordering, invalid input, stress, write fault recovery, export load, mutation and make check.

At 545edc5 two adjacent timestamps across the 33-bit boundary produced two interfaces in both packet orders. An unrelated interface could also shift the boundary. The writer now plans each interface from its selected time range, retaining the Unix origin for ordinary dates. All four regressions passed along with the existing export, offline, recovery, contention, load and terminal checks. The Linux mutation gate against 510c6a0 killed 68 of 68 selected mutants. Strict docs and make check passed (96.6% aggregate). The documentation theme printed its May 2027 end-of-life notice. Windows amd64 and macOS arm64 export tests cross-compiled. Native execution is pending.

### Revisited rewind windows

- [x] Reproduce old replies unlocking exports after navigating away and back.
- [x] Match each result to its pending request and consume it once.
- [x] Verify unit ownership, real JSONL and binary reads, successful and failed exports, delayed errors, rapid navigation, sustained response and mutation coverage.

At 5dc35e9 both archive formats let a superseded read unlock export. Each visit now owns a distinct timestamp pointer, consumed on the first matching reply. Linux tests passed for unsolicited and duplicate messages, both file formats, delayed success and error during binary tail corruption and repair, and 1,000 revisits under ten seconds. The navigation test measures model updates only. make check passed with 96.6% aggregate coverage and mutation killed 3/3 selected changes against 5dc35e9.

### Interface option width

- [x] Reproduce silent option length wrap on initial, added and reserved untimed interfaces. Reject names exceeding the unsigned 16-bit byte length before encoding.
- [x] Verify exact-limit UTF-8 round trips, temporary output cleanup, recovery, unit and integration cases, stress, load and mutation checks.

At b57961c all three interface creation paths published a 65,536-byte name with a wrapped length. Linux encoder and real-file tests now reject it, check cleanup and retry the same path with an exact 65,535-byte UTF-8 name. Direct and indexed export, chaos restoration, stress, load, offline terminal and documentation checks passed. Mutation killed 4/4 selected changes. make check passed with 96.6% aggregate coverage. Native publication verification still awaits CI.

### Export result after a failed retry

- [x] Reproduce stale success after a changed offline input, failed destination and blocked rewind.
- [x] Clear the previous export confirmation on retry while preserving other notices and previous files.
- [x] Check recovery and failure injection, burst presses, race, terminal browsing, load, mutation and repository checks.

At 7f11437 failed writes, truncated input and a pending rewind left a previous export confirmation visible. The UI now tracks which notice belongs to an export and clears it before each attempt. Unrelated notices survive failed attempts. Fault injection covered a missing destination and recovery. Burst presses during a pending read, export load, race and read-only terminal checks passed.

A separate tmux exercise ran the compiled CLI against private copies of PCAP and big- and little-endian PCAPNG fixtures. After a successful export, truncating the fixture caused a visible error without the old confirmation or a second file. Restoring the fixture bytes and modification time allowed a new export. The prior output remained byte-identical. Gremlins selected no mutants for the diff. Four memory-limited controls changing status ownership, clearing and the order of the availability check all failed the intended tests. Make check passed with 97.3% aggregate coverage.

### Explicit timestamps at the Go zero instant

- [x] Reproduce a signed offset landing exactly at the start of year one, in both byte orders and both timed packet types.
- [x] Preserve presence through indexing, summary JSON, navigation, rendering and export while keeping simple blocks untimed.
- [x] Check mixed selections, parallel reduction, signed clock boundaries, malformed-clock recovery, archive export load, race, mutation and repository gates.

At f17cad9 all four signed-offset cases produced one missing timestamp and no time bounds. Explicit packet presence now survives seek, rendering, parallel reduction, JSON and PCAPNG round trips. Both byte orders and packet types passed. Simple blocks remain untimed. Malformed-clock recovery, race, compiled terminal, export load, summary, strict docs and three-million-frame benchmarks passed. Worst reverse seek p95 was 88.86 ms in the final trial. Bounded Gremlins killed all eight selected mutants, with 1,201 skipped. Updated UI fault overlays passed. Windows tests cross-compiled. Final make check passed at 97.3% aggregate. Native CI remains pending.

## Resolve the export parent as supplied

- [x] Reproduce a directory name creating a same-named file on `a1a9633`.
- [x] Share the [capture path checks](../offline-browser/plan.md#preserve-the-callers-file-path) and keep exclusive publication inside the directory chosen by the OS.
- [x] Check the final entry, competing files and stage cleanup on failure and recovery.
- [ ] Verify load and mutation independently.

## Preserve publication cleanup failures

The Windows implementation joined every close result with the rename error. A combined unsupported rename and failed close still looked eligible for a fallback link. Completing the link could erase the close problem and publish the file.

- [x] Reproduce a hidden error with unsupported rename, alone and with an occupied destination.
- [x] Normalize only native unsupported results. Allow a fallback only when no additional error accompanied the rejection.
- [ ] Test both directory and staging handle close failures. Confirm exclusive publication and cleanup still work across supported filesystems.

| Coverage | Scenario |
| --- | --- |
| Unit | Distinguish a native rejection from a joined cleanup failure. |
| Integration | Check original, stage and target entries after real directory operations. |
| Positive | Link after a clean unsupported rename. Retain direct no-replace behavior. |
| Negative | Preserve every error and refuse fallback when a close fails. |
| Stress | Keep one winner among competing publishers and preserve the exact prior contents. |
| Chaos | Inject close and link errors and restore a working destination. |
| Load | Run the existing 100 synchronized exports within ten seconds. Include HDD results separately. |
| Mutation | Restore the broad fallback, drop close errors and check the raw unsupported sentinel. |

On `95794cf`, four publication checks failed before the fix. An unsupported rename joined with a close failure could reach the link operation and a wrapped operating system error could lose its cause.

Linux passed unit, real directory integration, successful fallback, combined failures, competing publication, injected close faults with recovery, and the 100-export load test. The full Linux checks reached 97.9% aggregate coverage. All focused fault injections and four generated mutants across this batch were killed against `95794cf` under 4 GiB without swap. No changed mutation site was skipped. Windows handle tests and mutation cases compile, but require native execution. The separate physical HDD test and full branch mutation run remain open.
