# Read-only capture browser

Open regular uncompressed PCAP and PCAPNG files with -read. Bypass device selection, privileges, SSH and archive setup. Index packet metadata and offsets in memory. Read raw bytes on demand and never write an automatic second copy.

- [x] Reproduce missing CLI path with an isolated fixture.
- [x] Index PCAP and mixed-interface PCAPNG and reject invalid or changed files.
- [x] Browse the full capture, filter, inspect frames, navigate packet timestamps and export all matches explicitly.
- [x] Verify read-only operation, large inputs, malformed and empty files, source interruption, sustained load, mutation and standard gates.

Preserve file order and original lengths. Use bounded rendered pages and streamed export. Memory scales with frame metadata. No timed replay or implicit disk cache.

## Verification

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | PCAPNG block bounds, packet offsets, independent timestamp and size changes | Passed |
| Integration | Compare classic PCAP through libpcap BPF against PCAPNG export on Linux | Passed |
| Positive | Full-file filters, forward and backward seeks, selection, mixed sections and link types | Passed |
| Negative | Invalid flags, gzip, damaged headers and trailers, empty matches | Passed |
| Stress | 2,001 frames across pages and 16 MiB record boundaries | Passed |
| Chaos | Truncated source, closed descriptor and failure during streaming export | Passed |
| Load | 10,000 frames with 1 KiB payloads indexed and read in reverse under ten seconds | Passed |
| Mutation | Changed Go code from b81859c | Passed (122 of 122) |

Seek uses a forward/backward choice because no other direction is valid. Pages allocate exactly the number of matching records being displayed. The direct export tests raised package coverage from 79.2% to 93.1%.
