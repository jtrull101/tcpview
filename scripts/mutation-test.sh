#!/bin/sh
# A panicking mutant can interrupt cleanup in every parallel test in its process.
# Reclaim their private files before another mutant starts on this worker.
set -eu
fixtures=$(mktemp -d "${TMPDIR:-${TCPVIEW_MUTATION_STAGE:-/tmp}}/tcpview-mutation.XXXXXXXX")
trap 'rm -rf -- "$fixtures"' EXIT
if [ "$1" = --stage ]; then
    # This parent stays outside the worker scope so its trap survives a group OOM.
    shift
    TCPVIEW_MUTATION_STAGE="$fixtures" "$@"
else
    TMPDIR="$fixtures" "$@"
fi
