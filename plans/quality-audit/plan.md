# Branch quality audit

Validate the combined mutation baseline from origin/main, make offline and performance workflows discoverable and verify documentation builds in CI.

- [x] Run make mutation against the fetched default branch and examine every survivor.
- [x] Build the Material guide with locked tools, link the accepted ADR and update README navigation.
- [x] Check links, documented flag examples, workflow lint and make check.

Integration uses the actual strict documentation build. Positive and negative checks cover rendered pages and invalid links in a disposable copy. Existing product tests cover command behavior. Static pages have no live service, runtime stress, chaos or sustained load target. The full-branch mutation audit covers production Go changes.

## Evidence

- Strict build rendered five indexed pages. An invalid link in a temporary copy failed the build. README anchors and actionlint passed.
- Equivalent single-frame PCAP and PCAPNG files produced identical TCP SYN reports with the documented commands. Both input checksums remained unchanged.
- make check passed with 96.1% aggregate coverage.
- Material reports support ending May 5, 2027. Leave the notice visible pending the migration decision.
- Against origin/main at cc189b0, make mutation killed 372 of 372 selected mutants with 349 skipped by the tool. No survivors, timeouts, errors or uncovered mutants.
- At 0a56051, make performance-history handled one million 1 KiB UDP payloads at 102,423 frames/s including shutdown. Across 47 transitions per view, p95 was 16.51 ms for help and 16.12 ms for live, rounded up. No reported drops, failed writes or pending frames.
- Windows amd64 CLI and macOS arm64 store tests cross-compiled. Native runs remain unverified.

## Combined audit at 8602246

With the offline benchmark extensions in the working tree, make mutation against freshly fetched origin/main at cc189b0 killed 720 of 720 selected mutants in 17 minutes 40 seconds. The tool skipped 322. No selected mutant survived, lacked coverage, timed out or errored. Performance-tagged test logic requires separate fault injection.
