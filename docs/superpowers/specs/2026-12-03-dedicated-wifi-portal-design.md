# Dedicated Wi-Fi Setup Page

## Intent

When a phone joins the Pi's open fallback hotspot, its captive prompt should
open an uncluttered page for an administrator to connect the Pi to Wi-Fi. The
same Wi-Fi controls remain in the ordinary Admin page.

## Approach

A separate static `/wifi-setup.html` page, served by the existing app, uses the
existing session and protected `/api/v1/admin/network` endpoints. The captive
HTTP redirect points to this page. A hash route inside the player was considered,
but it would still load the music interface and its navigation. A separate app
service was considered, but it would duplicate authentication and network API
behavior. The static page gives the phone a focused flow without another backend.

## Behavior

- On an installed Pi, an anonymous or non-admin visitor sees only an inline
  administrator sign-in form. Unknown accounts cannot be created from this page.
- An administrator sees the current Wi-Fi state, nearby and saved networks, a
  network name and password form, and any pending handoff confirmation. The
  password field is blank after submission and stored passwords are never shown.
- Save and connect explains that the phone must join the target Wi-Fi, then
  reopen `http://jukebox-<id>.local:8080/wifi-setup.html` to confirm within two
  minutes. If the hotspot returns, use `http://10.42.0.1:8080/wifi-setup.html`.
- A new Pi without an administrator points to the existing first-run wizard.
- The page has no player, library, general settings, or account creation UI.
  Admin API authorization and CSRF checks remain the authority for changes.

## Verification

Test the captive redirect and static page route, run the Go and JavaScript
checks, and inspect the page at phone width. Deployment should preserve the
Pi's current Wi-Fi profile, IP address, and administrator credentials.
