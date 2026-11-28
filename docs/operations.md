# Raspberry Pi service operations

The application runs as the dedicated `raspi-media-player` user through the
SysV init script `/etc/init.d/raspi-media-player`. A separate root-owned
`raspi-media-player-networkd.service` manages Wi-Fi recovery through
NetworkManager. It exposes a Unix socket to the application group; only Admin
users can use its Wi-Fi controls through the web UI.

A separate root-owned `raspi-media-player-maintd.service` installs verified
GitHub releases requested by an administrator. Its Unix socket is restricted
to the player service group and accepts only fixed release operations. Check
it with `sudo systemctl status raspi-media-player-maintd` if Admin reports
updates unavailable.

## Install and upgrade

Install the dependencies once with `scripts/install-dependencies.sh`, then use
`make deploy-pi` from the development machine. Deployment cross-compiles the
ARM64 binaries, uploads a staging bundle, and runs the service manager's
`upgrade` action. Existing `/etc/default/raspi-media-player` and SQLite data are
preserved. A new sample defaults file is installed under
`/usr/share/raspi-media-player/` for comparison.

The first deployment after adding web upgrades installs the maintenance
helper. Later upgrades can start from Admin. Before changing service assets,
the helper writes a consistent SQLite backup and a copy of the old installed
files under `/var/lib/raspi-media-player-maintd/`. It restores both if the new
version fails its startup check. Check
`/var/lib/raspi-media-player-maintd/status.json` and the service logs when a
restart or rollback does not complete.

For a bundle already copied onto the Pi:

```sh
sudo ./service-manager.sh install /path/to/bundle
sudo ./service-manager.sh upgrade /path/to/bundle
sudo raspi-media-player-service config-check
```

Use `sudo service raspi-media-player start|stop|restart|status`. Installation
runs `update-rc.d raspi-media-player defaults`, enabling startup in normal
multi-user runlevels on Debian and Raspberry Pi OS. The init metadata orders
startup after networking, remote filesystems, and logging. Network streams are
retried/skipped by the playback controller when connectivity is late or
temporarily unavailable; the web service itself remains available locally.

Use `sudo systemctl status raspi-media-player-networkd` to inspect Wi-Fi
recovery. On first installation, deployment assigns a hostname and hotspot
name with the same stable five-character ID. Upgrade and uninstall preserve
`/var/lib/raspi-media-player-networkd/id` and NetworkManager Wi-Fi profiles.
To deliberately reprovision after replacing a Wi-Fi adapter, stop the network
service, remove that ID file and the `raspi-media-player-hotspot` NetworkManager
profile, then redeploy while connected through another path.

## Configuration

Edit `/etc/default/raspi-media-player`, then run the configuration check and
restart. The supplied file documents all runtime values: bind and database
paths, structured logging, access mode and rate limits, session/password
settings, mpv/audio settings, retry policy, and history retention.

```sh
sudo raspi-media-player-service config-check
sudo service raspi-media-player restart
```

## Backup and restore

Create a consistent online SQLite backup and separately copy the configuration:

```sh
sudo install -d -m 0700 /var/backups/raspi-media-player
sudo sqlite3 /var/lib/raspi-media-player/player.sqlite ".backup '/var/backups/raspi-media-player/player.sqlite'"
sudo cp -p /etc/default/raspi-media-player /var/backups/raspi-media-player/default
```

To restore, stop the service, preserve the current database as a rollback copy,
install the backup with service ownership, restore the configuration, and start
the service. Never copy a live SQLite database with plain `cp`.

```sh
sudo service raspi-media-player stop
sudo cp -p /var/lib/raspi-media-player/player.sqlite /var/lib/raspi-media-player/player.sqlite.before-restore
sudo install -o raspi-media-player -g raspi-media-player -m 0600 /var/backups/raspi-media-player/player.sqlite /var/lib/raspi-media-player/player.sqlite
sudo install -m 0644 /var/backups/raspi-media-player/default /etc/default/raspi-media-player
sudo service raspi-media-player start
```

## Uninstall

`sudo raspi-media-player-service uninstall` stops and disables the player,
network, and maintenance services and removes their binaries and service
files. It preserves the database,
configuration, logs, service account, Wi-Fi profiles, and stable Pi ID so a
reinstall or manual recovery is possible. Remove preserved paths manually only
after taking a backup.

## Fresh installation with preserved configuration

To return to the guided wizard while keeping operator configuration, first read
the actual database and image-cache paths from `/etc/default/raspi-media-player`.
Stop/uninstall the service, remove that database plus its exact `-wal` and `-shm`
sidecars, remove generated image cache contents, and deploy again. Do not remove
the defaults file or settings encryption key. Confirm
`RASPI_MEDIA_PLAYER_SETUP_REQUIRED=true` before restart.

After reinstalling, verify:

```sh
curl http://jukebox.local:8080/api/v1/setup/status
curl -o /dev/null -w '%{http_code}\n' http://jukebox.local:8080/api/v1/queue
```

Setup status must report `"installed":false`; the normal queue API must return
503 until the wizard creates the new administrator. This procedure permanently
erases accounts, sessions, queue, history, library, settings overrides, and
cached fair-rotation turns because all are stored in SQLite.
