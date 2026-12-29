# Limit storage system calls to platform adapters

## Context

Every batch checks all segment sizes, even when the [Linux directory listing](0002-linux-archive-listings.md) can reuse names. On a 273-file directory, constructing a Go file identity for every entry cost about 68 KiB per scan. Only readers need those identities. The existing Windows segment lock also needs a native call that the store's standard library rule rejected.

## Decision

Production storage code may import two packages from the existing pinned `golang.org/x/sys` module. Each has one location.

| File | Package | Use |
| --- | --- | --- |
| `listing_linux.go` | `unix` | Read the current size and type of each candidate relative to an open directory. |
| `segment_windows.go` | `windows` | Lock active segments and recognize sharing and lock failures. |

Linux validates each basename before `Fstatat` and uses `AT_SYMLINK_NOFOLLOW`. A vanished candidate is harmless. Other lookup errors fail the batch. Only regular files count toward retention. Readers still capture identities and verify them when reopening files.

## Consequences

The writer avoids creating a file identity for every size check. The directory handle is closed before the scan returns, including after errors. The writer still checks directory ownership, enforces its disk cap and respects locks during eviction. Other operating systems keep their existing metadata lookups.

Strict dependency rules cover each adapter separately. A source check verifies file and package pairs regardless of the host operating system. The dependency version and archive format stay the same.
