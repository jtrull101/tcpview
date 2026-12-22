# Historical rewind

Recover session-qualified packets across clock jumps after losing the live index. Keep the existing chronological shortcut for unqualified legacy files and preserve snapshot and corruption behavior.

- [x] Reproduce both directions after shutdown with JSONL and binary segments.
- [x] Check mixed directories where a legacy file sorts before an overlapping session.
- [x] Validate query boundaries, interruptions, rotation, load, mutation and standard checks.

Use actual record times for session files. Legacy writers do not supply an identifier. Keep their tested query cost contract. [Historical indexing](../historical-index/plan.md) and cross-platform retention have separate checks.

A segment named for second 10 also contained records at seconds 0 and 40. The next segment started at second 20. The directory reader returned no records for either exact query after restart in JSONL and binary. It now scans session-qualified files without an index and continues past future legacy filenames. The UI still scopes rewind to the active session.

Verification covers inclusive windows, legacy corruption reporting, a truncated snapshot, injected damage and repair for both encodings, and 32,768 reversed 1 KiB frames across binary rotations with a ten-second read budget. Gremlins killed all seven changed-code mutants relative to 5042fa7.
