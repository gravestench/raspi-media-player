#!/bin/sh
set -eu

state_dir=${IDENTITY_STATE_DIR:-/var/lib/raspi-media-player-networkd}
networkd=${NETWORKD_BIN:-/usr/local/bin/raspi-media-player-networkd}
hostnamectl=${HOSTNAMECTL_BIN:-hostnamectl}
id_file=$state_dir/id

if [ -e "$id_file" ]; then
    id=$(cat "$id_file")
    if ! printf '%s\n' "$id" | grep -Eq '^[0-9a-f]{5}$'; then
        echo "Invalid saved Pi identity in $id_file" >&2
        exit 1
    fi
    echo "Preserved Pi identity jukebox-$id."
    exit 0
fi

identity=$("$networkd" identity)
id=$(printf '%s\n' "$identity" | jq -er '.id')
if ! printf '%s\n' "$id" | grep -Eq '^[0-9a-f]{5}$'; then
    echo "Network daemon returned an invalid Pi identity." >&2
    exit 1
fi

install -d -m 0750 "$state_dir"
hostname=jukebox-$id
if [ "$("$hostnamectl" --static)" != "$hostname" ]; then
    "$hostnamectl" set-hostname "$hostname"
fi
temporary=$(mktemp "$state_dir/.id.XXXXXX")
trap 'rm -f "$temporary"' EXIT INT TERM
printf '%s\n' "$id" >"$temporary"
chmod 0644 "$temporary"
mv "$temporary" "$id_file"
echo "Assigned Pi identity $hostname."
