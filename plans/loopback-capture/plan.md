# Live capture counters

Verify the real Linux libpcap counters using synthetic UDP on a private loopback interface. Use a new unprivileged network namespace so no host traffic enters the capture.

- [x] Check normal live delivery and available stats through NewLive.
- [x] Overflow a deliberately small capture buffer before the reader starts and compare reported values with libpcap.
- [x] Verify capture recovery, run the race detector and repository checks.

No host interfaces or credentials are needed. This exercises the kernel and libpcap, excluding physical device drops.

Observed 8,161 kernel drops according to both libpcap and the reader. Linux loopback counts both directions. A fresh handle reported zero drops and decoded the next packet.
