#!/bin/sh
# Keep each large offline capture in its own process.
exec sh scripts/performance-trials.sh TestOfflineResponse TestClassicOfflineResponse TestDenseOfflineResponse TestDenseClassicOfflineResponse \
    TestOfflineClockJumpResponse/pcap TestOfflineClockJumpResponse/pcapng \
    TestOfflineClockJumpResponse/partial TestOfflineClockJumpResponse/gap
