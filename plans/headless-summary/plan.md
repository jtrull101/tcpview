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
