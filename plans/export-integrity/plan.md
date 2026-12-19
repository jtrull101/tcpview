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

- [ ] Verify native CI after push. Physical FAT and exFAT volumes remain untested.
