# Reliable command output

A command that cannot report its result or diagnostic should return an I/O failure. Keep successful text and exit codes unchanged. Remove the global exemption for formatted writes after handling their errors. Require the executable checks for both private builds and staged binaries.

- [x] Reproduce a successful version exit on read-only stderr, and usage errors that lose their diagnostic.
- [x] Use one checked line writer for version, argument, runtime and shutdown messages. Keep version on stderr and reports on stdout.
- [x] Check for complete writes, including short JSON writes and writers returning both a count and an error.
- [x] Require a failed archive close to return status 1. Preserve both diagnostics when the terminal also failed.
- [ ] Run existing executable, summary, load, fresh race and mutation checks without a formatted-write exception.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare exact messages and requested exit codes. |
| Integration | Run the compiled binary with a read-only descriptor as stderr. |
| Positive | Check normal version, validation, archive and summary output. |
| Negative | Detect a broken descriptor, a short write and an error reported after a full byte count. |
| Stress | Exercise repeated large messages and simultaneous independent output writers. |
| Chaos | Replace a failing diagnostic stream with a healthy one and verify output recovers. |
| Load | Run the sustained CLI summary workload and existing argument matrix. |
| Mutation | Ignore write errors or byte counts and require the exact failure code. |

## Output and shutdown on Linux

At `b01cf95`, a read-only stderr left version at 0 and four usage errors at 2. A silent short JSON write returned 0. A failing final flush after a successful terminal exit printed the failure but returned 0. The new checks failed on each case before the fix. Both unchecked formatted writes and a missing named executable test initially passed the old gates.

| Coverage | Result |
| --- | --- |
| Unit, positive and negative | Passed for broken stderr, short reports with and without an error, full writes reporting a failure, normal help and both shutdown errors. |
| Integration | Passed for native and staged static libpcap executables. Read-only terminal browsing, shutdown, Windows vet and Windows test compilation passed. |
| Stress and chaos | Passed for three parallel fault modes, 16 failed and recovered pairs each with a 256 KiB argument, recovery on a fresh command and combined terminal and close failures. |
| Load | Five filtered 10,000-frame reports passed. The 32-worker race suite failed the separate live decoder and index gates, at 5.094 and 10.736 seconds. |
| Mutation | All three targeted edits and the full explicit suite passed. All five generated changes relative to `b01cf95` were killed with 4 GiB and no swap. All 1,723 skipped sites were outside changed lines. |

The strict guide and lint checks passed. Full verification remains open pending the original race deadlines and native CI.
