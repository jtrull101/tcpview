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
