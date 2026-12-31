# Remote stream gaps

Expose SSH capture interruptions independently of individual errors or packet drops. Count a gap once when a valid pcap stream ends unexpectedly. Keep the count through retries and recovery. Ignore intentional shutdown.

- [x] Reproduce misleading live status and missing gap counts.
- [x] Track established streams and show connection state on each UI refresh.
- [x] Verify authenticated tcpdump replay and reconnect with ephemeral keys and no listening port.
- [x] Run unit, positive, negative, integration, stress, chaos, load and mutation checks.

Use deterministic pcap fixtures to avoid collecting local traffic. Live NIC loss remains separate.
