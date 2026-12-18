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
