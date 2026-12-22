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
