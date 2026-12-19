# Performance checks

The high-volume target is one million frames carrying 1 KiB each in at most ten seconds including shutdown, with p95 key response below 100 ms. Run benchmarks separately on an idle host with enough free space for the temporary archive.

## Linux capture benchmark

```fish
make performance-default
make performance-loopback
make performance-history
```

All three tests require libpcap, `unshare`, `ip`, unprivileged user namespaces and a pseudo-terminal. The test creates a private network namespace with only loopback. It sends numbered UDP datagrams, checks delivery order and archive losses, and measures scheduled key input through the final terminal cursor command. The source offers 105,000 frames/s to allow time for the final drain.

The default test uses JSONL with the standard 1 GiB directory limit. On a Ryzen 7 3800X with 62 GiB usable RAM, Linux 7.3.6 and ext4, three trials sustained 102,109 to 102,825 frames/s including shutdown. The worst p95 across both views was 17.82 ms. All three verified one million consecutive datagrams without reported drops. The last two trials also matched the archive counter to the sizes of all 32 retained files.

The other two tests enable binary storage. The history variant rotates 4 MiB binary segments under a 128 MiB cap. Every 75,000 packets it requests the previous sample twice, verifies one copy per lookup, and checks that the first sample eventually expires.

| Linux history trial | Frames/s with drain | Help p95 | Live p95 |
| --- | ---: | ---: | ---: |
| 1 | 102,545 | 17.60 ms | 19.11 ms |
| 2 | 102,580 | 17.27 ms | 18.28 ms |
| 3 | 102,372 | 17.61 ms | 18.54 ms |

The history trials used the opt-in binary archive. They exclude physical NIC delivery, graphical painting and remote transport. History measurements were recorded for commit `2486082`.

## Isolate a failure

| Command | What it checks |
| --- | --- |
| `make performance-retention` | TCP model response and recovery of all retained frames after rotation |
| `make performance-detail` | Live UDP capture with default JSONL storage, Enter through first hex row and back to the live table |
| `make performance-terminal` | Synthetic Ethernet TCP decoding, binary archive and terminal response |
| `make performance-rate` | Synthetic TCP workload with JSONL and model rendering |
| `make performance-binary` | The same model workload with compact archive segments |
| `make test-loopback` | Deliberate kernel overflow, drop reporting and recovery |
| `make test-ssh-live` | SSH transport interruption and recovery over localhost |

The SSH test also requires OpenSSH client and server tools and tcpdump. It uses ephemeral keys, a temporary loopback listener and synthetic capture traffic in an isolated namespace.
