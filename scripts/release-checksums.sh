#!/usr/bin/env bash
# Validate the entire download directory before signing any release assets.
set -euo pipefail
shopt -s nullglob dotglob
tag=${GITHUB_REF_NAME:?missing release tag}
if [[ ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)*$ ]]; then
    echo "Invalid release tag" >&2
    exit 1
fi

cd artifacts
assets=(
    "tcpview-$tag-linux-amd64.tar.gz"
    "tcpview-$tag-linux-arm64.tar.gz"
    "tcpview-$tag-darwin-amd64.tar.gz"
    "tcpview-$tag-darwin-arm64.tar.gz"
    "tcpview-$tag-windows-amd64.zip"
)
entries=(*)
if (( ${#entries[@]} != ${#assets[@]} )); then
    echo "Unexpected number of release assets" >&2
    exit 1
fi
for asset in "${assets[@]}"; do
    if [[ ! -f $asset || -L $asset || ! -s $asset ]]; then
        echo "Missing or invalid release asset $asset" >&2
        exit 1
    fi
done
# Do not expose a partial manifest if the digest tool fails mid-stream.
manifest=$(sha256sum -- "${assets[@]}")
# --check validates listed files, so require each expected name exactly once first.
mapfile -t lines <<< "$manifest"
if (( ${#lines[@]} != ${#assets[@]} )); then
    echo "Unexpected number of release digests" >&2
    exit 1
fi
for i in "${!assets[@]}"; do
    if [[ ! ${lines[i]} =~ ^[0-9a-f]{64}"  ${assets[i]}"$ ]]; then
        echo "Invalid digest entry for ${assets[i]}" >&2
        exit 1
    fi
done
sha256sum --check --strict - <<< "$manifest"
printf '%s\n' "$manifest" > SHA256SUMS
