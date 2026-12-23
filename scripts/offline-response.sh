#!/bin/sh
# Give each large capture its own process and keep results for both formats on failure.
set -eu
result=0
for trial in TestOfflineResponse TestClassicOfflineResponse TestDenseOfflineResponse TestDenseClassicOfflineResponse; do
    if ! output=$(go test -count=1 -tags=performance -v ./internal/ui -run "^$trial$"); then
        result=1
    fi
    printf '%s\n' "$output"
    # Go exits successfully for unmatched patterns and skipped tests.
    if ! printf '%s\n' "$output" | grep -q "^--- PASS: $trial ("; then
        printf 'Missing pass for %s\n' "$trial" >&2
        result=1
    fi
done
exit "$result"
