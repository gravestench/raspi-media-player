#!/bin/sh
set -eu

archive=${1:?Usage: test-release-bundle.sh ARCHIVE}
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT HUP INT TERM
tar -xzf "$archive" -C "$stage"
bundle=$(find "$stage" -mindepth 1 -maxdepth 1 -type d -print -quit)
[ -n "$bundle" ] || { echo "Release archive has no bundle directory" >&2; exit 1; }

for asset in \
    raspi-media-player-linux-arm64 \
    raspi-media-player-networkd-linux-arm64 \
    raspi-media-player-maintd-linux-arm64 \
    raspi-media-player.init \
    raspi-media-player.default \
    raspi-media-player-networkd.service \
    raspi-media-player-maintd.service \
    network-preflight.sh \
    network-identity.sh \
    service-manager.sh \
    diagnose.sh \
    soak.sh; do
    [ -f "$bundle/$asset" ] || { echo "Missing release asset: $asset" >&2; exit 1; }
done

echo "Release bundle contains required service assets."
