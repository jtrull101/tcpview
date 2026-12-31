# Windows archive and discovery checks

Restore Windows CI for the published branch. Treat an existing file at an archive directory path as an error on every OS, and verify the platform-specific missing executable error.

- [x] Confirm the two Windows failures in CI run 50370621157.
- [x] Test regular files separately from absent directories and verify SSH startup diagnostics.
- [x] Verify local checks and mutation. Hosted Linux, macOS and Windows results are recorded on PR 27.

Use explicit directory type validation because Windows enumeration can return no entries for a file. Cover success, missing paths, storage failure, existing volume and backpressure tests.
