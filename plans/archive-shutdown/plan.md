# Preserve recent packets on quit

Persist the active ring in arrival order on keyboard exit. Share the interface switch writer so evicted packets stay unique. Close the source first and report write failures after the terminal exits.

- [x] Reproduce loss on q, picker quit and Ctrl+C.
- [x] Flush the active ring once and propagate errors.
- [x] Verify unit transitions, filesystem readback, positive and negative paths, ring overflow, injected storage faults, sustained writes and changed-code mutation tests.

Open question is how much queued source data to drain in a future independent capture pipeline. This change covers packets already accepted by the model.

## Partial batch failure

- [x] Reproduce loss of later buffered records after an invalid timestamp in both formats.
- [x] Flush the final ring using batch writes, preserving order, errors and failure counts.
- [x] Measure time through delivery separately from shutdown. Keep both within the original end-to-end deadline.

Unit and integration use the real ring and disk. Positive and negative assertions distinguish valid records and malformed timestamps. Existing missing directory and failed write tests cover chaos. Stress and load combine a full ring with the million-frame terminal runs. Mutation targets resetRing.

A malformed timestamp at index 500 left only 500 of 999 valid packets on disk in both formats. The new flush uses the same 128-record limit as the archive queue. Both formats now retain all 999 valid records in order and report one failed record. Race-enabled shutdown and pipeline tests passed and all six generated mutants were killed against 2325dbd.

The pre-change default inspection trial spent 254.34 ms in shutdown. After batching, two successful runs spent 61.17 and 61.91 ms. A third run incurred archive drops and spent 2.10 seconds draining. Sustained load reliability remains open in the terminal performance plan.
