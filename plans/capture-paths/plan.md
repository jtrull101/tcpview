# Capture paths during file replacement

Keep archive reads, rotation, retention and PCAPNG export responsive if a directory or segment changes type. Unix must reject a FIFO without waiting for a peer and leave substituted nonregular files intact.

- [x] Reproduce blocked directory opens and eviction of a pipe or empty directory on Linux.
- [x] Require a directory when opening a capture root. Preserve confinement, ordinary relative paths and the empty path error.
- [x] Open eviction candidates without blocking and check their type before unlinking. Preserve the writer lock and the two-file, 64 MiB close limits.
- [x] Verify recovery, load, mutation, portability and the full repository checks.

Use real files under per-test temporary directories and the existing shared chaos framework. Keep Windows directory resolution and byte locking unchanged. No open design questions.

| Category | Check |
| --- | --- |
| Unit | Reject an empty root, a file or a FIFO and accept a directory |
| Integration | Open an archive, rotate a segment and export PCAPNG on the local filesystem |
| Positive | Restore a real directory and ordinary segment and resume writing and eviction |
| Negative | Return the typed failure without removing the replacement |
| Stress | Repeat without a FIFO peer and check close bounds under load |
| Chaos | Replace the target during a retention or rotation attempt, then restore it |
| Load | Verify retained frames under continuous capture and confirm latency and drop counts |
| Mutation | Remove directory and regular-file guards and run bounded Gremlins |

## Linux checks against `5bd2a3d`

The original listing, capture read, rotation, eviction and export each blocked on a named pipe until the fixture opened a peer after five seconds. When a peer was available, eviction deleted the pipe. A separate case deleted an empty directory substituted for a segment.

Unix capture roots now require a directory during path resolution. The empty path remains invalid. Eviction uses the same confined nonblocking opener as capture reads and checks the resulting descriptor before taking a regular-file lock. The lock still checks ownership and size after waiting for closing capacity.

| Category | Result |
| --- | --- |
| Unit | Passed ten race runs for empty, relative, absolute, terminated and root paths |
| Integration | Passed rotation, listing and PCAPNG destination checks on real files |
| Positive | Passed write and reopen after restoring the directory |
| Negative | Passed typed directory and eviction errors. Both nonregular targets remained intact |
| Stress | Passed three race runs with 2,048 attempts per path for each of the Linux and portable Unix openers. Retirement limits passed |
| Chaos | Passed directory substitution with a regular file and with a FIFO, followed by recovery |
| Load | Passed both million-frame retention trials with zero losses and verified retained sequences. Rates were 104,965 and 104,961 frames/s, with model p95 of 4.12 and 3.95 ms rounded up |
| Mutation | Passed four of four selected Gremlins mutations in a 4 GiB scope and eight explicit reversions of the path and type checks |

An initial diagnostic used the portable opener without the Linux access-time option for a Linux-only access-time test. That assertion failed as expected for the substituted implementation. The native Linux access-time tests passed three race runs. Both implementations passed the Unix path suite on Linux. Staged Linux packaging and `make check` passed with 97.7% aggregate coverage. Windows amd64 built all eight test packages with and without performance tags. Darwin amd64 and arm64 built store, filter and export tests. These builds and vet do not establish native behavior.
