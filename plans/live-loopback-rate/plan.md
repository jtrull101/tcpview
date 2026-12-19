# Live loopback rate

Drive the existing Linux PTY workload through a private network namespace with only loopback. Use real libpcap and UDP datagrams carrying 1 KiB, with sequence identifiers for loss and reordering. UDP preserves frame boundaries. Retain the separate TCP decode benchmark. The test uses plaintext synthetic data only on private loopback.

- [x] Confirm isolated libpcap overflow and recovery.
- [x] Measure default live capture through the indexed binary archive and PTY.
- [x] Reproduce missed budgets before changing capture behavior.
- [x] Check ordinary and invalid settings, sequence checks, kernel loss, pressure recovery, full load, mutation and standard gates.

Require one million packets in ten seconds including drain, no missing frames, source errors or archive losses and p95 below 100 ms for both keyboard transitions. This excludes physical device delivery and display painting.

The original defaults missed 294 packets starting at sequence 20,316 while the last counter sample still showed zero. Keep the independent sequence check. Linux now requests a separate 16 MiB kernel buffer for burst headroom and a 25 ms default read timeout for partial blocks. Explicit timeouts and other platforms retain their previous behavior.

Three runs on this host delivered 103,177, 103,089 and 102,496 frames/s including shutdown. Worst p95 across 47 transitions per view per run was 18.18 ms for help and 17.07 ms for live. Each run verified one million consecutive datagrams, zero sampled kernel or device drops and zero archive losses. The overflow fixture separately reported 8,161 kernel drops and recovered on a fresh handle.
