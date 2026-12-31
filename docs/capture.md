# Live capture and retention

Run `tcpview` and select an interface. Local capture requires permission to capture on the chosen device. Press `i` to reopen the picker or Tab to switch to the next interface. Press `?` for help.

Select one source per invocation. Use `tcpview -read trace.pcapng` to [inspect a capture](offline.md). A bare file path or another positional argument produces a usage error before live capture starts.

## Remote capture

```fish
tcpview -remote user@host
tcpview -remote user@host -remote-iface eth0
tcpview -remote user@host -remote-tcpdump "sudo -n tcpdump"
```

Pass the program and its space-separated arguments as one local `-remote-tcpdump` value. Discovery and capture both treat wildcards, quotes and variable names literally. For shell logic or a program path containing spaces, use a wrapper script on the remote host.

Specify `-remote` and `-remote-iface` at most once each. Both `-remote-iface` and `-remote-tcpdump` require a nonempty `-remote` host. Use separate invocations for simultaneous sources.

The remote account needs permission to run tcpdump. Without an interface argument, tcpview asks the remote host to list its interfaces. Discovery has a 30-second deadline. An established SSH stream ending unexpectedly increments the gap counter. If a malformed PCAP record stops the reader, tcpview ends that SSH process and reports the read error before reconnecting. Reconnection attempts continue until shutdown. A stream gap identifies an interruption but cannot tell how many packets were missed.

With `-remote-iface`, SSH capture can start before the archive opens. If the archive cannot open, tcpview stops the source, reports any shutdown error alongside the archive failure and exits with status 1. Packets received during that failed startup are lost. Check the archive path and permissions before restarting.

A silent connection can stay open without delivering frames. tcpview waits for the SSH process to report failure. For faster detection, configure OpenSSH keepalives for the capture host. The Linux test uses `ServerAliveInterval 1` and `ServerAliveCountMax 2` to trigger a timeout while replies are withheld. These aggressive test values can cause unnecessary reconnects on slow networks. tcpview leaves your client settings unchanged.

## Retention

Use a regular JSON file for live capture settings. A missing file leaves the defaults in effect. A symbolic link may point to a regular file in another directory. A pipe, a directory or a file replaced between inspection and opening fails startup. Offline browsing and summaries skip these settings.

| Option | Effect |
| --- | --- |
| Default | Retain JSONL history with frame bytes under a shared 1 GiB directory cap |
| `-archive-buffered` | Raise the waiting queue to 125,000 frames and the pending payload limit to 128 MiB |
| `-archive-hdd` | Experimental Linux writeback scheduling and compact summaries. Requires binary storage and the buffered queue |
| `-archive-binary` | Write [compact binary segments](adr/0001-opt-in-binary-archive.md) for high-volume workloads |
| `-archive-metadata-only` | Omit raw bytes and free-form summaries from disk history |
| `-no-archive` | Keep history in memory only |
| `-archive-dir PATH` | Select a directory, for example to isolate sessions with different retention needs |
| `-archive-cap-gib 2` | Set a 2 GiB cap across archive segments in that directory |

Use `-archive-buffered` or set `"archive_buffered": true` in the JSON config for local or SSH capture. Override it with `-archive-buffered=false` to restore the default 50,000 waiting frames and 64 MiB. Both profiles allow up to 128 additional frames in flight within the payload limit. Metadata, summaries and the live ring need extra memory. Offline browsing and `-no-archive` bypass the archive queue.

For live capture on Linux, `tcpview -archive-binary -archive-buffered -archive-hdd` schedules disk writes while the queue is short. This mode uses 129 MiB segments, limited by the configured cap. As with ordinary segments, a single oversized record can exceed a tiny cap.

