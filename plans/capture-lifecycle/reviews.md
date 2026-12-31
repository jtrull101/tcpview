# Capture review log

## Draft PR 27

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

## Head 02512c5459c214eefc35755e53fe9bedb0b0fd73

All ten delegated static reviews are against base cc189b0b7124ed53b8055388efe2774b124ff432. Local regression checks corroborate the findings. Hosted checks are independent.

| Pass | Scope | Evidence | Result |
| --- | --- | --- | --- |
| 1 | Unix lock ownership | TestSegmentPinRace exercises missing and replaced entries after lock acquisition. | Clean |
| 2 | CI security | Go 1.27.5 across jobs and release, lint 2.15.0, enforced scanners. | Clean |
| 3 | Pending open ownership | TestQuitPendingSwitch covers all three shutdown interleavings. | Clean |
| 4 | Session isolation | Filtering precedes time pruning, which compares segment IDs. | Clean |
| 5 | Installer failure | Five invalid manifest cases preserve the original binary. | Clean |
| 6 | First packet and quit | Memoized first read and single consumer pass handoff and repeated exit tests. | Clean |
| 7 | Rewind consistency | TestArchiveReadBoundary checks byte limits while the writer resumes. | Clean |
| 8 | Export creation | Exclusive creation, mode 0600 and close errors checked. Windows ACLs unverified. | Clean |
| 9 | Retention | TestLaggingDirectorySize checks open and closed file totals. Busy segments do not reduce totals. | Clean |
| 10 | Superseded drain | TestRepeatedPickerSubmit verifies prior loss reaches exit. | Clean |

## 092bffa8ae3fea8938e462d281a05f7c0d18d12a against cc189b0

Passes 1–2 verified directory type handling and active segment pinning. Pass 3 reproduced silent session history loss after snapshot eviction. TestSessionSnapshotEviction now checks both readers and recovery. Passes 4–10 checked batch failure counts, discovery deadlines, libpcap lifetime, reconnect transitions, installer checksums, export permissions and cap validation. The snapshot change requires a new review sequence.

## Draft PR 28 at c817c64d363dd6ef191ff0618322adc1cf439c11 against 2b61a35e88278b5f2d6ae6cd5984eb6a4cab7d02

The following delegated passes examined the draft branch. Findings reset the review count. The independent Linux mutation job also found equivalent signed arithmetic in the timestamp conversion.

| Pass | Scope | Evidence | Result |
| --- | --- | --- | --- |
| 1 | Packet clock order and export | `clockInstant` rejects overflow in biased addition and the epoch shift. `TestOfflineClockReference` compares 8,960 cases against exact arithmetic. | Clean |
| 2 | Live buffer lifetime | gopacket v1.8.1 allocates a separate buffer in `ReadPacketData`. The source serializes statistics with close and retains the frame through decode. | Clean |
| 3 | Offline record bounds | Classic and next-generation readers validate snap lengths, block endings and captured versus original lengths before committing an index. | Clean |
| 4 | Archive directory replacement | `WriteQueued` can append to a detached handle while `enforceTotalCapLocked` lists and evicts in a replacement directory. | Finding |
| 5 | Concurrent detail and export | Starting detail clears the visible error. A later detail result can overwrite a failed export before redraw. | Finding |
| 6 | Publication cleanup | On Windows, `renameExclusive` can join a close error with unsupported rename. A successful link fallback can mask that failure. | Finding |
| 7 | Summary input and privacy | Argument validation precedes capture startup. File summaries use aggregate fields and propagate errors through signal handling. | Clean |
| 8 | Binary privacy flags | A record can claim metadata-only storage and still supply raw bytes to the reader. | Finding |
| 9 | SSH recovery after malformed records | After a header succeeds, a failed packet read can reach `cmd.Wait` while the remote sender still holds stdout open. | Finding |
| 10 | HDD acceptance measurements | The full gate checks rotational storage, includes final file and directory sync, rejects incomplete snapshots, checks p95 and reopens the archive. The separate 100-export check uses small fixtures. | Clean |

The next material change starts a new sequence. Hosted CI and physical hardware tests are separate.
