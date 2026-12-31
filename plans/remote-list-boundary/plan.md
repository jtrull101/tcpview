# Remote interface list boundary

Keep complete names when a large tcpdump listing hits the output cap. Preserve a final unterminated line at genuine EOF.

- [x] Reproduce a cut name and a cut first record through the subprocess fixture.
- [x] Keep complete records with bounded lookahead.
- [x] Check parser units, subprocess integration, valid EOF, invalid partial lines, oversized output, dropped sessions, 10,000 interfaces and changed-code mutants.

The picker can use complete records preceding a cut. Real SSH recovery remains a separate roadmap item.
