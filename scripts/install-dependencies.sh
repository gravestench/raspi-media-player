#!/bin/sh
set -eu

# Non-login SSH sessions do not consistently include administrative command
# directories, even when their tools are installed.
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH

usage() {
    cat <<'EOF'
Usage: install-dependencies.sh [--check]

Install Raspberry Pi runtime and test dependencies on Debian/Raspberry Pi OS.
The script is idempotent and uses sudo automatically when not run as root.

  --check   Report missing packages and commands without changing the system.
EOF
}

MODE=install
case "${1:-}" in
    "") ;;
    --check) MODE=check ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
esac

if [ ! -r /etc/os-release ]; then
    echo "Cannot identify this operating system: /etc/os-release is missing." >&2
    exit 1
fi

# shellcheck disable=SC1091
. /etc/os-release
case "${ID:-}" in
    debian|raspbian) ;;
    *)
        echo "Unsupported operating system '${ID:-unknown}'; Debian or Raspberry Pi OS is required." >&2
        exit 1
        ;;
esac

if ! command -v dpkg-query >/dev/null 2>&1 || ! command -v apt-get >/dev/null 2>&1; then
    echo "This system does not provide the required dpkg/apt tools." >&2
    exit 1
fi

PACKAGES="
alsa-utils
bluez
bluez-alsa-utils
avahi-daemon
ca-certificates
curl
dnsmasq-base
ethtool
ffmpeg
jq
libasound2-plugin-bluez
lsb-base
mpv
network-manager
passwd
procps
python3-pip
sqlite3
unzip
yt-dlp
"

missing_packages=""
for package in $PACKAGES; do
    if ! dpkg-query -W -f='${Status}' "$package" 2>/dev/null | grep -q '^install ok installed$'; then
        missing_packages="$missing_packages $package"
    fi
done

if [ "$MODE" = check ]; then
    if [ -n "$missing_packages" ]; then
        echo "Missing packages:$missing_packages" >&2
        exit 1
    fi

    missing_commands=""
    for command_name in aplay bluetoothctl bluealsa bluealsa-aplay curl deno dnsmasq ethtool ffmpeg getent groupadd hostnamectl jq mpv nmcli sqlite3 start-stop-daemon systemctl systemd-run usermod yt-dlp; do
        if ! command -v "$command_name" >/dev/null 2>&1; then
            missing_commands="$missing_commands $command_name"
        fi
    done
    if [ -n "$missing_commands" ]; then
        echo "Packages are installed, but commands are unavailable:$missing_commands" >&2
        exit 1
    fi

    if ! python3 -m pip show yt-dlp-ejs >/dev/null 2>&1; then
        echo "yt-dlp's JavaScript challenge-solver scripts are unavailable (missing yt-dlp-ejs)." >&2
        exit 1
    fi

    echo "All Raspberry Pi dependencies are installed."
    exit 0
fi

if [ "$(id -u)" -eq 0 ]; then
    SUDO=""
elif command -v sudo >/dev/null 2>&1; then
    SUDO=sudo
else
    echo "Run this script as root or install sudo." >&2
    exit 1
fi

if [ -n "$missing_packages" ]; then
    echo "Installing Raspberry Pi dependencies:$missing_packages"
    $SUDO apt-get update
    # SC2086 is intentional: apt-get requires the package list as separate words.
    # shellcheck disable=SC2086
    $SUDO apt-get install -y --no-install-recommends $missing_packages
fi

if ! command -v deno >/dev/null 2>&1; then
    deno_tmp=$(mktemp -d "${TMPDIR:-/tmp}/raspi-media-player-deno.XXXXXX")
    trap 'rm -rf "$deno_tmp"' EXIT INT TERM
    echo "Installing Deno for yt-dlp YouTube challenge support."
    curl --fail --silent --show-error --location https://deno.land/install.sh --output "$deno_tmp/install.sh"
    DENO_INSTALL="$deno_tmp/deno" sh "$deno_tmp/install.sh"
    $SUDO install -m 0755 "$deno_tmp/deno/bin/deno" /usr/local/bin/deno
fi

# Raspberry Pi OS's yt-dlp package does not currently include the external
# challenge-solver scripts required by YouTube. The official "default" extra
# installs those scripts and keeps them matched to yt-dlp.
$SUDO python3 -m pip install --break-system-packages --upgrade 'yt-dlp[default]'

echo "Dependency installation complete."
exec "$0" --check
