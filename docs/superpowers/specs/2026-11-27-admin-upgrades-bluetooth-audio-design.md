# Admin upgrades and Bluetooth audio

## Intent

An administrator can keep a deployed House Jukebox current and set up its
speaker from the phone-friendly Admin page. The Pi checks this project's
GitHub releases, shows whether a later build is available, and installs one
only after an administrator chooses **Upgrade**. The same page discovers local
audio outputs and Bluetooth speakers, pairs a speaker, and selects where the
jukebox plays.

## Goals and boundaries

- Support the existing Debian 12 / Raspberry Pi OS ARM64 installation. Preserve
  `/etc/default/raspi-media-player`, the SQLite database, network profiles,
  administrator accounts, and saved audio choices during upgrades.
- Let an administrator choose the stable or rolling edge release channel. Show
  installed version, candidate version, release date, release-notes link,
  check/install progress, and clear failure or recovery status. Check on Admin
  load and on explicit request; never install on a timer.
- List usable local ALSA outputs and Bluetooth audio devices. Scan for nearby
  speakers; pair, trust, connect, disconnect, and forget them. Select an output
  and apply it to the running player without requiring a service restart.
- If a selected Bluetooth speaker disconnects, try to reconnect for a bounded
  period, then route playback to the last selected local output or the system
  default. Keep the Bluetooth preference and automatically switch playback
  back once the speaker reconnects. Show the actual active output and fallback
  state.
- The browser must not accept arbitrary artifact URLs, commands, file paths, or
  release repository names. All mutations require existing admin auth and CSRF
  checks. Non-Pi development runs show these controls as unavailable.
- This feature does not update OS packages, manage Bluetooth input devices,
  support a general audio mixer, or promise seamless audio during a service
  restart or a Bluetooth handoff.

## Current system and constraints

The installed player is an unprivileged SysV service that supervises `mpv` and
currently forces ALSA for explicit output devices. Admin stores an
`audio_device` override in SQLite, but it applies only after restart. A
separate root-owned NetworkManager helper already demonstrates the project's
Unix-socket admin pattern. Stable releases are SemVer tags; the edge release
replaces the `edge` tag and uses a date-and-commit build version. The configured
Git remote is `https://github.com/gravestench/raspi-media-player.git`, even
though the Go module path names a different owner. The release source will be
fixed to that origin in shipped code, not read from a `.git` directory on the
Pi or supplied by an HTTP request.

The existing `build-release.sh` archive omits several files that
`service-manager.sh upgrade` requires, including the network daemon and its
service assets. Correcting the archive and testing its contents is part of this
work. A deployed version without the new privileged helper needs one ordinary
operator deployment to bootstrap web-managed upgrades.

## Approaches

### Upgrade mechanism

1. **Chosen: a narrowly scoped root maintenance helper.** The web service
   requests a check or install through a local Unix socket. The helper owns
   downloads, checksum verification, staged installation, service restart,
   health check, and rollback. It accepts a release identity and fixed
   operations, never a shell command or arbitrary URL. This works while the
   web process restarts and keeps privileged file writes out of HTTP handlers.
2. Make the web service invoke `sudo service-manager.sh`. This is smaller at
   first, but requires a sudo rule for a web-facing process and makes progress
   and recovery during its own restart brittle.

### Bluetooth audio mechanism

1. **Chosen: BlueZ plus BlueALSA.** Install the Debian BlueZ, BlueALSA daemon,
   and ALSA plugin packages. Manage pairing through BlueZ and play to a
   device-specific BlueALSA ALSA PCM. This preserves the current headless ALSA
   model and supports Debian 12 ARM64 packages.
2. Replace audio routing with PipeWire and WirePlumber. It offers richer output
   policy, but adds a user audio session and headless seat configuration to the
   supported install. Custom `mpv` device values remain available for operators
   who already have PipeWire, without a full PipeWire pairing UI.

## Upgrade behavior

The Admin page has a **Software update** panel. It defaults to stable, remembers
the administrator's selected channel in application settings, and shows a
button to check again. Stable uses GitHub's latest non-prerelease release and
compares strict `vMAJOR.MINOR.PATCH` versions. Edge uses the release at tag
`edge`, its artifact's embedded commit, and GitHub commit ancestry to determine
whether it is newer than the running build. The UI does not call a different
edge build newer merely because its date string is later. Across channels,
the candidate commit must descend from the running commit. A channel switch
is clearly labeled and installation is disabled if the candidate is identical,
behind, or its order cannot be established. There is no downgrade control.