To use the [30-million-frame HDD test](performance.md#full-archive-on-a-linux-hdd) settings, choose an empty private directory on the intended drive with at least 40 GiB free. Replace the path below with that directory. This example assumes the default configuration and stores raw frames, including those hidden by display filters.

```fish
tcpview -archive-dir /path/to/archive -archive-cap-gib 40 -archive-binary -archive-buffered -archive-hdd
```

The test used about 32 GiB for 30 million 1 KiB UDP payloads. Larger packets and longer interface names can require more space. The cap applies across sessions. Once it fills, older segments expire.

HDD mode [reconstructs exact summaries](adr/0003-hdd-summaries.md) from fields already stored in the binary record. It preserves raw frames and custom text. Metadata-only history stays redacted. Earlier draft binary readers display empty text for the reconstructed summaries. Omit `-archive-hdd` if you need to read new records with those versions.

After flushing a batch, the writer can ask Linux to write back one complete 8 MiB range. It normally defers the request at 3,072 pending frames, including the current batch. It uses a higher limit of 12,000 pending frames when at least 32 MiB awaits submission or when a segment larger than 32 MiB has less than 16 MiB of space left. This gives Linux more time to start writing the last ranges before rotation.

The kernel can block a writeback request. Writeback errors mark the batch as failed even if some bytes reached disk. Acknowledgment does not guarantee durability after power loss. The [shared HDD tests](performance.md#integrated-hdd-tests) observed drops during long runs.

Press `?` to check the active option and drop counters. Buffering can absorb temporary stalls but cannot guarantee lossless operation. Pending frames can be available in live rewind before they reach disk.

Keep the archive directory private and in place until capture stops. Each writer holds one directory handle and checks the active segment before writing and after each scan. If the directory or active file moves, the writer reports a storage failure. Restore the original path to resume or restart capture in a new directory. A move during a flush can leave an unconfirmed batch in the original file. Check the failure counters before relying on that history.

By default, a record that would take a segment past 32 MiB starts a new segment. A smaller directory cap also lowers this threshold. A record larger than the threshold stays intact in its own segment. Rotation can therefore change which older records expire together. On Linux, up to two removed segments totaling at most 64 MiB can still occupy disk space while closing.

If a record marked metadata-only contains frame bytes, tcpview skips it and reports it as corrupt. Valid records remain available. This applies to JSONL and binary history, including records with a valid checksum. The archive and PCAPNG writers reject the same inconsistency.

Metadata can still reveal addresses and ports. Explicit exports can include raw frames from memory. Concurrent writers skip open segments during eviction, so disk usage can temporarily exceed the cap.

Press Left to rewind, Right to move forward and `L` to return to live traffic. Rewind covers interfaces visited in this run. While history loads, you can browse and filter a preview of frames in memory, including frames waiting for storage. Export stays disabled until the complete window loads successfully.

Each terminal loads one archive window at a time. Moving to a different window, returning to live capture, switching interfaces or quitting cancels the previous request. A file read already in progress can finish before the next window starts. Moving back to an earlier window reloads it from the remaining history. A pending export keeps its original selection even if those frames expire from the archive.

Press `e` to export the filtered live or rewound selection to a new PCAPNG file in the working directory. Export requires raw frames for every match. The status line shows the packet count and path. You can change filters, switch interfaces or return to live capture while the file is written. A filtered export can keep the full rewind window in memory until the write finishes, even when only a few packets match. Large exports can compete with archive writes on the same disk.

Only one export runs at a time. Pressing `e` during a write shows a notice that the new request was skipped. Wait for the first export to finish, then press `e` again to save the current selection. tcpview [syncs the file before publication](offline.md#export-a-selection). Quitting with `q` or Ctrl+C stops capture, drains buffered packets and waits for any pending export. Check the exit status for write errors.

## Interpret capture health

- **Kernel and interface drops** come from the local libpcap handle. These samples can differ from system-wide receive counters. A displayed zero cannot establish lossless delivery. If a sample fails, the status line shows **source drops unavailable** until a new sample succeeds.
- **Pending** counts evicted frames awaiting storage. The default queue holds 50,000 waiting frames with a 64 MiB payload limit. Buffered mode allows 125,000 waiting frames with a 128 MiB payload limit. Both include in-flight payloads in the byte budget.
- **Dropped** counts archive evictions rejected at the queue or memory limit. **Failed** counts records affected by storage errors. Either can leave gaps in rewind.

Rewind shows the surviving rows and blocks export when the selected time window overlaps known archive loss, even after switching interfaces. A partial write makes every timestamp in that batch uncertain. Losses within a second are grouped from the earliest to the latest affected time. The session keeps up to 1,024 intervals in memory and merges the oldest half when full. This can also block older windows between recorded losses. Kernel drops and remote interruptions lack exact frame timestamps and are reported separately.

See [performance checks](performance.md) for the measured workload and its limits.
