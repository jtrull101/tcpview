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

### Separate Linux guests at fad5e15

- [x] Boot distinct Linux kernels, isolate the SSH transport and restrict the server to an ephemeral capture fixture.
- [x] Drop traffic in both directions after the initial burst. Require the client to detect the outage before restoring connectivity.
- [x] Repeat with the production SSH launcher under the race detector. Check the negative control with forwarding left on.

This was a local experiment with a temporary integration-test overlay. The committed `make test-ssh-live` target runs network namespaces on one kernel. It does not boot guests.

1. Use two diskless QEMU 11.1.3 KVM guests with different boot IDs, Linux 7.3.6-arch1-1, two vCPUs and 512 MiB each. Give each one emulated e1000 adapter. Connect the two socket backends through an in-process Ethernet relay with no external bridge, route or host listener. Assign 192.0.2.1 and 192.0.2.2 on a private /30.
2. Generate disposable Ed25519 host and user keys. Supply the server only its host key and the authorized public key, and the client only its identity and pinned server public key. Use OpenSSH 10.6p2 with strict host checking, batch mode, a one-second server-alive interval and a maximum of two missed replies.
3. Restrict sshd to the private address and a forced TestPrivateDump command. Capture only synthetic UDP on a separate loopback namespace with tcpdump 4.99.7. Keep the fixture alive independently of stdin because the production client sends immediate EOF. Bound fixture lifetime by the test deadline and guest teardown.
4. Use the race-enabled remote test binary with the normal New constructor, guest SSH alias and lo interface. Use verifyBurst to check 2,048 ordered frames and zero gaps. Have the chaos builder signal the relay over the serial console. Discard both directions until OpenSSH reports the keepalive timeout and StreamStatus reports offline with one gap.
5. Resume forwarding on the remediation signal. Check a second authenticated connection, another 2,048 ordered frames, streaming with one gap and no additional gap on close. Count discarded Ethernet frames independently of the SSH gap count.

| Trial | Discarded client frames | Discarded server frames | Partition to final recovered packet |
| --- | ---: | ---: | ---: |
| 1 | 5 | 1 | 4.451 s |
| 2 | 6 | 1 | 4.452 s |
| 3 | 6 | 1 | 4.425 s |

All three passed. With forwarding left on, zero Ethernet frames were discarded and the outage assertion failed at the 20-second deadline as expected. Guest images and test private keys were discarded. This validates separate guest kernels and client recovery on one physical computer. It does not test physical NICs, separate physical computers, the unrestricted remote command or server process cleanup after a partition.

The existing race-enabled live SSH and authenticated replay targets, strict docs and make check passed at 97.3% aggregate coverage.

## Reconnect after a malformed packet with stdout still open

A valid PCAP global header starts the stream. A malformed record can stop the packet reader before the producer exits. Reap that session before reconnecting so the error channel, status and shutdown reflect the same gap.

- [x] Demonstrate a stalled reconnect after a valid frame and an invalid record header from a child that stays alive.
- [x] End the broken session when the reader cannot continue. Report the original parse error with bounded stderr.
- [x] Verify a healthy reconnect, accurate gap accounting, shutdown, authenticated replay and mutation.

| Coverage | Scenario |
| --- | --- |
| Unit | Detect a captured length above either the snapshot or the original packet size. |
| Integration | Start and reap an actual child, then run the disposable SSH replay and capture fixtures. |
| Positive | Deliver the frame before the fault and one from the healthy replacement. |
| Negative | Preserve the parse failure and count exactly one gap. |
| Stress | Check rapid retries and concurrent shutdown with a blocked sender. |
| Chaos | Hold the malformed stream open until the reader ends the child. Gate the healthy replacement on observed failure. |
| Load | Stream the existing multi-packet workload and exercise the replay deadline. |
| Mutation | Leave the child alive after a parse error and check that the failure deadline catches it. |

Both malformed records reproduced a five-second stall at `9fdfed3`. With the fix both recovered in 0.03 s in the focused run. The helper delivered one valid packet before the fault, reported the parse error after reaping the child, recorded one gap, recovered on a fresh stream and shut down without another gap.

The unit, positive, negative, rapid retry, interrupted read, load and authenticated replay cases passed. The half-close, silent reply and disconnected private link tests each verified 2,048 frames per session. Ten focused 32-worker race runs and four explicit source mutations passed. Windows amd64 compiled and passed vet. A local macOS cross-build without cgo failed on missing libpcap bindings. Native CI must verify macOS. The private-link tests use one Linux kernel. Separate physical machines remain unverified.

Linux `make check` reached 97.9% aggregate coverage. The 4 GiB mutation run against `84ba4a5` passed both explicit suites and killed the one generated condition on the new termination path. All 1,696 skipped sites were outside the changed lines.

## Keep remote command arguments consistent

Use one command contract for discovery and capture. The configured tcpdump command is a program with optional space-separated arguments. The remote shell must not interpret the words as scripting, expand wildcards, or change the selected interface. Preserve the plain default discovery command, sudo prefixes, self-traffic filter and connection retry behavior.

- [x] Reproduce different handling of the same literal command arguments by discovery and capture with a private local shell fixture.
- [x] Reject invalid destinations, commands and interface text before starting or retrying SSH. Keep only the native SSH client in production.
- [x] Preserve the exact capture filter, discovery output limits, reconnect and stderr behavior. Remove both command execution exemptions.
- [x] Verify the native shell, dependency rules, authenticated replay, interruptions, ten parallel runs and bounded mutations.

| Coverage | Scenario |
| --- | --- |
| Unit | Inspect the launcher and argument list without connecting. |
| Integration | Exercise the login shell fixture and existing isolated OpenSSH services. |
| Positive | Run default discovery and an argument prefix, including passwordless sudo syntax. |
| Negative | Reject empty words, command options and embedded NUL characters. Keep punctuation literal. |
| Stress | Keep large discovery output and rapid reconnection checks. |
| Chaos | Recover from an interrupted command on a private link. |
| Load | Verify all 2,048 frames before and after each interruption. |
| Mutation | Restore raw discovery text and pathname expansion. Require both regressions to fail. |

At `5736b95`, discovery expanded a variable, parsed a literal apostrophe and expanded a wildcard. Capture also expanded the wildcard. Whitespace-only destinations and commands and embedded zero bytes reached the launcher. The shared builder now validates the program and destination before constructing fresh arguments for each SSH attempt.

| Coverage | Result on Linux |
| --- | --- |
| Unit, positive and negative | Passed. Both commands preserved each argument and rejected invalid options before launch. Fresh attempts had independent argument slices. |
| Integration and stress | Passed. Ten 32-worker race runs of the remote package, bounded discovery, authenticated replay and the local shell fixture. |
| Chaos and load | Passed. Each private-link interruption preserved all 2,048 frames per session. Recovery times were 1.19, 3.86 and 4.57 seconds. |
| Mutation | Passed. All seven focused faults and the full explicit suite failed as expected under the 4 GiB limit. Gremlins caught all nine changes relative to `5736b95`. All 1,714 unselected sites were outside the changed lines. |

The guide and `make check` passed with 98.0% aggregate coverage. Windows vet and test compilation passed. Native Windows and macOS execution and independent physical-host recovery remain open.