The helper fetches release metadata and only the expected ARM64 archive and
checksum asset from the fixed GitHub repository. It requires a valid archive
name and release tag, HTTPS, bounded download sizes and timeouts, an exact
SHA-256 match, and the expected bundle files. It rejects archive entries that
escape staging or contain unexpected special files. A single install lock
prevents concurrent upgrades. The helper stages the bundle and a rollback copy
of installed binaries and service assets. It also takes a consistent SQLite
backup before stopping playback, so a migration cannot strand the old binary
on a newer schema. The database path comes from installed operator
configuration, never an HTTP parameter. It then calls the existing service
manager's upgrade logic. It retains the old installation and database backup
until the restarted app reports healthy and the expected version; on failure
it restores both and starts the old services. Persistent status records the
attempt, result, and recovery outcome so the page can reconnect after its HTTP
session drops. If both new and old starts fail, the UI and logs report the
failure and leave the rollback files for operator repair.

The browser asks for confirmation before installation because playback and the
Admin connection will briefly stop. After confirmation it polls status and
version, reconnects when the app returns, and displays the completed version
or actionable failure. Checks do not interrupt playback.

## Audio behavior

The Admin page has an **Audio output** panel with the active output, preferred
output, local device choices, and Bluetooth devices with paired/connected
state. It offers **Scan**, **Pair and connect**, **Connect**, **Disconnect**, and
**Forget** actions where applicable. Scans are time-limited and make clear that
the speaker must be in pairing mode. Only Bluetooth devices advertising an
audio playback profile are selectable. Pairing requests that need an unknown
PIN or confirmation fail with a clear instruction; the first implementation
supports speakers with normal unattended pairing. Passwords and raw D-Bus
details are never shown in the browser.

BlueZ pairing and system Bluetooth changes run through fixed operations in the
same privileged helper used for upgrades. Device IDs are validated Bluetooth
addresses, and pairing uses BlueZ's structured API or argument-safe commands,
with bounded operation
timeouts. BlueALSA runs as an installed system service. The playback process
changes `mpv`'s `audio-device` property through its existing IPC socket;
forcing `--ao=alsa` for every explicit device is removed so the advanced
custom-device setting still works. The selected output is persisted in SQLite,
and startup reconnects the preferred trusted speaker before using it. A
separate local fallback choice is remembered. Device disappearance or audio
initialization failure triggers bounded reconnection and then local fallback.
When the preferred speaker later reconnects and its audio PCM becomes ready,
playback automatically returns to it; retry backoff avoids rapid switching
while the connection is unstable. The selected output and actual output remain
distinct in API responses. The current queue item may briefly pause or resume
at a different position during an output change, and the UI says playback may
be interrupted.

The existing raw `audio_device` setting becomes an advanced override. The new
device picker is the normal way to manage outputs; changing either control
keeps one effective preferred device rather than two conflicting values.

## API, installation, and verification

Add admin-only endpoints for release check/status/install and audio
status/scan/pair/connect/disconnect/forget/select. Keep device names and
release metadata as data, never HTML. Use the existing admin authentication,
CSRF protection, request IDs, structured logs, and bounded JSON decoding.
Only one upgrade or Bluetooth mutation runs at a time per operation class.

The installer adds BlueZ/BlueALSA packages, starts their services, installs the
privileged helper and its Unix-socket permissions, and checks that the needed
ALSA PCM and Bluetooth controller are available. Existing installations with
no Bluetooth adapter retain local-output controls and show Bluetooth as
unavailable. Uninstall removes the helper and service while preserving data,
config, and paired-device records unless the operator explicitly removes them.

Tests cover release parsing and ordering, edge ancestry, asset selection,
checksum and archive rejection, install concurrency, restart/rollback status,
admin and CSRF gating, Bluetooth address validation and device-state
transitions, output switching and fallback, and release bundle completeness.
The browser UI gets a phone-sized smoke check. Physical Pi checks cover local
ALSA, pairing a speaker, reboot/reconnect, disconnection/fallback, a stable and
edge check, a successful upgrade, and a deliberately bad archive recovery.

## Builder choices left open

Choose exact socket paths, status-file format, reconnect duration, check
timeouts, and BlueZ integration library or safe command wrapper. Prefer the
smallest solution that can be exercised with fake GitHub, BlueZ, ALSA, and
service-manager boundaries in automated tests.
