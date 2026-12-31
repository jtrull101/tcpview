# Headless capture summary

Allow a read-only PCAP or PCAPNG file to produce the offline dashboard as one JSON object on standard output. Apply the same optional display filter. Do not start the TUI, configure an archive or expose packet contents, endpoints, paths or DNS names in the report.

- [x] Share typed aggregation between the dashboard and CLI.
- [x] Validate flag combinations, empty results, timestamps, truncated data and output errors.
- [x] Compare reference PCAP and PCAPNG, exercise large reports, injected output failure, mutation and standard checks.

Unit coverage uses mixed protocol records. Integration uses real files and CLI arguments. Positive and negative cases cover valid filters, malformed input and errors. Stress and load check bounded aggregate output on repeated captures. Chaos verifies recovery after a failed write. Mutation targets changed production code.

The Linux binary ran with stdin disconnected. The HTTP client filter selected five frames and 410 wire bytes, one SYN, one FIN and no SYN-ACK. An invalid filter returned 2 with empty stdout. The test suite covers PCAPNG, empty results, output failure and recovery, timestamp extrema and five 10,000-frame UDP reports under ten seconds.

The Windows amd64 executable and CLI tests cross-compiled. Native Windows and macOS runs remain outstanding. The report size depends on protocol count. The in-memory index and selected positions still grow with packet count. All 20 changed-code mutants were killed against d319e7c after adding direct capture-package coverage.

## Platform CLI audit

- [x] Include a compiled executable test without terminal input in the existing Linux, Windows and macOS test jobs.
- [x] Check PCAP and PCAPNG summaries, malformed captures, invalid filters, output separation and unchanged files.

Integration and positive cases compare compiled output with known fixture counts. Negative cases validate process exits and diagnostic streams. Unit, stress, chaos and load reuse the summary suite. No production code changes require additional mutation testing.

All five executable cases and make check passed on Linux. Windows amd64 tests cross-compiled. Native Windows and macOS verification awaits CI.

## Read-only executable audit

