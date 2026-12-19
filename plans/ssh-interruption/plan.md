# Live SSH interruption

Verify a real TCP interruption during authenticated loopback SSH capture with fresh keys. Limit tcpdump to a disposable Linux network namespace and generated UDP traffic. Keep the existing stdio replay test.

- [x] Verify live numbered bursts over SSH and tcpdump.
- [x] Interrupt the established TCP socket, observe disconnection and exactly one gap, and reconnect without restarting the source.
- [x] Verify intentional shutdown, existing replay, race checks, tagged lint and standard checks.

Use existing unit tests for stream state. Integration and positive tests use real OpenSSH and tcpdump. The negative and chaos cases cut the TCP stream through the shared fault builder. Burst pressure and load check every sequence before and after interruption under a deadline. No production mutation applies to this test-only change.

Three Linux race-enabled trials verified a live 2,048-frame UDP burst on each side of a TCP half-close. Each payload held 256 bytes with a sequence number. OpenSSH authenticated both sessions with ephemeral keys and strict host key verification. The shared fault builder checked a disconnected state and exactly one gap before accepting the next session. Intentional shutdown did not increment the counter.

Elapsed times from socket interruption through the last recovered frame were 1.166, 1.161 and 1.163 seconds with a one-millisecond initial test backoff. These measurements include local process launch, authentication, tcpdump startup and burst delivery. They do not establish WAN performance, packet loss during the outage or recovery from silent network partitions.

## Silent server response loss

- [x] Keep the TCP connection open and discard server responses after an authenticated burst. Verify discarded bytes and a client keepalive timeout before remediation.
- [x] Verify another ordered burst after reconnection and retain the TCP half-close case.
- [x] Run the Linux race suite, tagged lint and make check.

Exercise the shared chaos builder, real OpenSSH and tcpdump with per-test client keepalives. Existing unit, negative, stress and load gates apply to both sessions. No production mutation applies to this test. This models asymmetric response loss on one machine. Independent hosts remain outstanding.

The server output adapter discarded actual SSH replies until the OpenSSH client reported a timeout. Only the silent-loss test sets ServerAliveInterval=1 and ServerAliveCountMax=2. tcpview inherits the user's SSH settings. The initial attempt to run sshd inside a remapped user namespace failed its root ownership check. Keep sshd on localhost and isolate tcpdump and generated traffic in their own network namespace.

Three race-enabled trials recovered all 2,048 frames in the next burst after 3.44, 3.82 and 3.82 seconds of response loss and reconnection. The half-close cases recovered within 1.19 seconds. Both scenarios recorded one gap and no extra gap on shutdown. Authenticated replay, tagged lint and make check passed with 96.1% aggregate coverage.

### Two private Linux endpoints

- [x] Connect two disposable network namespaces by veth, using a private TCP listener and the existing authenticated server.
- [x] Disable the server side after the first ordered burst, require a keepalive timeout and one gap, restore it, then verify a second burst.
- [x] Run negative controls, tagged lint, replay, race tests and make check.

Use a dedicated user namespace, synthetic traffic and isolated test addresses. Never reconfigure an existing host interface. The shared chaos scenario verifies loss detection, recovery and shutdown. Existing unit tests cover stream status. Integration, stress and load cover numbered bursts under the existing deadline. Inject a missing outage as a test mutation. This remains one physical host.

The route check exposed a denied setgroups call inside the mapped user namespace. Preserving the caller's credentials let the client enter the disposable network. Three race-enabled runs verified 2,048 ordered frames before and after the partition, one gap and recovery in 4.97, 3.99 and 5.08 seconds. Replacing link down with link up failed the outage assertion at the deadline. Half-close, silent replies, authenticated replay, tagged lint, make mutation and make check passed. The aggregate coverage gate reported 96.5%.

Run workspace secret scanning separately from live SSH tests. An overlapping scan flagged eight items across four concurrent fixtures. A focused redacted scan reproduced two temporary private keys per fixture (host and user). The workspace scan passed after normal fixture cleanup. No exclusions were added.
