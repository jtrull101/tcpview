# Bound SSH interface discovery

Stop stalled discovery without limiting live capture. Default to 30 seconds for SSH authentication. Bound pipe cleanup separately so inherited descriptors cannot trap the caller.

- [x] Reproduce a stalled child and confirm the current call misses its deadline.
- [x] Reap the child and return a typed timeout without partial interfaces.
- [x] Verify recovery, real SSH client timeout, load, stress, mutation and full checks.

Test deadline handling in isolation and through child processes. Check success, nonzero exits, large lists, concurrent failures, recovery and real tcpdump. Authenticated reconnect remains separate.
