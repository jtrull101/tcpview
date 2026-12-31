# Preserve recent packets on quit

Persist the active ring in arrival order on keyboard exit. Share the interface switch writer so evicted packets stay unique. Close the source first and report write failures after the terminal exits.

- [x] Reproduce loss on q, picker quit and Ctrl+C.
- [x] Flush the active ring once and propagate errors.
- [x] Verify unit transitions, filesystem readback, positive and negative paths, ring overflow, injected storage faults, sustained writes and changed-code mutation tests.

Open question is how much queued source data to drain in a future independent capture pipeline. This change covers packets already accepted by the model.
