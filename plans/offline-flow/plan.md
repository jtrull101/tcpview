# Follow an offline conversation

Toggle a TCP or UDP endpoint pair within the existing display filter. Keep file order, the selected row and export boundaries. Show directional frame and wire byte totals. Group by protocol, capture interface and IP/port pairs. Reused endpoints are one conversation, without inferring individual connection lifetimes.

- [x] Exercise both directions, mismatched tuples and missing endpoints.
- [x] Integrate selection, filter replacement, detail, export and return navigation.
- [x] Check large captures, source failure, recovery, mutation and standard gates.

Unit cases cover IPv4 and IPv6 tuples. Integration uses independent captures and explicit exports. Negative tests cover unsupported protocols and partial input. Stress and load span many pages. Fault injection verifies read interruption and recovery without changing the selected scope.

Linux fixtures from the pinned gopacket module cover an HTTP exchange, a lone TCP SYN and a UDP capture containing multiple conversations. The repeated UDP capture contains 12,000 frames. Following a reply selects 4,000 packets in each direction, accounting for 400,000 and 236,000 wire bytes. The export test checks every selected frame in order. The load gate exercises 100 selection and restoration cycles in ten seconds. Injected file modification blocks details until the original metadata returns. All 11 changed-code mutants were killed against 2486082.

The filter remains a hard boundary for follow and export. A directional filter can exclude replies. Reused endpoint pairs on the same interface share one group. No stream reassembly or connection lifetime inference is implied.

## Preserve distinct PCAPNG interfaces

- [x] Reproduce merged conversations on duplicate labels in one section and across sections.
- [x] Keep the original display label and distinguish interface descriptions in flow selection and export.
- [x] Verify export and reopen, large selections, source failures, mutation and standard checks.

Use the IDB location as a file-local identifier. Unit tests exercise keys, integration and positive tests cover export and reopen. Negative cases use colliding names and identical endpoints. Stress and load use repeated interfaces and existing selection cycles. Chaos uses interrupted frame access and recovery.

The failing test grouped four of four frames in both small captures and 2,048 of 2,048 in the stress fixture. The corrected reader and reopened export selected the two frames belonging to the final interface in every case. File offsets apply only within one offline input. They are omitted from live archive serialization.

Linux passed the race-enabled flow suite, terminal fixture workflow, make check (96.1%), two Gremlins mutants and five targeted assignment mutations against 9cc5308. Live JSONL sustained 102,560 frames/s and binary with history sustained 102,882 frames/s. Worst PTY p95 was 18.17 ms with no reported losses.

## First selection across three million packets

- [x] Time 20 distinct source positions through View for PCAP and PCAPNG, checking direction counts, selection restoration and unchanged source files.
- [x] If first selection misses 100 ms p95, use bounded parallel ranges and combine them in file order. Verify directional totals and cursor mapping across boundaries, filtering, empty cases, fault recovery, stress, race and mutation coverage.

At e9c0f3b the new test failed at 136.44 ms for PCAPNG and 129.07 ms for PCAP. Preallocating the matches alone still took 122.91 and 110.40 ms. The shared filter scan now partitions parent positions among at most four workers. Each worker writes to its own range and accumulates counts locally. The ordered result supports binary search for the original record. A cached selection can retain one extra integer per parent match, about 23 MiB for three million matches on 64-bit systems.

Linux p95 through View reached 53.42 and 53.45 ms, respectively. With four-core affinity the corresponding times were 47.68 and 47.74 ms. The split-conversation test checked 65,538 records, including excluded frames, directional wire totals and exact parent position on return. Race-enabled flow tests, fault recovery, PTY browsing, HDD detail reads, all 14 selected mutants under a 4 GiB cap and make check passed. Aggregate coverage was 97.2%. The timing excludes indexing and terminal transport.
