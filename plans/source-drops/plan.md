# Capture source loss

Show local capture loss separately from application archive counters. Use the packet reader to sample libpcap so that reading and sampling never overlap. Coalesce refresh requests, and serialize sampling with handle close. Unsupported sources and failed reads must never imply zero loss.

- [x] Reproduce missing source counters and test unavailable states.
- [x] Integrate handle snapshots into the UI without blocking render.
- [x] Test counts, unavailable statistics, recovery, simultaneous requests, load, closing and mutation coverage.

Remote counters require a separate transport signal. Real device loss measurement requires a live NIC.

- [x] Stabilize the observed 25-to-23 interface inventory failure. Preserve 20 real enumerations and compare every mapped device with its source and a full replay of the same snapshot.
