# Phone-only Wi-Fi recovery

## Intent

An owner can take an already installed House Jukebox to a new location and
configure its Wi-Fi from a phone, without a keyboard, monitor, or computer. The
Pi tries saved Wi-Fi connections first. If none connects, it broadcasts its own
open Wi-Fi network and serves the existing web app there.

## Scope and constraints

- The web UI manages Wi-Fi network names and passwords, saved Wi-Fi profiles,
  and current Wi-Fi status. The fallback hotspot is open and has no password.
  Ethernet, static IP, DNS, and manually editing the hostname are outside this
  feature.
- The primary target is Raspberry Pi OS Bookworm or newer with NetworkManager.
  Debian deployments are supported when NetworkManager manages the Wi-Fi device;
  installation must report an unsupported network stack rather than silently
  replacing it.
- One Wi-Fi interface is sufficient. It works either as a client or as the
  fallback access point, so a phone connected to the fallback network loses that
  connection while the Pi tries another network.
- The media player remains an unprivileged process. Operating-system network
  changes require a narrowly scoped privileged helper installed with the Pi
  service. Saved Wi-Fi passwords remain in NetworkManager's protected profiles,
  and API responses never reveal them.

## Approaches considered

1. Have the Pi join a preconfigured phone hotspot. This is simple, but requires
   the phone's hotspot to be active and does not give the owner a recovery path
   when its details change.
2. Keep a Pi hotspot active while also joining other Wi-Fi networks. This
   offers uninterrupted access to the Pi, but reliably requires a second Wi-Fi
   adapter and adds hardware and network complexity.
3. **Chosen: use the built-in Wi-Fi as a client, then fall back to a Pi hotspot.**
   This satisfies phone-only recovery with one radio. The handoff needs an
   explicit reconnect and rollback flow because switching modes drops the
   phone's connection.

## Device identity

At initial install or the first upgrade that enables this feature, derive five
lowercase hexadecimal characters from a SHA-256 digest of the Wi-Fi interface's
permanent hardware MAC address. Set and persist the OS hostname as
`jukebox-<five hex characters>`. This one-time migration changes an existing
hostname; subsequent upgrades preserve it. The app shows
`http://jukebox-<id>.local:8080` as its LAN address and documents a numeric
address as a fallback if mDNS is unavailable. The suffix is a short identifier,
not an authentication secret or a guarantee of global uniqueness. Replacing
the Wi-Fi interface changes the derived identifier and requires deliberate
reprovisioning; an ordinary upgrade does not rename the device.

The open hotspot SSID uses the same suffix, for example `Jukebox-a1b2c`.

## Boot and recovery behavior

1. On boot, NetworkManager attempts saved Wi-Fi profiles using its normal
   connection priorities. The recovery service waits a bounded interval for a
   client connection with a usable local IP address. Internet access is not
   required to count as connected.
2. If no saved profile connects, or a client connection later drops and cannot
   reconnect within the interval, the recovery service activates the fallback
   hotspot. It serves DHCP and a fixed local address for the web app.
3. While the fallback hotspot is active, it stays active until an administrator
   explicitly starts a connection attempt or the Pi reboots. This avoids
   interrupting an active phone session to retry networks in the background.
4. The hotspot presents a best-effort captive portal page that points to the
   media center. iOS and Android decide whether to show a sign-in prompt; the
   hostname and fixed local IP address remain documented manual entry paths.
   The portal does not grant network administration access without app login.

## Web UI flow

- Add a Network panel under Admin, usable on a phone both over a normal LAN
  and over the fallback hotspot. Show connection mode, connected SSID, local
  addresses, device hostname, saved networks, and any networks a scan can find.
  Scanning while the same radio hosts the hotspot may vary by hardware; manual
  SSID entry is always available. Support normal WPA personal networks and
  hidden SSIDs; report unsupported enterprise or captive upstream networks
  clearly rather than implying they are configured.
- An administrator may add or update a network password, connect to a saved
  network, and forget a saved network. Password fields are write-only. The UI
  warns before any operation that can disconnect the current phone.
- When connecting from the fallback hotspot, the UI displays the target SSID,
  the derived `jukebox-<id>.local:8080` address, and the fallback SSID. After
  submitting, it tells the owner to join the target network on the phone and
  reopen the web app. If activation fails, the hotspot returns automatically.
  If activation succeeds but the owner cannot confirm access to the app from
  the new network within a bounded period, the attempt rolls back and the
  hotspot returns. A network change never depends on keeping the old HTTP
  request open.
- If the target Wi-Fi blocks client-to-client traffic, the confirmation cannot
  complete and the owner can recover through the fallback hotspot. A separate
  indication distinguishes "joined Wi-Fi" from "reachable from your phone."

## Integration and security

- The existing app binds to all interfaces in the Pi deployment, so the player
  and network panel can use the same web service on the hotspot. Network
  endpoints follow the current administrator authentication and CSRF rules.
- The privileged helper exposes only the fixed operations above, uses
  NetworkManager without shell interpolation, validates SSIDs and passwords,
  enforces timeouts, and logs outcomes without logging credentials. It must not
  accept arbitrary commands or paths from the web process.
- Captive-portal detection runs on the fallback network only and redirects
  HTTP probes to a small landing page. It does not attempt to intercept HTTPS.
  The portal is a convenience; manual access to the known local address is the
  reliable path. The open hotspot and local HTTP traffic are accessible to
  nearby devices; the existing administrator account still guards network
  changes, but this design prioritizes easy local setup over network privacy.
- The install and upgrade scripts add and validate the recovery service and
  preserve existing network profiles, credentials, and media player data.
  Uninstall removes the helper while preserving network profiles unless the
  operator explicitly removes them.

## Verification

Test the state transitions and rollback with a fake NetworkManager boundary.
On a physical Pi, verify boot with a known network, boot with no known network,
wrong password, dropped network, successful phone handoff, inability to reach
the Pi from an isolated LAN, and reboot during an attempted change. Check the
captive prompt on iOS and Android, while treating the manual address as required
even if either OS does not show a prompt.

## Builder choices left open

The exact recovery timeout, hotspot subnet, and privileged-helper transport
can be chosen during implementation. They must preserve the behavior above and
be documented for operators.
