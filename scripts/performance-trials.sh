#!/bin/sh
# Require an explicit pass for every named trial, even when Go returns success.
set -eu
if [ "$#" -eq 0 ]; then
    echo 'No performance trials specified' >&2
    exit 2
fi
result=0
for trial do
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
