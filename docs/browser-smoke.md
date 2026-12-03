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
8. Open `/wifi-setup.html` on a 390px phone viewport. Confirm it shows only an
   administrator sign-in when logged out, refuses a non-admin account, does not
   offer account creation, and shows only network setup after admin sign-in.
   Confirm the captive HTTP redirect lands on this page.
9. In Admin on a 390px phone viewport, inspect Wi-Fi status, saved networks,
   manual network name/password entry, and the nearby-network scan. Confirm the
   panel stays usable if a scan is unavailable while the Pi hotspot is active.
10. On the dedicated page, save a test Wi-Fi network and choose Connect.
   Confirm the handoff explains which network to join, shows
   `jukebox-<id>.local:8080/wifi-setup.html`, and gives the fixed hotspot
   fallback address. Rejoin the target Wi-Fi, reopen the page, and confirm
   the connection within two minutes.
11. Repeat with a wrong password and with no confirmation. Verify the open
    `Jukebox-<id>` hotspot returns and the web UI remains reachable at
    `http://10.42.0.1:8080/wifi-setup.html` without a Wi-Fi password.

The desktop, 390px phone, multi-client, anonymous, and account paths were
manually exercised during Milestone 5. The deployed desktop page, live SSE
state, queue, library, and anonymous presentation were rechecked for v0.1.0.
API regressions automate the underlying flows on every test run.
