# Capture pipeline

Keep packet processing independent of terminal rendering and disk latency. Bound pending writes and count every rejected or failed eviction. Preserve existing memory retention and drain accepted work at shutdown.

- [x] Reproduce stalled ingestion and missing capture health in a source-driven test.
- [x] Add a bounded writer and a source consumer with a read-only progress snapshot.
- [x] Integrate UI refresh, shutdown, switching and rewind with background ingestion.
- [x] Measure throughput and p95 time to accept a frame on a synthetic source.
- [x] Verify isolated counters, real archive integration, healthy and closed sources, overflow, injected writer stalls and failures, sustained load and changed-code mutation coverage.

Session isolation will use an independent plan. Kernel counters need source-specific support. Queue losses refer only to archive evictions.

## Verification scope

- The synthetic load test accepts 100,000 frames into a 1,000-frame ring with a five-second total budget and a one-millisecond p95 budget. A local run on Linux amd64 (Ryzen 7 3800X) measured 3,385,226 frames/s and 280 ns p95. This measures the in-memory path only.
- The archive benchmark processes 1,024 synthetic 1 KiB frames per batch through the writer and waits for drain. A local temporary-directory run measured 41,697 frames/s. Filesystem cache and host load affect this result.
- Injected stalls hold the first archive write until ingestion completes. Full and overflowing queues are tested with both successful and failed first writes. Releasing the writer must drain every accepted frame in order.
- Test the initial read in both states, queued at the source and waiting for UI delivery. Share that read between the capture command and shutdown so neither can lose or duplicate the first packet.

Real NIC and SSH loss accounting, sustained device throughput and end-to-end keyboard latency still need separate measurements. The queue bounds frame count, not a byte budget.
