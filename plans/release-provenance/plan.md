# Release provenance

Constrain build permissions, require the five expected nonempty archives, hash exact asset names and attest those archives plus the checksum manifest before publication. Preserve the installer's existing checksum checks. Do not create a release during development.

- [x] Reproduce incomplete archive acceptance.
- [x] Validate the release set and add pinned build provenance to the publishing job.
- [x] Check isolated fixtures, mutation of release inputs, workflow lint and standard gates.
- [ ] Verify an actual published release against its source tag and workflow.

Exercise valid and invalid artifact sets, interrupted digest generation, name changes and empty archives. Unit checks cover naming and file types. Integration uses the actual shell and digest tool. Stress uses excess artifacts. Sustained network load is inapplicable to a single release. Live signing requires a separately authorized GitHub tag workflow.

The previous shell step accepted missing assets and a linked archive. The new step requires exactly five named, regular, nonempty files, checks each generated digest and refuses a partial digest stream. The release job uses actions/attest v4.2.2 pinned by commit (MIT) to sign the downloaded archives and manifest. Build jobs receive read-only repository access. Only the publishing job can write contents, request an identity token and write attestations.

Recomputing the five published v0.1.0 checksums matched the original manifest after sorting. GitHub returned HTTP 404 for the existing manifest attestation lookup. No release was published. Verify the next authorized release against its tag and workflow before closing this item.
