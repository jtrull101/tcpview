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