[macOS](https://github.com/jtrull101/tcpview/actions/runs/50553471395/job/155987533343) and [Windows](https://github.com/jtrull101/tcpview/actions/runs/50553471395/job/155987533765) ran the full root package successfully on merge b9978be of 510c6a0 into cc189b0. Both included the untagged five-case compiled summary test from 531c39a. This evidence predates the extended timestamp work.

- [x] Demonstrate whether a new archive, a byte-identical file replacement and a changed modification time escape the existing compiled CLI checks.
- [x] Assert file identity, mode, modification time, source bytes and directory contents across success and error paths. Use an isolated archive destination and verify the existing default invocation too.
- [x] Run compiled integration, positive and negative cases, output recovery, load and stress, direct mutation controls, cross-compilation and make check. Native CI remains separate.

The original CLI test accepted all three faulty builds. The strengthened test identified each side effect independently. The child process uses private cache, home and temporary locations. A handle snapshot records source identity before launch because Windows can resolve path-based identities lazily. All seven executable cases, output failure and recovery, repeated 10,000-frame reports, and make check passed on Linux (96.6% aggregate). Gremlins selected no test-only mutants. Direct overlays detected added directories, identical-content replacement and changed modification times. The Windows amd64 suite cross-compiled. Updated native Windows and macOS runs await CI.

## Native summary truncation controls

- [x] Pair valid and truncated captures for both PCAPNG byte orders in the compiled summary command. Check the reported record, source identity and directory contents.
- [x] Verify local runs, a negative control, race, cross-compilation and repository checks. Native platform checks remain pending.

At d51192b both reference files produced two matching UDP packets. Removing the final byte required exit 1, no stdout and a record 4 diagnostic even with an explicit archive path. All eleven executable cases passed under the Linux race suite. A temporary overlay returning the bare unexpected EOF reproduced false success in both damaged cases. The Windows amd64 root test executable cross-compiled. This does not establish native behavior.

The bounded mutation target selected no production mutants for this test-only change. The explicit EOF fault failed both regression cases. Local make check passed at 97.3% aggregate coverage.

## Ambiguous input selection

- [x] Reproduce ignored capture paths in interactive and summary commands. Reject repeated read flags and positional extras before opening any input.
- [x] Verify both modes, unchanged files, one-file summaries, load, injected faults, mutation and repository checks.

At b54d9d3 the two interactive cases attempted to open an input and three ambiguous summaries exited successfully with 423 bytes each. All five now exit 2 without stdout. The race-enabled offline and summary suite, including repeated large reports and recovery from truncation and output errors, compiled terminal tests, strict docs and make check passed (97.3% aggregate). All three selected mutations were killed, with 1,204 skipped by the diff filter. Windows amd64 tests cross-compiled. Native CI remains pending.

## Single summary filter

- [x] Check whether a second filter silently discards a restrictive or invalid first selection.
- [x] Reject ambiguous filters before opening the source. Preserve an omitted or explicitly empty single filter and multi-term expressions.
- [x] Verify CLI, fault recovery, load, mutation, docs and repository checks.

At 558a227 all four duplicate cases returned 423-byte reports. Each now exits 2 with no report. The race-enabled summary and offline tests, compiled terminal and summary suites, strict docs, Windows amd64 test cross-compilation and make check (97.3% aggregate) passed. Gremlins selected zero mutants. All four duplicate cases killed a manual Go overlay that left the seen flag false. Native CI remains pending.

## Reject ambiguous capture sources

- [x] Reproduce a bare path, repeated remote selectors and missing hosts reaching live configuration.
- [x] Reject ambiguity before loading configuration or invoking any capture source. Preserve valid single-source invocations.
- [x] Check process exit, stream isolation, remote and local selection, malformed inputs, load, mutation and repository gates.

At 08b443d nine ambiguous argument lists reached the invalid configuration fixture and exited 1. The invalid configuration prevented accidental live capture. All now exit 2 with empty stdout and a source diagnostic. Version output retains its existing early return.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Direct CLI dispatch for nine invalid source combinations | Passed |
| Integration | Compiled CLI exit and stream checks, Linux private read-only terminal mounts | Passed |
| Positive | Local picker, single host and interface, PCAP and PCAPNG | Passed |
| Negative | Extra paths, empty host, repeated selectors, missing host for remote options | Passed |
| Stress, load | Existing repeated 10,000-frame headless summaries and bounded output | Passed |
| Chaos | Invalid config tripwire, truncated source and restoration | Passed |
| Mutation | Two explicit remote-selector replacements detected, seven selected Gremlins mutations killed and 1,276 skipped | Passed |
| Native verification | Windows x64 test binary cross-compiled. Native Windows and macOS execution awaits CI | Blocked |

### Native summary evidence

- [x] Reproduce a skipped case with successful command status and require explicit evidence for the executable, malformed metadata and summary tests.
- [x] Exercise the same runner on Linux and check placement in the three native jobs.

At d06a734 a skipped result and an unrelated pass returned success from make test-summary. The regression test failed before introducing the shared runner. A second negative control demonstrated that a parent pass alone could hide a missing child. The runner now requires all 45 named results in the native jobs.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, negative | Reject each missing result with a skipped test and a similarly named pass | Passed under race detection |
| Integration, positive | Native Linux command including eleven executable cases and six malformed metadata cases | Passed |
| Chaos | Return failure after successful test output | Passed |
| Stress, load | Existing repeated 10,000-frame summaries and bounded output | Passed |
| Mutation | Remove one executable requirement and each native workflow step separately | All four detected. Bounded Gremlins selected no production Go changes and skipped 1,331 |
| Platform | ShellCheck, actionlint and Windows amd64 test cross-build | Passed locally. Windows and macOS execution blocked pending publication and runners |

### Source selection in native and staged checks

- [x] Reproduce acceptance of omitted source-selection results and require both suites and every child in the shared native command.
- [x] Check runner failures and mutations, run the Linux executable and staged static build, verify multi-interface isolation and record platform limits.

At a247185 the summary runner accepted a missing source-argument suite. A successful no-op executable also passed all five multiple-file cases. Both suites now check the parser and the executable.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Exact results and valid reports | Passed with race-enabled runner checks |
| Negative | 14 invalid source combinations, usage status, diagnostic and empty stdout | Passed three times under race detection |
| Integration | Native and staged static Linux CLI | 61 named results passed on each |
| Stress, load | Existing repeated 10,000-frame reports and 32 sections with 32 interfaces each | Passed including flow isolation after export and reopen |
| Chaos | Successful no-op executable and nonzero runner after successful output | Both rejected |
| Mutation | Remove repeated-file and repeated-host requirements independently | Both caught. Bounded Gremlins selected no production Go mutants and skipped 1,346 |
| Platforms | Windows amd64 test compilation passed | Native Windows and macOS blocked pending publication and runners |

### Reserved classic link flag

- [x] Require the compiled executable to return status 1, identify the invalid link field at record 1 and produce no JSON. Preserve the fixture contents, identity and metadata and create no archive.
- [x] Fail the release smoke test if the exact new subtest is absent. A similarly named pass is insufficient.

The Linux CLI from before the parser change returned success. The test runner also passed when the required result was missing. The new binary passed all 62 named checks both locally and in `make test-static`. Running the same script against the earlier executable rejected it for the missing pass. See [the parser coverage](../offline-browser/plan.md#classic-pcap-reserved-link-flags).
