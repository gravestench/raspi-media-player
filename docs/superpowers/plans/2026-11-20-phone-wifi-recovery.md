# Phone-only Wi-Fi Recovery Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make an installed Pi try saved Wi-Fi first and open its own passwordless Wi-Fi network when none connects, with phone-based Wi-Fi configuration in House Jukebox.

**Architecture:** A root-owned network daemon manages NetworkManager, fallback DHCP/DNS, and a captive HTTP landing page. The unprivileged player calls it through a restricted Unix socket, and its existing Admin area presents Wi-Fi controls. One Wi-Fi radio switches between client and access point modes, with a timed handoff and recovery path.

**Tech Stack:** Go 1.24+, NetworkManager `nmcli`, `dnsmasq-base`, systemd, existing Go HTTP/UI code.

**Spec:** `docs/superpowers/specs/2026-11-20-phone-wifi-recovery-design.md`

## Global Constraints

- Raspberry Pi OS Bookworm or newer with NetworkManager is the primary target; Debian needs NetworkManager managing the Wi-Fi interface.
- Hotspot SSID: `Jukebox-<id>`; OS hostname: `jukebox-<id>`; `<id>` is five lowercase hex characters from SHA-256 of the permanent Wi-Fi MAC.
- The fallback hotspot is open, with no password. Network changes still require the existing administrator login and CSRF protection.
- The Pi deployment binds the web app to all interfaces at port 8080. Keep the player unprivileged and keep saved Wi-Fi credentials in NetworkManager profiles.
- Switching the one Wi-Fi radio disconnects hotspot clients. The UI must explain how to reconnect and changes must recover from failed or unconfirmed handoffs.
- Captive portal opening is best effort; `http://10.42.0.1:8080` must always be a manual fallback.

## Review Focus

- Wrong WPA password: connection attempt fails, hotspot returns, and the password is absent from logs and API reads. Cover in Tasks 2 and 3.
- Reachable Wi-Fi with client isolation: unconfirmed handoff returns to hotspot and disables autoconnect for that profile. Cover in Task 2.
- No NetworkManager or no permanent MAC: install reports a clear unsupported state without disturbing the current connection. Cover in Tasks 1 and 5.
- SSIDs containing colons, spaces, or Unicode: API and `nmcli` handling preserve them exactly. Cover in Tasks 2 and 3.
- Daemon restart during handoff: persisted pending state restores the hotspot. Cover in Task 2.

---

### Task 1: Deterministic Device Identity

**Files:** Create `internal/network/identity.go`, `internal/network/identity_test.go`; create `cmd/raspi-media-player-networkd/main.go`.

**Interfaces:** `network.DeviceID(permanentMAC string) (string, error)` validates and hashes the address; `network.Hostname(id string) string` and `network.HotspotSSID(id string) string` format the names. The daemon's `identity` subcommand prints the derived hostname and SSID for installation.

- [ ] Write failing table tests for valid permanent MAC, malformed MAC, stable five-character output, and distinct known addresses.
- [ ] Run `go test ./internal/network` and verify the new tests fail for missing behavior.
- [ ] Implement the identity functions and `identity` subcommand, using `nmcli` to read the configured Wi-Fi interface's permanent MAC.
- [ ] Run `go test ./internal/network` and verify the tests pass.
- [ ] Commit identity code.

### Task 2: NetworkManager Control and Recovery State Machine

**Files:** Create `internal/network/manager.go`, `internal/network/nmcli.go`, `internal/network/recovery.go`, `internal/network/portal.go` and focused `_test.go` files; extend `cmd/raspi-media-player-networkd/main.go`.

**Interfaces:** `network.Manager` exposes `Status`, `Scan`, `Save`, `Forget`, `Connect`, and `Confirm` methods; `network.Recovery` owns `Run(ctx)` and the pending handoff state. The daemon exposes these operations over `/run/raspi-media-player-network.sock` with fixed JSON request and response shapes. The fallback AP uses `10.42.0.1/24`, and the portal listens at `10.42.0.1:80` only while it is active.

