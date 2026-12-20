# Installer verification

Require one exact checksum entry for the requested asset. An unavailable manifest and a legacy release without checksums are indistinguishable to the installer. Fail before extracting either one.

- [x] Reproduce missing manifests and similar asset names using local synthetic releases.
- [x] Require successful download and exact matching. Document the compatibility impact.
- [x] Run parallel shell integration cases for success, mismatch, missing, duplicate and interrupted manifests. Check that existing binaries remain unchanged. Inject verification faults.

The installer runs once per download and has no sustained request workload. Package authenticity beyond the release checksum remains a separate signing project.

### Parallel fixture execution

- [x] Reproduce the exact-entry failure under parallel coverage. The kernel rejected the new uname script with ETXTBSY.
- [x] Use shell functions in the isolated child so no writable fixture becomes an executable. Verify failure diagnostics and all four mutations.

Keep the real installer, tar, digest and install commands. Only the platform and local downloads are simulated. No open decisions.

Ten parallel race-enabled repetitions passed all seven installer cases and all four mutations. The negative cases require the expected diagnostic. The large manifest covers stress and interrupted delivery covers chaos. This test-only change adds no standalone production unit or sustained workload.
