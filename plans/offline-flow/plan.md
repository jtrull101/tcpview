# Follow an offline conversation

Toggle a TCP or UDP endpoint pair within the existing display filter. Keep file order, the selected row and export boundaries. Show directional frame and wire byte totals. Group by protocol, interface label and IP/port pairs. Reused endpoints are one conversation, without inferring individual connection lifetimes.

- [x] Exercise both directions, mismatched tuples and missing endpoints.
- [x] Integrate selection, filter replacement, detail, export and return navigation.
- [x] Check large captures, source failure, recovery, mutation and standard gates.

Unit cases cover IPv4 and IPv6 tuples. Integration uses independent captures and explicit exports. Negative tests cover unsupported protocols and partial input. Stress and load span many pages. Fault injection verifies read interruption and recovery without changing the selected scope.

Linux fixtures from the pinned gopacket module cover an HTTP exchange, a lone TCP SYN and a UDP capture containing multiple conversations. The repeated UDP capture contains 12,000 frames. Following a reply selects 4,000 packets in each direction, accounting for 400,000 and 236,000 wire bytes. The export test checks every selected frame in order. The load gate exercises 100 selection and restoration cycles in ten seconds. Injected file modification blocks details until the original metadata returns. All 11 changed-code mutants were killed against 2486082.

The filter remains a hard boundary for follow and export. A directional filter can exclude replies. Identical interface labels and reused endpoint pairs share one group. No stream reassembly or connection lifetime inference is implied.
