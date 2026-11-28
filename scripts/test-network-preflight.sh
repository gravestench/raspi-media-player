#!/bin/sh
set -eu

project_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d "${TMPDIR:-/tmp}/raspi-network-preflight.XXXXXX")
trap 'rm -rf "$test_dir"' EXIT INT TERM

cat >"$test_dir/nmcli" <<'EOF'
#!/bin/sh
case "$*" in
    '-t -f RUNNING general') echo running ;;
    '-g GENERAL.TYPE device show wlan0') echo wifi ;;
    '-g WIFI-PROPERTIES.AP device show wlan0')
        if [ "${NMCLI_TEST_MODE:-}" = no_ap ]; then echo no; else echo yes; fi ;;
    *) exit 2 ;;
esac
EOF
cat >"$test_dir/ethtool" <<'EOF'
#!/bin/sh
case "$*" in
    '-P wlan0')
        [ "${ETHTOOL_TEST_MODE:-}" = missing_mac ] || echo 'Permanent address: dc:a6:32:4f:a4:a9' ;;
    *) exit 2 ;;
esac
EOF
cat >"$test_dir/dnsmasq" <<'EOF'
#!/bin/sh
exit 0
EOF
chmod +x "$test_dir/nmcli" "$test_dir/dnsmasq" "$test_dir/ethtool"
export ETHTOOL_BIN="$test_dir/ethtool"
export DNSMASQ_BIN="$test_dir/dnsmasq"

PATH="$test_dir:$PATH" sh "$project_root/scripts/network-preflight.sh" wlan0 >"$test_dir/out" 2>&1 || {
    cat "$test_dir/out" >&2
    echo "healthy NetworkManager fixture was rejected" >&2
    exit 1
}

if NMCLI_BIN=/does/not/exist DNSMASQ_BIN="$test_dir/dnsmasq" sh "$project_root/scripts/network-preflight.sh" wlan0 >"$test_dir/out" 2>&1; then
    echo "missing NetworkManager was accepted" >&2
    exit 1
fi
grep -q 'NetworkManager' "$test_dir/out" || { echo "missing NetworkManager error was unclear" >&2; exit 1; }

if ETHTOOL_TEST_MODE=missing_mac PATH="$test_dir:$PATH" sh "$project_root/scripts/network-preflight.sh" wlan0 >"$test_dir/out" 2>&1; then
    echo "missing permanent MAC was accepted" >&2
    exit 1
fi
grep -q 'permanent MAC' "$test_dir/out" || { echo "missing MAC error was unclear" >&2; exit 1; }

if NMCLI_TEST_MODE=no_ap PATH="$test_dir:$PATH" sh "$project_root/scripts/network-preflight.sh" wlan0 >"$test_dir/out" 2>&1; then
    echo "Wi-Fi device without AP support was accepted" >&2
    exit 1
fi
grep -q 'access point' "$test_dir/out" || { echo "missing AP mode error was unclear" >&2; exit 1; }

echo "network preflight: passed"
