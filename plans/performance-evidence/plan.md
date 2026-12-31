# Capture performance evidence

Measure the real pipeline, ring, archive, and UI together using synthetic decoded frames. Keep the opt-in workload separate from race-instrumented CI timings.

- [x] Record the existing isolated baseline and identify the backing filesystem.
- [x] Measure drained throughput, burst loss, disk footprint, sampled heap and p95/p99 key handling and rendering.
- [x] Validate all frame destinations and run the standard gates.

The user chose 100,000 frames/s with 1 KiB TCP payloads and p95 UI response under 100 ms. Offer 105,000 frames/s to include drain in the ten-second budget for a million packets. Verify successful writes and burst overflow, concurrent rendering, injected archive failures in the existing pipeline suite and changed-code mutation coverage. The synthetic source cannot establish a live capture rate or terminal paint latency.

## Baseline

The Linux amd64 host uses an AMD Ryzen 7 3800X and an ext4 workspace. The original writer sustained 17,419 1 KiB frames/s on the workspace filesystem. The CPU profile spent 66% of sampled time checking retention. The existing benchmark used tmpfs and measured 45,133 frames/s. These are different workloads.

- [x] Batch queued writes, keep JSON lines readable and check retention before acknowledgment.
- [x] Reproduce queue overruns at the target input rate with decoded TCP packets.
- [x] Bound raw buffer capacity and handle the measured 321 ms storage stalls.

## Queue policy decision

The 10,000-frame, 16 MiB candidate could not absorb the observed stall. At an offered 105,000 frames/s the deterministic 321 ms test submitted 33,705 evictions, of which 23,705 were dropped. A temporary build with 50,000 frames and a 64 MiB raw buffer limit passed the same test. That build processed a million TCP frames including shutdown at 102,909 frames/s and 4.17 ms p95 with no drops. The longest observed write in that run took 147 ms. Raw limits exclude packet metadata, the live ring and Go runtime overhead.

The 16 MiB candidate passed the standard checks at 95.6% aggregate coverage and killed 36 of 36 changed-code mutants. Performance tests run separately. After deciding the memory policy, rerun all gates including the stall, sustained and burst workloads. Live NIC, terminal paint and deployment hardware remain unverified.

## Approved policy

The approved limits are 50,000 queued frames and 64 MiB of raw buffer capacity including in-flight writes. A full queue rejects archive evictions while live capture continues. The 321 ms backlog test drained all 33,705 frames. One million decoded TCP frames with 1 KiB payloads completed in 9.657 seconds including shutdown, at 103,557 frames/s and 4.41 ms p95 model response, with zero drops or failed writes. The longest write in that run was 8.67 ms.

Concurrent writer-paced and burst tests each wrote 1,048,576 synthetic 1 KiB frames with zero drops. The paced run measured 179,118 writes/s. The burst drained at 208,310 writes/s. The process heap reached 74,518,264 bytes in samples across both tests. Each retained 33,270,807 bytes on disk under a 32 MiB cap. Results depend on host and storage load.
