# Installer verification

Require one exact checksum entry for the requested asset. An unavailable manifest and a legacy release without checksums are indistinguishable to the installer. Fail before extracting either one.

- [x] Reproduce missing manifests and similar asset names using local synthetic releases.
- [x] Require successful download and exact matching. Document the compatibility impact.
- [x] Run parallel shell integration cases for success, mismatch, missing, duplicate and interrupted manifests. Check that existing binaries remain unchanged. Inject verification faults.

The installer runs once per download and has no sustained request workload. Package authenticity beyond the release checksum remains a separate signing project.
