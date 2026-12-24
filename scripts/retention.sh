#!/bin/sh
# Verify the frame generator independently of each timed retention workload.
exec sh scripts/performance-trials.sh TestRetentionTargetRate 'TestTCPFrameSource TestTCPFrameSource/zero TestTCPFrameSource/entropy' TestEntropyRetentionTargetRate
