# Troubleshooting

Run `sudo raspi-media-player-service config-check` first, then
`sudo service raspi-media-player status`. `scripts/diagnose.sh` produces a
compact support report (`sudo raspi-media-player-diagnose`) with OS/binary
versions, health, queue and player state,
process resource use, and recent logs. It omits cookies, passwords, session
tokens, and source URLs from the queue summary and redacts URL credentials in
logs.

For stability observation, `raspi-media-player-soak` checks health, queue
revision monotonicity, and process CPU/RSS every ten seconds for one hour by
default. Override `DURATION_SECONDS` and `INTERVAL_SECONDS` for longer runs.

## No sound

Confirm the web UI says `playing`, volume is nonzero, and `mpv` is present.
Run `aplay -l`, compare the desired ALSA device with
`RASPI_MEDIA_PLAYER_AUDIO_DEVICE`, and inspect the application log for mpv
startup errors. On the validated Pi the analog output is
`alsa/plughw:CARD=Headphones,DEV=0`.

## Stream fails or stalls

Try KFJC from the household station directory. If it works, the other URL is
unreachable or not a direct media stream. For YouTube, confirm `yt-dlp` and its
supported Deno JavaScript runtime are installed and current. Failed provider
items do not block later direct streams; see `sources.md`.

## Service will not start

Check configuration, ownership of `/var/lib/raspi-media-player`, the configured
mpv path, and whether port 8080 is already in use. The service log is
`/var/log/raspi-media-player.log`. Restore the last SQLite backup using the
procedure in `operations.md` if migration/database errors persist.

## Browser looks stale

The interface reconnects its Server-Sent Events stream automatically. Reload
once, then verify `/api/v1/health/ready` from the same device and confirm local
firewall/Wi-Fi isolation is not blocking the Pi.

## Phone cannot find or open the Pi hotspot

Wait about 30 seconds after boot for saved Wi-Fi attempts. The fallback network
is `Jukebox-<id>` and has **no password**. If the phone does not open a captive
page, visit `http://10.42.0.1:8080/wifi-setup.html` manually while connected
to the hotspot.
Some phones mark the hotspot as having no internet; stay connected to it for
setup. Use `sudo systemctl status raspi-media-player-networkd` and
`sudo journalctl -u raspi-media-player-networkd -b` for daemon errors. Run
`sudo raspi-media-player-network-preflight wlan0` to check NetworkManager, the
permanent MAC, AP support, and `dnsmasq`.

## Pi did not stay on the new Wi-Fi

If the selected network fails to connect, the Pi tries other saved networks,
then returns to its hotspot if none connect. Rejoin `Jukebox-<id>` and check the
network name and password. A successful connection stays active without a
separate confirmation step. If your phone cannot open the web UI after the Pi
joins Wi-Fi, check whether that Wi-Fi isolates connected devices from each
other.
