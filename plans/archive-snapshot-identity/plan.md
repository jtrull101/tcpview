# Session snapshot identity

Prevent a deferred session read from substituting another segment at the same path. Preserve append and directory refresh behavior.

- [x] Reproduce equal-size replacement in both formats and recover by restoring the original file.
- [x] Validate the opened file against snapshot identity before decoding.
- [ ] Run unit and filesystem integration, append and replacement, rotation stress and load, mutation and make check.

PR 28 review of 69675dd found additional shutdown and export cleanup races. The review streak resets after fixes.

Native CI on 69675dd reproduced stale active segment lengths and inconsistent closed-input errors on Windows. macOS system libpcap rejected both reference PCAPNG byte orders. Verify handle metadata, explicit close reporting and selection of the installed Homebrew libpcap with unchanged native tests.

Both formats returned substituted records before the identity check. Replacement and recovery now pass. Linux make check passed at 96.5% aggregate with four selected mutants killed. Windows store tests cross-compiled. Verify Windows and macOS behavior in CI before closing.

On ee8060e the closed-input Windows check passed. Go's rooted Windows opens share deletion, so both writers and evictors now acquire the same nonblocking byte lock beyond the data range. The macOS linker needs Apple's packet-tap symbol alongside upstream libpcap. Equal timestamps and clock rollback each killed the surviving logical inversion from CI. Windows cross-compilation and local make check passed with 96.5% aggregate coverage.

All five CI checks passed on 645c219, including native retention tests and Linux mutation testing. Review then found Windows opened unrelated segments for metadata before selecting a session. TestSessionRetention reproduced an unrelated entry in the committed list. Selecting first passed that test and make check at 96.5%. A dedicated mutation returning false from the deletion predicate failed the intended assertion. Native validation of this follow-up is pending. The review streak remains incomplete because export cleanup still has a race and macOS release linkage needs separate verification.
