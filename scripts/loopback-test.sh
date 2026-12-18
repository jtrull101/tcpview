#!/bin/sh
# Bring up only the new namespace's private loopback before executing the Go test binary.
set -eu
exec unshare --user --map-root-user --net sh -ec 'ip link set dev lo up; exec "$@"' tcpview "$@"
