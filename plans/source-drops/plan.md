# Capture source loss

Show local capture loss separately from application archive counters. Use the packet reader to sample libpcap so that reading and sampling never overlap. Coalesce refresh requests, and serialize sampling with handle close. Unsupported sources and failed reads must never imply zero loss.

- [x] Reproduce missing source counters and test unavailable states.
- [x] Integrate handle snapshots into the UI without blocking render.
- [x] Test counts, unavailable statistics, recovery, simultaneous requests, load, closing and mutation coverage.

Remote counters require a separate transport signal. Real device loss measurement requires a live NIC.

- [x] Stabilize the observed 25-to-23 interface inventory failure. Preserve 20 real enumerations and compare every mapped device with its source and a full replay of the same snapshot.

## Identify the source of sampled drops

- [x] Compare the ordinary counter-only probe with Linux receive statistics in an isolated emulated e1000 guest.
- [x] Distinguish reported zero, unavailable and nonzero libpcap counters. Explain the zero case in live help.
- [x] Verify fixture recovery, race, terminal load, drop tests, mutations, docs and repository checks.

At b104b82 a diskless Linux 7.3.6 guest with a QEMU e1000 and an isolated socket link passed the existing probe at zero. A temporary race-enabled fixture sent frames with an unhandled experimental EtherType followed by a distinct end marker. Before opening the ordinary handle, the guest recorded 0, 1, 32 and 128 additional rx_dropped events in four trials. Each fresh handle and CaptureDrops reported zero kernel and interface drops. With ordinary all-protocol handles already open the 32-frame fixture produced no rx_dropped increase. With a test-only protocol-specific libpcap 1.11.0 handle limited to the marker, Linux recorded 32 additional rx_dropped events during the trial but libpcap still reported zero. The experimental assertion equating those counters failed in both promiscuous and non-promiscuous mode. No driver misses were observed. These observations do not verify nonzero hardware losses or a physical NIC.

The display regression initially lacked the sample source and the help caveat. It now covers unavailable, zero, nonzero, failed and recovered samples. The isolated loopback test matched 8,161 kernel drops and recovered on a fresh handle. The terminal workload acknowledged one million frames at 104,855/s with no loss and 17.17 ms worst p95 rounded up. Gremlins selected no mutants for the text changes. Four bounded overlays removing the source label, swapping values, omitting the help caveat and reporting unavailable as zero all failed the display test.

Race checks, strict docs and make check passed with 97.3% aggregate coverage.

## Physical adapter

- [x] Compare one per-handle statistics sample on an authorized Linux PCI adapter without reading packets or generating traffic.

At `3e5d8af`, `TestPhysicalNICStats` passed once on `eno1`, matching both zeros from libpcap. The transient service ended after 65 ms. This comparison [verifies reporting](../quality-roadmap/plan.md#counter-only-linux-hardware-check) for this handle. It does not demonstrate that the driver exposes nonzero interface drops.
