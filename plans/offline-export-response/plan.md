# Offline export response

Keep the browser usable while exporting a large PCAP or PCAPNG selection. Start a single export of the selection visible when the user presses `e`. Allow navigation and filtering without changing that selection. Finish pending work before closing the borrowed capture. Preserve exclusive publication and diagnostics.

- [x] Measure the current export delay with the compiled browser on a read-only mount and write a failing model test.
- [x] Use the existing Bubble Tea command and message loop to report progress and completion. Leave live capture and the file format unchanged.
- [x] Exercise failure, retry, shutdown, concurrent navigation and an older completion delivered after a new request.
- [x] Verify the complete export and response latency on the rotational workspace, document the behavior and run the local gates.
- [ ] Verify the repository-wide mutation gate and hosted platform tests.

The offline index and completed match slices are immutable. Keep them alive through the write without copying payloads. Finish a requested export on quit as in the synchronous browser. No new dependencies or configuration. No open design questions.

| Category | Scenario | Result |
| --- | --- | --- |
| Unit | Current, stale and unsolicited replies with the same output name and an intervening error | Passed |
| Integration | Compiled Linux browser, private read-only input mount, separate output directory and independent PCAPNG reader | Passed |
| Positive | Filtered, flow-selected and empty exports with the original packet order | Passed |
| Negative | Missing directory, changed source, stale result and both shutdown orderings | Passed |
| Stress | 2,048 duplicate keys, changed selection, concurrent navigation and quit during I/O | Passed |
| Chaos | Stall the second frame, change the source, verify stage cleanup, restore and retry in place | Passed |
| Load | Three million 1 KiB TCP payloads per source format on the rotational drive. Two complete export trials per format, including the exit check in the last trial | Passed |
| Mutation | Bounded Gremlins against `d07bb20` and six explicit mutations | Passed. All nine generated mutants and all six explicit faults detected |

At `d07bb20` the ten-packet model test found a completed output before the key handler returned. The handler returned no command. The filtered flow and quit tests also failed. On the rotational drive the compiled browser took 44.28 seconds for PCAP and 45.73 seconds for PCAPNG to show the first response to `e` after indexing three million frames.

One Bubble Tea command now owns the original file, match offsets and output path. The model accepts the completion only for that request. A second keypress cannot start a concurrent export. Quit shows a finishing screen until the result arrives. A direct terminal exit and the command share a single write through `sync.OnceValues` so a lost command or result cannot close the file early.

Ten race-enabled repetitions passed. Changing filters and pressing `e` another 2,048 times left the original flow selection intact. An interrupted source after one staged packet left no output and recovered on retry. A late result for a different job with the same name left the current job unchanged.

The first [terminal export checks](../../docs/performance.md#navigation-during-export) verified all six million frames. Adding timing for the final quit message revealed that the test reader rejected a valid one-line screen and accepted an incorrect final cursor position. A direct PTY trace and a failing fragmented-input test reproduced both cases. For this screen the reader now requires both home commands, the full message and erasure of the previous table. The multi-line checks still require their numbered cursor command.

In the corrected run feedback for `e` and `q` took under 18 ms in both formats. Both directions of navigation stayed below 18 ms at p95. Every packet matched again after exit and the read-only mounts reported no mutations.

Six additional three-million-frame terminal trials covered PCAP, PCAPNG, mixed protocols, clock reversal and missing timestamps. All 60 p95 measurements passed. The slowest was 66.72 ms. Initial indexing took up to 25.95 seconds and is outside these response times.

Strict documentation and `make check` passed at 97.7% aggregate and 99.3% UI coverage. Ten consecutive uncached test suites passed all eight packages with 32 workers. The Windows amd64 CLI and both sets of eight test executables cross-compiled. Store, filter and export checks compiled for Intel and Arm macOS. Native execution still needs CI. The equivalent PCAPNG tracker mutant in the wider diff still needs a decision.

## Keep offline export failures visible during packet inspection

During review of `c817c64`, starting a detail request and finishing its read both replaced the table error. Either action could erase a failed export before the terminal displayed it. The filter footer also described `q` as quit while the loading prompt used it for cancel.

- [x] Reproduce every order of detail and export replies, including cancellation, stale replies and two simultaneous failures.
- [x] Keep the export error until the next accepted export. Clear only the previous detail error when another read starts.
- [x] Make key hints match the action during loading, editing and ordinary browsing.
- [x] Verify the table, real output paths, read-only terminal, latency, race and mutation gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Route two independent operations in each event order. |
| Integration | Start a real selection export, inspect a packet and reopen the successful retry. |
| Positive | Return to a table showing the export result and clear the error on an accepted retry. |
| Negative | Preserve both I/O errors, ignore stale replies, and display only the active quit or cancel action. |
| Stress | Cancel repeated detail selections around one pending export without duplicating errors or reading an old reply. |
| Chaos | Remove the output directory and restore it. Independently invalidate the source while detail is pending. |
| Load | Run compiled read-only workflows and sustained model and terminal checks. |
| Mutation | Erase the early and late export error, or restore the conflicting help text. Require every change to fail a test. |

Three event orders lost an export failure and two showed conflicting key hints before the fix at `95794cf`. Seven orders now cover detail and export outcomes, including simultaneous failures. The Linux unit, integration, positive, negative, stress and injected fault cases passed, including a successful export after restoring its directory. Each scenario also exercised 128 cancelled reads.

Ten focused race runs with 32 workers passed. A stalled detail read allowed 4,095 selections at 0.690 ms p95. All seven compiled Linux capture workflows passed on read-only mounts. Linux `make check` passed with 97.9% aggregate coverage. Explicit mutation checks and all four generated mutations across this batch passed under 4 GiB without swap. Full workload and native CI results are pending.
