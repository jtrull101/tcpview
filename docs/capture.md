# Live capture and retention

Run `tcpview` and select an interface. Local capture requires permission to capture on the chosen device. Press `i` to reopen the picker or Tab to switch to the next interface. Press `?` for help.

## Remote capture

```fish
tcpview -remote user@host
tcpview -remote user@host -remote-iface eth0
```

The remote account needs permission to run tcpdump. Without an interface argument, tcpview asks the remote host to list its interfaces. Discovery has a 30-second deadline. An established SSH stream ending unexpectedly increments the gap counter. Reconnection attempts continue until shutdown. A stream gap identifies an interruption but cannot tell how many packets were missed.

A silent connection can stay open without delivering frames. tcpview waits for the SSH process to report failure. For faster detection, configure OpenSSH keepalives for the capture host. The Linux test uses `ServerAliveInterval 1` and `ServerAliveCountMax 2` to trigger a timeout while replies are withheld. These aggressive test values can cause unnecessary reconnects on slow networks. tcpview leaves your client settings unchanged.

## Retention

| Option | Effect |
| --- | --- |
| Default | Retain JSONL history with frame bytes under a shared 1 GiB directory cap |
| `-archive-binary` | Write [compact binary segments](adr/0001-opt-in-binary-archive.md) for high-volume workloads |
| `-archive-metadata-only` | Omit raw bytes and free-form summaries from disk history |
| `-no-archive` | Keep history in memory only |
| `-archive-dir PATH` | Select a directory, for example to isolate sessions with different retention needs |
| `-archive-cap-gib 2` | Set a 2 GiB cap across archive segments in that directory |

By default, a record that would take a segment past 32 MiB starts a new segment. A smaller directory cap also lowers this threshold. A record larger than the threshold stays intact in its own segment. Rotation can therefore change which older records expire together. On Linux, up to two removed segments totaling at most 64 MiB can still occupy disk space while closing.

Metadata can still reveal addresses and ports. Explicit exports can include raw frames from memory. Concurrent writers skip open segments during eviction, so disk usage can temporarily exceed the cap.

Press Left to rewind, Right to move forward and `L` to return to live traffic. Rewind covers interfaces visited in this run. While history loads, you can browse and filter a preview of frames in memory, including frames waiting for storage. Export stays disabled until the complete window loads successfully. Quit with `q` or Ctrl+C to drain buffered writes.

## Interpret capture health

- **Kernel and interface drops** come from sampled local driver counters. Availability depends on the driver. A displayed zero cannot establish lossless delivery.
- **Pending** counts evicted frames awaiting storage. The queue holds up to 50,000 frames plus an in-flight batch of up to 128. Their raw buffers share a 64 MiB limit.
- **Dropped** counts archive evictions rejected at the queue or memory limit. **Failed** counts records affected by storage errors. Either can leave gaps in rewind.

Rewind shows the surviving rows and blocks export when the selected time window overlaps known archive loss, even after switching interfaces. A partial write makes every timestamp in that batch uncertain. Losses within a second are grouped from the earliest to the latest affected time. The session keeps up to 1,024 intervals in memory and merges the oldest half when full. This can also block older windows between recorded losses. Kernel drops and remote interruptions lack exact frame timestamps and are reported separately.

See [performance checks](performance.md) for the measured workload and its limits.
