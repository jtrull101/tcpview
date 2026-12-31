# Live capture shutdown

- [x] Reproduce producer blockage when both packet queues fill.
- [x] Cancel the packet source on every loop exit.
- [x] Check race, mutation, SSH and native CI.

Use synctest to wait for quiescence and require all goroutines to exit without draining. Existing live tests cover positive decoding, failed reads, blocked inputs and closure. Exercise an oversized burst and normal end of stream. Review export cleanup separately.

The 4,096-frame test reported a blocked packetsToChannel goroutine before cancellation and passed twelve race-enabled runs after the fix. The mutation suite now injects detached cancellation and a self-comparison of archive identity, covering operations outside Gremlins. Both failed the intended assertions. Local make check passed at 96.5%. Native CI and sustained capture remain open.

CI run 50553471395 at 510c6a0 passed all native suites, including saturated shutdown. Linux also passed the explicit detached-cancellation mutation. Sustained disk throughput is tracked separately under terminal-rate.
