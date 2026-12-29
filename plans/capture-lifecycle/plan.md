# Capture lifecycle

Keep capture handles owned through asynchronous switches and preserve write diagnostics through exit.

- [x] Reproduce quit before, during and after open and a failed drain during a switch.
- [x] Close abandoned handles and separate drain errors from open errors.
- [x] Reproduce cross-session segment eviction and incorrect time pruning.
- [x] Verify concurrent session isolation and deferred reads bounded to snapshot lengths.
- [x] Verify unit, integration, success, error, stress, injected faults, load and mutation coverage.

Open question is how best to present partial history in a past-session picker.

- [x] Verify repeated picker submissions await the same pending drain even when results arrive in reverse order.
- [x] Reject a segment unlinked or replaced before the writer acquired its lock.

- [x] Verify session rewind reports a segment evicted between snapshot and decode, while directory-wide readers keep their existing best-effort behavior.

## Clean up after archive startup fails

An explicitly selected SSH interface can already be streaming when local archive setup fails. Stop that source before returning to the caller. Keep both errors visible, preserve successful shutdown and keep failure injection local to each concurrent command.

- [x] Reproduce an active source surviving a real archive directory error, with empty and full source buffers.
- [x] Drain the abandoned model on that error. Join the source and setup errors even when the terminal never starts.
- [x] Give each invocation its own dependencies so discovery, terminal and storage failures can overlap in tests without a process-wide lock.
- [x] Verify startup recovery, normal terminal exit, SSH replay, race safety, and both mutation stages.

| Coverage | Scenario |
| --- | --- |
| Unit | Check source close counts, empty channels and startup failure status. |
| Integration | Reject a real file in place of the archive directory and reopen a clean archive after recovery. |
| Positive | Run the terminal once on recovery and read all buffered frames back in order. |
| Negative | Combine invalid archive storage and a failing source close, with both diagnostics visible. |
| Stress | Fill the 1,024-slot SSH source and overlap independent CLI invocations. |
| Chaos | Inject a file instead of a directory, restore a working location and launch again. |
| Load | Keep the existing drain, repeated CLI and authenticated SSH stream workloads. |
| Mutation | Drop shutdown or its result. Require the new regression to reject both. |

All three startup cases first returned with zero source closes and the full buffer still held 1,024 packets. Unit, integration, positive, negative, stress, chaos and load tests passed in ten 32-worker race runs after the change. Authenticated replay and live SSH interruption recovered all 2,048 frames per session after a half-close, a silent peer and a private link outage. Both explicit rollback faults and all three selected changed-line mutants were caught under the 4 GiB no-swap limits.

Reversing the setup result exposed a separate flaw in the idle test source. Its close left both streams open. A two-close regression first failed on both streams, then passed in all ten runs. Replaying the inverted condition now reports the exit code mismatch immediately. The previous run took a minute waiting for the test timeout.
