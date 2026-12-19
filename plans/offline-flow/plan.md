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
