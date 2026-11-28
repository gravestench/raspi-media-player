#!/bin/sh
set -eu

state_dir=${IDENTITY_STATE_DIR:-/var/lib/raspi-media-player-networkd}
networkd=${NETWORKD_BIN:-/usr/local/bin/raspi-media-player-networkd}
hostnamectl=${HOSTNAMECTL_BIN:-hostnamectl}
systemctl=${SYSTEMCTL_BIN:-systemctl}
hosts_file=${HOSTS_FILE:-/etc/hosts}
id_file=$state_dir/id

set_hostname() {
    hostname=jukebox-$id
    changed_hostname=0
    if [ "$("$hostnamectl" --static)" != "$hostname" ]; then
        "$hostnamectl" set-hostname "$hostname"
        changed_hostname=1
    fi
    if [ "$(awk '$1 == "127.0.1.1" { print $2; exit }' "$hosts_file")" != "$hostname" ]; then
        temporary_hosts=$(mktemp "$hosts_file.XXXXXX")
        cp -p "$hosts_file" "$temporary_hosts"
        awk -v host="$hostname" '
            $1 == "127.0.1.1" && !found {
                print "127.0.1.1 " host
                found = 1
                next
            }
            { print }
            END { if (!found) print "127.0.1.1 " host }
        ' "$hosts_file" >"$temporary_hosts"
        mv "$temporary_hosts" "$hosts_file"
    fi
    if [ "$changed_hostname" -eq 1 ] && "$systemctl" is-active --quiet avahi-daemon.service; then
        "$systemctl" try-restart avahi-daemon.service || echo "Could not refresh Avahi after hostname migration." >&2
    fi
}

if [ -e "$id_file" ]; then
    id=$(cat "$id_file")
    if ! printf '%s\n' "$id" | grep -Eq '^[0-9a-f]{5}$'; then
        echo "Invalid saved Pi identity in $id_file" >&2
        exit 1
    fi
    set_hostname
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
set_hostname
temporary=$(mktemp "$state_dir/.id.XXXXXX")
trap 'rm -f "$temporary"' EXIT INT TERM
printf '%s\n' "$id" >"$temporary"
chmod 0644 "$temporary"
mv "$temporary" "$id_file"
echo "Assigned Pi identity $hostname."
