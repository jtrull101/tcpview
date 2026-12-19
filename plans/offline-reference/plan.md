# Independent offline reference captures

Verify keyboard navigation, display filters and exports against independent libpcap BPF results. Use fixtures from the pinned gopacket module to avoid duplicating third-party captures.

- [x] Exercise classic PCAP and both PCAPNG byte orders through the offline model.
- [x] Compare displayed details and exported packets with libpcap and verify unchanged input.
- [x] Run focused and full checks.

Unit and positive coverage use the model's filter and seek paths. Integration compares every selected frame. Negative coverage checks exhaustion and absent matches. Reuse the existing offline stress, source failure and load tests. No production mutation applies to a test-only change.

Linux passed the focused race suite and make check. HTTP selected five of ten frames, UDP selected six of six and both PCAPNG byte orders selected two of four. The six-frame trace advanced from index 0 to 3 and returned to 2 on the reverse seek. No physical capture or external network was needed.
