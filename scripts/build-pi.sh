#!/bin/sh
set -eu

PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
OUTPUT=${OUTPUT:-$PROJECT_ROOT/dist/raspi-media-player-linux-arm64}
NETWORK_OUTPUT=${NETWORK_OUTPUT:-$PROJECT_ROOT/dist/raspi-media-player-networkd-linux-arm64}
MAINT_OUTPUT=${MAINT_OUTPUT:-$PROJECT_ROOT/dist/raspi-media-player-maintd-linux-arm64}
VERSION=${VERSION:-dev-pi}
COMMIT=${COMMIT:-$(git -C "$PROJECT_ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)}
BUILT_AT=${BUILT_AT:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}

mkdir -p "$(dirname -- "$OUTPUT")"
mkdir -p "$(dirname -- "$NETWORK_OUTPUT")"
mkdir -p "$(dirname -- "$MAINT_OUTPUT")"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath \
    -ldflags "-X main.version=$VERSION -X main.commit=$COMMIT -X main.builtAt=$BUILT_AT" \
    -o "$OUTPUT" "$PROJECT_ROOT/cmd/raspi-media-player"

echo "Built $OUTPUT"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath \
    -o "$NETWORK_OUTPUT" "$PROJECT_ROOT/cmd/raspi-media-player-networkd"
echo "Built $NETWORK_OUTPUT"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath \
    -o "$MAINT_OUTPUT" "$PROJECT_ROOT/cmd/raspi-media-player-maintd"
echo "Built $MAINT_OUTPUT"
