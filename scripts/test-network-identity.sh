#!/bin/sh
set -eu

project_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d "${TMPDIR:-/tmp}/raspi-network-identity.XXXXXX")
trap 'rm -rf "$test_dir"' EXIT INT TERM

cat >"$test_dir/networkd" <<'EOF'
#!/bin/sh
printf '{"id":"%s","hostname":"jukebox-%s","hotspot_ssid":"Jukebox-%s"}\n' "${IDENTITY_TEST_ID:-2ccd2}" "${IDENTITY_TEST_ID:-2ccd2}" "${IDENTITY_TEST_ID:-2ccd2}"
EOF
cat >"$test_dir/hostnamectl" <<'EOF'
#!/bin/sh
case "$1" in
    --static) cat "$IDENTITY_TEST_HOSTNAME" ;;
    set-hostname) printf '%s\n' "$2" >"$IDENTITY_TEST_HOSTNAME"; printf '%s\n' "$2" >>"$IDENTITY_TEST_CALLS" ;;
    *) exit 2 ;;
esac
EOF
chmod +x "$test_dir/networkd" "$test_dir/hostnamectl"
printf 'old-pi\n' >"$test_dir/current-hostname"
export IDENTITY_STATE_DIR="$test_dir/state"
export NETWORKD_BIN="$test_dir/networkd"
export HOSTNAMECTL_BIN="$test_dir/hostnamectl"
export IDENTITY_TEST_HOSTNAME="$test_dir/current-hostname"
export IDENTITY_TEST_CALLS="$test_dir/calls"

sh "$project_root/scripts/network-identity.sh" >"$test_dir/out"
[ "$(cat "$test_dir/state/id")" = 2ccd2 ] || { echo "derived ID was not persisted" >&2; exit 1; }
[ "$(cat "$test_dir/current-hostname")" = jukebox-2ccd2 ] || { echo "OS hostname was not migrated" >&2; exit 1; }

IDENTITY_TEST_ID=eac89 sh "$project_root/scripts/network-identity.sh" >"$test_dir/out"
[ "$(cat "$test_dir/state/id")" = 2ccd2 ] || { echo "upgrade changed the stable ID" >&2; exit 1; }
[ "$(wc -l <"$test_dir/calls" | tr -d ' ')" = 1 ] || { echo "upgrade renamed the host again" >&2; exit 1; }

echo "network identity migration: passed"
