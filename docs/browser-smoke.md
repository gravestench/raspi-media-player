# Browser smoke checklist

Run this checklist against the deployed Pi after a release upgrade:

1. Open the root page at desktop width and confirm connection, now-playing,
   station shelf, queue, optional login, and history regions render.
2. Repeat at a 390px phone viewport; confirm controls remain reachable without
   horizontal scrolling and touch targets do not overlap.
3. In open mode, add and remove a harmless direct test stream anonymously.
4. Enter an unknown username, confirm the create-account transition, cancel,
   and verify anonymous operation remains available.
5. In a disposable account, complete password confirmation, log in immediately,
   favorite KFJC, create a personal station/playlist, reload, and verify they
   persist.
6. Open a second browser and verify queue/playback changes arrive through SSE.
7. Disconnect/reconnect the client and confirm its revision reconciles without
   duplicating queue items. Check the browser console for errors.
8. In Admin on a 390px phone viewport, inspect Wi-Fi status, saved networks,
   manual network name/password entry, and the nearby-network scan. Confirm the
   panel stays usable if a scan is unavailable while the Pi hotspot is active.
9. Save a test Wi-Fi network and choose Connect. Confirm the handoff explains
   which network to join, shows `jukebox-<id>.local:8080`, and gives the fixed
   hotspot fallback address. Rejoin the target Wi-Fi, reopen Admin, and confirm
   the connection within two minutes.
10. Repeat with a wrong password and with no confirmation. Verify the open
    `Jukebox-<id>` hotspot returns and the web UI remains reachable at
    `http://10.42.0.1:8080` without a Wi-Fi password.
11. In Admin at 390px width, inspect Software update on Stable and Edge. Confirm
    a non-newer build has no Upgrade button; for a newer build, read the release
    link and confirm Upgrade requires a click. After an authorized test release,
    verify progress survives the app restart and Admin shows the installed build.
12. In Admin at 390px width, inspect Audio output with a long speaker name.
    Confirm there is no horizontal overflow, the active output and local
    fallback are visible, and any markup in a speaker name renders as text.
13. Put a speaker in pairing mode, scan, pair, and select it. Confirm an
    input-only device is not offered. If pairing requires a PIN, confirm the
    error gives pairing-mode guidance and leaves the output unchanged.
14. Disconnect the selected speaker. Confirm local playback takes over, the
    UI reports the fallback, retries are spaced apart, and playback returns to
    the speaker after reconnection. Repeat with BlueALSA stopped and with no
    adapter; local output must remain selectable.

The desktop, 390px phone, multi-client, anonymous, and account paths were
manually exercised during Milestone 5. The deployed desktop page, live SSE
state, queue, library, and anonymous presentation were rechecked for v0.1.0.
API regressions automate the underlying flows on every test run.
The new Admin audio layout, inert speaker-name markup, and failed-pairing
message were checked in a local 390px browser fixture. Pi-specific Bluetooth
pairing, live audio switching, and release installation require a deployed Pi.
