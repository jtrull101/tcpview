#!/bin/sh
# Require an explicit pass for every named trial, even when Go returns success.
set -eu
if [ "$#" -eq 0 ]; then
    echo 'No performance trials specified' >&2
    exit 2
fi
result=0
# The first name selects the Go test. Additional names require individual subtest results.
for expected do
    trial=${expected%% *}
    if ! sh scripts/require-pass.sh "$expected" go test -count=1 -tags=performance -v ./internal/ui -run "^$trial$"; then
        result=1
    fi
done
exit "$result"
