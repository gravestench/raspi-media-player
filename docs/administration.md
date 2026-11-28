# Guided installation and administration

## First boot

A fresh production database exposes only health/version APIs and the static
installer until setup is complete. Open the Pi's URL in a phone or desktop
browser and follow the full-screen steps. The wizard chooses household access,
creates the first local administrator, and optionally accepts a Last.fm API key.
No email address is requested.

Databases upgraded from an earlier release are marked installed automatically;
the oldest existing account is promoted so the household is not locked out.

The installer is transactionally single-use. Completing it creates an admin
session immediately. Losing every administrator is prevented by the API; keep a
database backup because there is intentionally no email recovery flow.

## Administrator area

Signed-in administrators see an **Admin** destination. It contains access,
queue, playback, library retention, metadata, skip-voting, and YouTube-search
settings plus account role management. Anonymous users and ordinary accounts
receive `401` or `403` from every `/api/v1/admin/*` endpoint.

Most low-level settings apply after restarting the daemon. Values stored by the
admin UI override `/etc/default/raspi-media-player` on the next start. Deployment
paths, the bind address, database location, logging destination, and encryption
bootstrap key stay operator-controlled because changing them from the running
web process would be unsafe.

## Software updates

The **Software update** panel shows the installed version and checks the
project's GitHub releases when Admin opens. Choose **Stable** for the latest
versioned release or **Edge** for the rolling build from `main`. **Check for
updates** refreshes the result. A build can be installed only when its version
or commit ancestry proves it is newer; changing channels does not allow a
downgrade. Installation starts only after an administrator clicks **Upgrade**
and confirms the short playback interruption.

The Pi's root-owned maintenance helper downloads the exact ARM64 release
archive and `checksums.txt` from `gravestench/raspi-media-player`, verifies
SHA-256 and archive contents, backs up installed assets and SQLite, then
restarts the services. Admin reconnects and shows the result. If the new app
does not start at the expected version, the helper restores the old assets and
database and reports a rollback. This updates the jukebox software, not OS
packages. A Pi installed before this feature needs one normal operator
deployment to install the helper before the Admin button can work.
That deployment also installs the BlueZ and BlueALSA dependencies for Admin
Bluetooth setup.

## Audio output

The **Audio output** panel shows the preferred output, the output playing now,
and the local fallback. Select a local output to apply it immediately. To use a
Bluetooth speaker, put it in pairing mode, scan nearby, click **Pair**, then
choose it as the preferred output. Only devices advertising an audio sink are
offered; a phone or input-only device will not be selectable. Device names are
shown as text.

Pairing uses an unattended BlueZ agent. Speakers that need a PIN or an on-screen
confirmation must be paired with another tool. If the speaker disconnects, the
jukebox tries to reconnect, plays through the local fallback, and switches back
automatically after reconnection. The panel reports a missing Bluetooth adapter
or unavailable BlueALSA service while local outputs remain usable.

## Secrets and Last.fm

The service manager generates `RASPI_MEDIA_PLAYER_SETTINGS_SECRET_KEY` in
`/etc/default/raspi-media-player` when it is absent. API keys saved in the UI are
AES-GCM encrypted before SQLite storage. Admin reads expose only a `configured`
boolean, never the key. Removing a key stores an explicit empty override so an
older environment value does not silently return after restart.

Create a Last.fm API key at <https://www.last.fm/api/account/create> and review
their terms at <https://www.last.fm/api/tos>. The Admin page can test either a
newly entered key or the stored key. Test failures are deliberately generic and
structured logs never contain the submitted value.

Back up the settings encryption key separately from the SQLite database. A
database copied without its key remains usable, but encrypted provider secrets
must be replaced.

## Household voting

Each browser receives a random, year-lived household-listener cookie. Signed-in
users vote by account identity. These identifiers are used only to count recent
activity and one vote per skip/removal target; activity and votes live in memory
and expire automatically.

The admin can enable voting, set the active-listener window, vote timeout, and
required percentage. One active listener always has a threshold of one. Votes
to skip or to remove another listener's, anonymous, or auto-queued item. Skip
votes clear on track changes; removal votes remain scoped to their queue item.
All votes are delivered in queue/SSE snapshots for immediate UI feedback.
Administrators retain immediate skip and removal overrides, and signed-in users
can always remove their own submissions directly.

## YouTube discovery and personal dashboards

YouTube search uses the installed `yt-dlp` executable with argument-safe process
execution and a bounded timeout. It does not use a shell. Search may be disabled
or result counts capped in Admin; direct YouTube URL queueing remains available.

Account dashboards are private to the current session. They combine that user's
submitted listening history, favorites, playlists, and genre counts from cached
enrichment. Any listed source can be queued from the dashboard.
