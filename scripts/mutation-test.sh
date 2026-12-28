#!/bin/sh
# A panicking mutant can interrupt cleanup in every parallel test in its process.
# Reclaim their private files before another mutant starts on this worker.
set -eu
fixtures=$(mktemp -d "${TMPDIR:-/tmp}/tcpview-mutation.XXXXXXXX")
trap 'rm -rf -- "$fixtures"' EXIT
TMPDIR="$fixtures" "$@"
