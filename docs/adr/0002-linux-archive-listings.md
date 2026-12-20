# Reuse archive filenames between Linux directory changes

## Context

A full 128-frame batch arrives every 1.28 ms at 100,000 frames/s. On the shared ext4 test disk, enumerating 32 archive segments beside 4,096 unrelated files took 2.35 ms per scan in one trial. Filtering names before sorting saved memory but still required reading every directory entry.

## Decision

An active Linux writer can reuse the sorted candidate names on ext2, ext3, ext4 and tmpfs. It opens the directory for each listing and checks its identity. Before enumerating a supported directory it attaches an inotify watch to that open directory through its descriptor in procfs. At the next listing a single nonblocking read checks for queued changes. Any event, including a queue overflow or watch removal, invalidates the entire list. Reading just part of a burst is sufficient to invalidate it. Further pending events cause more scans.

Every batch still reads current metadata for each candidate, so file growth and replacement affect retention even when names stay the same. Existing segment locks, eviction ordering, storage limits and acknowledgment rules remain in force.

## Consequences

Each participating writer holds one extra notification descriptor and a list of candidate names. Closing the archive releases both. If the watch cannot be installed or read, the writer enumerates the directory. Other filesystems and platforms use full enumeration. A separate reader without a writer also enumerates the directory.

The listing remains a snapshot. Concurrent writers can change the directory during a scan. A busy directory with frequent renames can require a fresh scan every batch. Use a dedicated archive directory where possible. The optimization cannot compensate for insufficient disk bandwidth.