- [ ] Write failing tests for command argument construction and parsing, including SSIDs with punctuation and Unicode; run `go test ./internal/network` and check the expected failure.
- [ ] Implement NetworkManager status, scan, saved-profile, connect, and forget operations with bounded commands and password redaction; rerun the tests.
- [ ] Write failing state tests for boot with/without a saved connection, lost connection, failed activation, unconfirmed successful activation, confirmation, and daemon restart mid-handoff; run and check the expected failures.
- [ ] Implement the recovery loop and persisted pending state; use a timeout for reconnecting before AP activation and a separate confirmation timeout for handoff; rerun the tests.
- [ ] Write failing portal tests for HTTP redirect to the app and local-only binding; run and check failures.
- [ ] Implement the open AP profile, `dnsmasq` DHCP/DNS interception for captive HTTP checks, and portal server; rerun tests.
- [ ] Run `go test ./internal/network` and commit the daemon/network package.

### Task 3: Admin API and Unprivileged Daemon Client

**Files:** Create `internal/app/network.go`, `internal/app/network_test.go`; modify `internal/app/app.go`, `cmd/raspi-media-player/main.go`.

**Interfaces:** `app.NetworkService` abstracts the daemon client. Add admin routes for status, scan, save, forget, connect, and confirm. Use the existing `requireAdmin` and CSRF middleware; return status and saved SSIDs without any stored passwords.

- [ ] Write failing handler tests for unauthenticated and non-admin rejection, CSRF rejection, valid status/scan, password validation, escaped SSIDs, and redacted responses; run `go test ./internal/app` and check failures.
- [ ] Implement a Unix-socket client with bounded request timeouts and handlers; return clear unavailable errors on non-Pi development hosts; rerun the tests.
- [ ] Run `go test ./internal/app` and commit API changes.

### Task 4: Phone Network Panel

**Files:** Modify `internal/app/web/index.html`, `internal/app/web/app.js`, `internal/app/web/style.css`; update `docs/browser-smoke.md`.

**Interfaces:** Admin shows current mode, SSID, hostname, addresses, saved networks, scan results, manual SSID/password entry, and connect/forget actions. Connect shows `Jukebox-<id>`, `jukebox-<id>.local:8080`, and `10.42.0.1:8080` with the required phone reconnection and confirmation steps.

- [ ] Add a browser-level smoke check that demonstrates an admin can save a Wi-Fi profile and sees handoff instructions, and a non-admin sees no network controls; run it to see the missing UI fail.
- [ ] Implement the panel and mobile layout, including manual SSID entry if scanning is unavailable.
- [ ] Run the browser smoke check and commit UI changes.

### Task 5: Pi Installation and Operator Documentation

**Files:** Modify `scripts/build-pi.sh`, `scripts/deploy-pi.sh`, `scripts/install-dependencies.sh`, `scripts/service-manager.sh`, `docs/installation.md`, `docs/operations.md`, `docs/troubleshooting.md`, `README.md`; create `deploy/raspi-media-player-networkd.service`.

**Interfaces:** Deployment builds and installs the daemon, validates NetworkManager and the permanent Wi-Fi MAC, performs a one-time hostname migration, installs a dedicated systemd service and restricted socket permissions, and preserves profiles on upgrade/uninstall.

- [ ] Add shell checks for missing NetworkManager/MAC, one-time hostname migration, asset installation, and uninstall preservation; run them and verify they fail against the old scripts.
- [ ] Implement deployment and dependency updates, including `dnsmasq-base` and mDNS availability; rerun the shell checks.
- [ ] Document the open hotspot, local address, captive prompt limits, phone handoff, one-time hostname migration, and recovery steps.
- [ ] Run `go test ./...`, existing shell tests, `shellcheck` where available, and `git diff --check`; commit deployment and docs.

### Task 6: Integration Verification and Push

**Files:** No new production files unless verification exposes a concrete defect.

- [ ] Build both ARM64 binaries and inspect the deployment bundle.
- [ ] Run the repository's relevant test suite and browser smoke check; address any failures with a failing regression test first.
- [ ] If the Pi is reachable, perform a guarded hardware smoke test without disrupting its current network; report any hardware-only checks that cannot be run here.
- [ ] Review the branch diff and push `codex/phone-wifi-recovery` to `origin`.
