# Release provenance

Constrain build permissions, require the five expected nonempty archives, hash exact asset names and attest those archives plus the checksum manifest before publication. Preserve the installer's existing checksum checks. Do not create a release during development.

- [x] Reproduce incomplete archive acceptance.
- [x] Validate the release set and add pinned build provenance to the publishing job.
- [x] Check isolated fixtures, mutation of release inputs, workflow lint and standard gates.
- [ ] Verify an actual published release against its source tag and workflow.

Exercise valid and invalid artifact sets, interrupted digest generation, name changes and empty archives. Unit checks cover naming and file types. Integration uses the actual shell and digest tool. Stress uses excess artifacts. Sustained network load is inapplicable to a single release. Live signing requires a separately authorized GitHub tag workflow.

The previous shell step accepted missing assets and a linked archive. The new step requires exactly five named, regular, nonempty files, checks each generated digest and refuses a partial digest stream. The release job uses actions/attest v4.2.2 pinned by commit (MIT) to sign the downloaded archives and manifest. Build jobs receive read-only repository access. Only the publishing job can write contents, request an identity token and write attestations.

Recomputing the five published v0.1.0 checksums matched the original manifest after sorting. GitHub returned HTTP 404 for the existing manifest attestation lookup. No release was published. Verify the next authorized release against its tag and workflow before closing this item.

### Static Linux validation

- [x] Reject unrecognized libpcap options and require the installed static archive.
- [x] Verify Linux linkage, the Go suite and executable PCAP and PCAPNG browsing through one CI and local target.

At bd2e9c8 the pinned libpcap configure script rejected --enable-static with fatal option checking. Removing that ignored flag retained libpcap.a. Linux make test-static passed the Go suite and drove the exact linkage-checked executable in a PTY with PCAP and both PCAPNG byte orders. Input bytes and directory checks passed. A temporary dynamic link against libpcap.so.1 failed the linkage check. A corrupt tarball failed checksum verification and a missing executable failed the terminal test. The normal terminal self-build also passed.

ShellCheck, actionlint, integration lint and make check passed locally (96.9% aggregate). The first make check collided with integration lint's lock. Running it after integration lint resolved the collision. Gremlins selected no production Go mutants. No capture runtime or performance limits changed. Hosted CI and signed tag verification remain outstanding.

### Verify digest coverage before writing the manifest

- [x] Exercise missing, duplicated and incorrect digest results with successful generation status, including a real verification pass.
- [x] Check the exact archive list and digest results before writing SHA256SUMS. Verify recovery and mutations without publishing.

At 828b7f0 the verifier accepted missing, repeated and extra valid lines. A wrong digest failed verification after the manifest had already been written. The script now checks the expected count and ordered asset names, then verifies all digests through standard input before writing the file.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit, positive | Compare exact names and digest bytes with independently calculated values | Passed |
| Integration | Real Bash and GNU sha256sum on five synthetic release archives | Passed |
| Negative | Missing, linked, empty and unexpected assets, malformed digest coverage | Passed |
| Stress | 100 extra files | Passed |
| Chaos | Interrupt generation, fail after full output, omit, duplicate, append or corrupt digests. Restore the tool and regenerate each manifest | Passed three race-enabled runs |
| Load | One fixed-size manifest per release, no sustained service | Inapplicable |
| Mutation | Eight explicit shell changes covering asset and digest checks | All detected. Bounded Gremlins selected no production Go changes and skipped 1,331 |
| Live signing | Verify tag and workflow for published assets | Blocked pending a separately authorized release |
