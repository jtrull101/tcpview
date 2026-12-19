# Live SSH interruption

Verify a real TCP interruption during authenticated loopback SSH capture with fresh keys. Limit tcpdump to a disposable Linux network namespace and generated UDP traffic. Keep the existing stdio replay test.

- [x] Verify live numbered bursts over SSH and tcpdump.
- [x] Interrupt the established TCP socket, observe disconnection and exactly one gap, and reconnect without restarting the source.
- [x] Verify intentional shutdown, existing replay, race checks, tagged lint and standard checks.

Use existing unit tests for stream state. Integration and positive tests use real OpenSSH and tcpdump. The negative and chaos cases cut the TCP stream through the shared fault builder. Burst pressure and load check every sequence before and after interruption under a deadline. No production mutation applies to this test-only change.

Three Linux race-enabled trials verified a live 2,048-frame UDP burst on each side of a TCP half-close. Each payload held 256 bytes with a sequence number. OpenSSH authenticated both sessions with ephemeral keys and strict host key verification. The shared fault builder checked a disconnected state and exactly one gap before accepting the next session. Intentional shutdown did not increment the counter.

Elapsed times from socket interruption through the last recovered frame were 1.166, 1.161 and 1.163 seconds with a one-millisecond initial test backoff. These measurements include local process launch, authentication, tcpdump startup and burst delivery. They do not establish WAN performance, packet loss during the outage or recovery from silent network partitions.
