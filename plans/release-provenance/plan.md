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

### Verify the staged executable

- [x] Demonstrate that a bad prebuilt executable can go untested.
- [x] Run the named summary suite on the exact staged executable before packaging on each platform and in Linux static validation.
- [x] Check wrong paths, process failures and successful staged execution locally.

At e5fc22e the summary runner ignored an extra program argument. Both a missing file and /bin/false returned a passing suite because the executable tests rebuilt the program. Packaging now selects the exact platform filename, copies it into the package and runs the named suite before archiving. The 17 executable cases use that file. Other summary checks still run in the Go test process.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Check that staging precedes summary verification and both archive commands follow it | Passed |
| Integration, positive | Linux static build plus a versioned build at a relative path containing spaces | All 45 summary results on both, six static terminal cases passed |
| Negative | Missing, empty and multiple paths, incorrect executable | Rejected |
| Chaos | Executable failures, broken summary output and truncated input recovery | Passed |
| Stress, load | Existing repeated 10,000-frame summary in the test process | Passed. No change to capture workload |
| Mutation | Omit, move or redirect the staged check | Three caught. Bounded Gremlins selected no production Go changes and skipped 1,331 |
| Native release | Windows amd64 test cross-build, ShellCheck and actionlint | Passed locally. Actual release matrix and signed publication remain blocked pending authorization |

### Isolate digest fault injection under parallel builds

- [x] Reproduce a busy executable fixture and require the incorrect digest diagnostic.
- [x] Load the digest double as a private Bash function and rerun concurrency and mutation checks.

During coverage collection the incorrect-digest mutation unexpectedly passed. The original failure lacked a diagnostic. A controlled overlay holding the shim open for writing reproduced a false rejection with Linux ETXTBSY (exit 126). The same overlay passed with the sourced function. The test now checks for the real verifier's mismatch diagnostic under the C locale. Ten parallel race-enabled repetitions passed, including all eight shell mutations. This changes only the fault fixture. Release packaging and load budgets are unchanged.
