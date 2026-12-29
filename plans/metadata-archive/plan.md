# Metadata-only history

Keep existing archive behavior by default. Add an explicit flag and JSON option to remove raw bytes and free-form summaries from future archive records. Keep in-memory packets unchanged. Block partial pcapng export when metadata-only history is displayed.

- [x] Reproduce payload persistence with an opt-in config.
- [x] Verify CLI precedence, disabled mode, on-disk contents and private exports.
- [x] Exercise rotation, large payloads, storage faults, sustained writes and mutation checks.

Metadata still identifies endpoints. This cannot erase existing archives or prevent deliberate export of live packets.

## Verification

- Configuration precedence and disabled mode passed for local and remote startup with a real temporary archive.
- A 10,000-record batch including a 1 MiB frame rotated successfully. Decoded metadata matched the source, and the archive contained no raw frame strings or free-form summaries.
- A malformed timestamp was rejected. All 1,128 subsequent records were redacted across queued evictions and shutdown. Export rejects a mixed metadata-only view and works after removing those rows.
- Six explicit privacy mutations and all 102 branch mutants were killed. The default mode processed one million synthetic TCP frames at 103,477 frames/s with 4.26 ms p95 model response and zero archive drops.

## Reject frame bytes on metadata-only records

The archive marker promises a record without frame bytes. Validate that promise at the storage and export boundaries, including older JSONL input and checksummed binary bodies. Leave the JSON codec compatible with the standard encoder and keep opt-in redaction on a copy of each packet.

- [x] Reproduce contradictory data on write and on a fresh read, including a correct CRC and a record outside the requested time window.
- [x] Reject inconsistent writes before opening a segment. Preserve counts, subsequent valid frames and explicitly redacted history.
- [x] Skip each damaged record, report the count and avoid caching a partial index.
- [x] Prevent mixed PCAPNG output and verify cleanup, recovery, load and mutation.

| Coverage | Scenario |
| --- | --- |
| Unit | Check flags and raw lengths, including a single zero byte, and out-of-window validation. |
| Integration | Read a physical segment, repair it in a temporary directory and read the restored history again. |
| Positive | Round-trip both complete packets and intentionally omitted payloads. |
| Negative | Reject the contradictory marker on both archive writers, both readers and PCAPNG output. |
| Stress | Exercise a one-byte violation and a 1 MiB violation alongside the existing 10,000-record rotation case. |
| Chaos | Inject malformed records and restore clean input, keeping the same reader and destination. |
| Load | Run the metadata rotation, historical index and PCAPNG export deadlines. |
| Mutation | Drop the validation on each path, bypass redaction and exercise the generated flag and length conditions. |

### Rotation boundaries during fault injection

Moving validation before rotation brought the rotation conditions into the change comparison. A strict age comparison survived on the real clock. Separate inverted conditions rotated once per packet. The 4 GiB no-swap scope stopped after four completed mutations. Its two abandoned private fixture directories contained 163,385 synthetic files. Both were removed after verifying their ownership, names, counts and types.

- [x] Freeze the clock in the rotation test. Cover one nanosecond and one byte on either side of the thresholds.
- [x] Verify that two earlier frames share a segment before the four largest load fixtures. Keep the complete batches, query counts, concurrency and deadlines. The earlier frames must stay out of every selected window.
- [x] Exercise all inverted rotation conditions and repeat the complete bounded mutation comparison. Verify cleanup.

The initial checks on `c781deb` exposed both damaged records in both formats and allowed PCAPNG publication. Rejecting the payload alone still created an empty segment in four tests. Validation now precedes rotation. Each failed batch counts exactly one failure and retains the valid records around it. Both a current-session reader and a fresh reader verify those results.

Linux passed unit, real-file integration, positive, negative, stress and injected recovery cases. The 10,000-record metadata rotation took 1.71 s. The 65,536-record live index case took 2.36 s. The 100 synced exports took 0.94 s on the ordinary test filesystem. Ten targeted 32-worker race runs passed, as did the guide, Windows amd64 and macOS Intel and arm64 store and export cross-builds and vet.

All nine targeted mutations failed at their expected assertions. Removing raw frame redaction now fails all 10,000 attempted writes during validation. The disk content checks remain in place.

The controlled clock passed ten 32-worker race runs at the exact expiry and on either side. The index workload passed in 0.99 s with two extra out-of-window frames. Both 32,768-frame cold loads, all 20,000 individual writes and the 100,000-record history setup passed. The history lookup took 209 ms over 43 files.

Linux `make check` reached 97.9% aggregate coverage. The repeat against `c781deb` passed both explicit suites and all 25 generated mutants with 100% coverage and efficacy. All 1,671 skipped sites lay outside the changed lines. The mutation scope reported a 2.1 GiB peak with no swap and left no private test directories.
