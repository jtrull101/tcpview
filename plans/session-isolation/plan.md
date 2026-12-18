# Session isolation

Keep each process's rewind independent even when host, interface and timestamps coincide. Preserve the shared directory retention cap. Avoid raw SSH identifiers in filenames.

- [x] Reproduce mixed history with overlapping captures.
- [x] Add a unique archive suffix and scope the reader before time pruning.
- [x] Verify concurrent writes and subsequent readback, overlapping timestamps, legacy files, unrelated corruption, rotation and cap accounting.

A historical session picker and active-writer protection under cross-process retention pressure remain open.
