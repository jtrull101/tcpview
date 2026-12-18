# Draft PR 27 review log

Base cc189b0b7124ed53b8055388efe2774b124ff432. The first head was 4eb7f1376bc2995a4defa2a1458bf6920f47fd35.

| Pass | Scope | Evidence and result |
| --- | --- | --- |
| 1 | Source ownership and shutdown | Findings. Quit leaked pending opens in all three interleavings. A failed drain prevented switching. Window held the commit lock through decoding. The lifecycle tests reproduce the two exit issues and the archive boundary test verifies fixed-length reads. |
| 2 | Archive retention | Findings. With two active writers the first reader returned zero of two frames. The directory reader also missed a frame when a second session started inside the first. |
| 3 | Installer compatibility | Clean after verification. The tag workflow predates checksums, but the GitHub release API confirms v0.1.0 publishes SHA256SUMS. Keep the documented pin. |

The corrective revision resets the streak. No merge requested.

## Head 290a24d79ada45b93637859f8ae975fa96a481c5

| Pass | Scope | Evidence and result |
| --- | --- | --- |
| 1 | Pending interface ownership | Finding. Delivering a second picker submission before the first let the new source bypass drain. Reproduced in TestRepeatedPickerSubmit. |
| 2 | Session selection | Clean. The reader filters the capture suffix before pruning and checks adjacent session IDs. |
| 3 | CI configuration | Clean. Four CI jobs and the release job use 1.27.4. Full checkout history supplies the base for both mutation thresholds. |

The picker correction resets the count.

## Head 4eaaaaa3aa1c8e1d36e5817db5aa85c638df7809

| Pass | Scope | Evidence and result |
| --- | --- | --- |
| 1 | Picker ordering | Clean. Repeated Enter uses the same memoized drain and both success and error preserve the prior failure. |
| 2 | Rewind boundaries | Clean. The commit lock spans pending capture and file lengths. Decoding uses those byte limits. |
| 3 | Installer fixture isolation | Clean. Temporary fixtures and local commands keep downloads offline. Each injected regression requires unintended replacement. |
| 4 | Backpressure | Clean. The stalled writer test asserts exact failure and overflow counts and FIFO order. |
| 5 | Export creation | Clean. Exclusive creation and Unix permissions checked with a pre-existing file. |
| 6 | CI compatibility | Clean static review. Go 1.27.4, lint v2.15.0, pinned actions and full mutation thresholds. |
| 7 | Shutdown handoff | Clean. Shared first read preserves queued and already-read frames once. |
| 8 | Concurrent retention | Finding. Another process can unlink a newly opened segment before flock. Both missing and replaced paths reproduced in TestSegmentPinRace. |
| 9 | Installer format | Clean. Literal asset comparison rejects duplicates and follows the release manifest format. |
| 10 | Rewind export | Clean. The guard blocks pending, corrupt and failed reads before file creation. |

The segment identity correction resets the count.
