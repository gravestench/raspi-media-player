#!/bin/sh
set -eu

PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
: "${TARGET:?Set TARGET to the Raspberry Pi SSH destination, for example user@jukebox.local}"
REMOTE_STAGE=/tmp/raspi-media-player-deploy
BINARY=$PROJECT_ROOT/dist/raspi-media-player-linux-arm64
NETWORK_BINARY=$PROJECT_ROOT/dist/raspi-media-player-networkd-linux-arm64
MAINT_BINARY=$PROJECT_ROOT/dist/raspi-media-player-maintd-linux-arm64

"$PROJECT_ROOT/scripts/build-pi.sh"

ssh "$TARGET" "mkdir -p '$REMOTE_STAGE'"
scp "$BINARY" \
    "$NETWORK_BINARY" \
    "$MAINT_BINARY" \
    "$PROJECT_ROOT/deploy/raspi-media-player.init" \
    "$PROJECT_ROOT/deploy/raspi-media-player.default" \
    "$PROJECT_ROOT/deploy/raspi-media-player-networkd.service" \
    "$PROJECT_ROOT/deploy/raspi-media-player-maintd.service" \
    "$PROJECT_ROOT/scripts/install-dependencies.sh" \
    "$PROJECT_ROOT/scripts/service-manager.sh" \
	"$PROJECT_ROOT/scripts/network-preflight.sh" \
	"$PROJECT_ROOT/scripts/network-identity.sh" \
	"$PROJECT_ROOT/scripts/diagnose.sh" \
	"$PROJECT_ROOT/scripts/soak.sh" \
    "$TARGET:$REMOTE_STAGE/"

ssh -t "$TARGET" "\
set -eu; \
sudo sh '$REMOTE_STAGE/install-dependencies.sh' --check || sudo sh '$REMOTE_STAGE/install-dependencies.sh'; \
sudo sh '$REMOTE_STAGE/service-manager.sh' upgrade '$REMOTE_STAGE'; \
sudo systemctl is-active --quiet raspi-media-player-networkd.service; \
sudo service raspi-media-player status; \
rm -rf '$REMOTE_STAGE'"

echo "Deployed to $TARGET"
