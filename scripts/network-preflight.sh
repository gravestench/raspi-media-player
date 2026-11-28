#!/bin/sh
set -eu

device=${1:-wlan0}
nmcli_bin=${NMCLI_BIN:-nmcli}
dnsmasq_bin=${DNSMASQ_BIN:-dnsmasq}
ethtool_bin=${ETHTOOL_BIN:-/usr/sbin/ethtool}

if ! command -v "$nmcli_bin" >/dev/null 2>&1; then
    echo "NetworkManager (nmcli) is required to manage Pi Wi-Fi; install or enable it before deploying." >&2
    exit 1
fi
if ! command -v "$dnsmasq_bin" >/dev/null 2>&1; then
    echo "dnsmasq-base is required for the fallback hotspot's DHCP and DNS." >&2
    exit 1
fi
if ! command -v "$ethtool_bin" >/dev/null 2>&1; then
    echo "ethtool is required to read the permanent Wi-Fi MAC address." >&2
    exit 1
fi
if [ "$("$nmcli_bin" -t -f RUNNING general 2>/dev/null || true)" != running ]; then
    echo "NetworkManager is not running; the existing network configuration was not changed." >&2
    exit 1
fi
if [ "$("$nmcli_bin" -g GENERAL.TYPE device show "$device" 2>/dev/null || true)" != wifi ]; then
    echo "NetworkManager is not managing Wi-Fi device $device." >&2
    exit 1
fi
permanent_mac=$("$ethtool_bin" -P "$device" 2>/dev/null | sed -n 's/^Permanent address: //p' || true)
if ! printf '%s\n' "$permanent_mac" | grep -Eq '^([[:xdigit:]]{2}:){5}[[:xdigit:]]{2}$'; then
    echo "Wi-Fi device $device has no usable permanent MAC address." >&2
    exit 1
fi
if [ "$("$nmcli_bin" -g WIFI-PROPERTIES.AP device show "$device" 2>/dev/null || true)" != yes ]; then
    echo "Wi-Fi device $device does not support access point mode." >&2
    exit 1
fi
echo "NetworkManager Wi-Fi device $device supports fallback hotspot setup."
