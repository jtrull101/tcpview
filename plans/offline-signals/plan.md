# Offline TCP and DNS diagnostics

Record TCP flags and decoded UDP DNS result classes during offline indexing. Aggregate only selected frames on dashboard entry. Keep no names or raw frame copies. Count observations without inferring connection success or timeouts from missing traffic.

- [x] Cover SYN with and without ACK, FIN, reset, ordinary ACK and incomplete headers.
- [x] Verify DNS queries, responses, error classes, truncation and incomplete messages.
- [x] Verify filtered summaries, one-sided traces, repeated large workloads, file interruption, mutation and standard checks.

Use table-driven unit cases, independent PCAP and PCAPNG fixtures and synthetic responses. Check negative and partial data, stress and load with repeated selections, and chaos with metadata available during temporary file changes.

Independent HTTP and single-SYN fixtures verify complete and one-sided TCP traffic. The DNS fixture supplies 10,000 queries with no replies. A generated exchange adds four responses, one each for success, NXDOMAIN, SERVFAIL and refusal. One response sets TC while all eight frames have their full wire lengths. Counters remain available while an injected file modification prevents detail reads. All 11 changed-code mutants were killed against d864970.

The index records flags and UDP DNS categories without retaining question names. There is no DNS-over-TCP reassembly, retransmission classification or timeout inference. Counters apply only to the selected records and observations can overlap.
