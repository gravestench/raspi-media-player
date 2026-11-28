# Admin Audio Output Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let admins pair a Bluetooth speaker, choose any supported local or Bluetooth output, and keep playback on the preferred speaker with local fallback.

**Architecture:** The maintenance helper installed by the software-upgrade plan provides fixed BlueZ operations. The app gets local audio choices from `mpv`, saves a preferred output and local fallback in SQLite, and changes `mpv` through IPC. A small reconciler reconnects the preferred Bluetooth speaker and switches between it and local fallback as device state changes.

**Tech Stack:** Go 1.24, BlueZ `bluetoothctl`, BlueALSA, `mpv` IPC, SQLite, Unix-socket helper, vanilla JS.

**Spec:** `docs/superpowers/specs/2026-11-27-admin-upgrades-bluetooth-audio-design.md`

## Global Constraints

- Debian 12 / Raspberry Pi OS ARM64 is the supported production target; local ALSA controls still work with no Bluetooth adapter.
- Pairing and system Bluetooth operations use only validated device addresses and fixed helper commands.
- The default setup path uses BlueALSA; existing custom `mpv`/PipeWire device values remain possible.
- Device selection applies to running `mpv` and persists across restart.
- Retry a disconnected preferred Bluetooth speaker, fall back to local audio, and return automatically after reconnection.
- Existing administrator auth and CSRF protection apply to every mutation.

## Review Focus

- Nearby phone or input-only device: it must not be offered as an audio output (Task 1 test).
- Bluetooth name contains markup or control characters: UI renders text only (Task 4 smoke test).
- Pairing requires a PIN or confirmation: operation fails clearly without hanging or changing output (Task 1 test).
- Adapter absent or BlueALSA stopped: local output remains selectable and status names the unavailable dependency (Task 3 test).
- Repeated disconnect/reconnect: backoff prevents rapid output thrashing and playback eventually returns to the preferred speaker (Task 2 test).

---

## File map

- `internal/maintenance/bluetooth.go`, `bluetooth_test.go`, `server.go`, `client.go`: validated BlueZ adapter operations exposed on the existing helper socket.
- `internal/player/mpv.go`, `mpv_test.go`, `player.go`: list outputs and change the running audio device through IPC.
- `internal/audio/manager.go`, `manager_test.go`: persistent preference/fallback and reconnection state machine.
- `internal/app/audio.go`, `audio_test.go`, `app.go`, `cmd/raspi-media-player/main.go`: admin endpoints and runtime wiring.
- `scripts/install-dependencies.sh`, `scripts/service-manager.sh`, `scripts/build-release.sh`: BlueZ/BlueALSA installation and verification.
- `internal/app/web/index.html`, `app.js`, `style.css`: responsive audio panel.
- `docs/playback.md`, `docs/administration.md`, `docs/installation.md`: setup and recovery instructions.

### Task 1: BlueZ speaker operations

**Files:** Create `internal/maintenance/bluetooth.go`, `bluetooth_test.go`; modify `internal/maintenance/server.go`, `client.go`.

**Interfaces:** `type BluetoothDevice struct { Address, Name string; Paired, Trusted, Connected, Audio bool }`; `type BluetoothManager struct { Runner BluetoothRunner }`; methods `Status(ctx)`, `Scan(ctx)`, `Pair(ctx,address)`, `Connect(ctx,address)`, `Disconnect(ctx,address)`, `Forget(ctx,address)`. Helper routes mirror those fixed operations under `/bluetooth/*`. Only uppercase colon-delimited MAC addresses are accepted; scanning and pairing have explicit timeouts.

- [ ] **Step 1: Write failing manager/helper tests.** Assert malformed address never reaches runner; paired audio speaker appears; input-only/unknown profiles are not selectable; unattended pair runs agent, pair, trust, connect; PIN-required pairing times out with a clear error; forget removes only the requested device.
- [ ] **Step 2: Run `go test ./internal/maintenance -run TestBluetooth`.** Expected: FAIL.
- [ ] **Step 3: Implement BlueZ command boundary and fixed helper routes.** Use argument-safe `bluetoothctl` invocation, parse output in one isolated file, and never log device secrets or execute shell text.
- [ ] **Step 4: Run Bluetooth tests.** Expected: PASS.
- [ ] **Step 5: Commit Bluetooth helper operations.**

### Task 2: Runtime output switching and fallback

**Files:** Modify `internal/player/mpv.go`, `player.go`; create `internal/player/mpv_test.go`, `internal/audio/manager.go`, `manager_test.go`.

**Interfaces:** `player.AudioDevice { Name, Description string }`; `player.OutputController` adds `AudioDevices(ctx) ([]AudioDevice,error)` and `SetAudioDevice(ctx,name) error`; `audio.Manager` has `Status(ctx)`, `Select(ctx,name)`, `SetLocalFallback(ctx,name)`, and `Run(ctx)` methods. Reuse the existing `audio_device` setting as the preferred output and add `local_fallback_audio_device` in application settings. Device names are chosen from discovered outputs or a validated paired BlueALSA address.

- [ ] **Step 1: Write failing player tests.** Assert IPC `audio-device-list` is decoded, `set_property audio-device` changes output, and explicit non-ALSA device does not force `--ao=alsa` at startup.
- [ ] **Step 2: Run `go test ./internal/player -run TestMPVAudio`.** Expected: FAIL.
- [ ] **Step 3: Implement output controller methods.** Reuse `send` with a data-returning variant, keep existing mpv timeouts, and preserve fake player behavior.
- [ ] **Step 4: Write failing audio manager tests.** Assert selection persists; disconnect retries then uses local fallback; later stable reconnect restores preferred speaker; repeated flaps obey backoff; no adapter still lists local devices.
- [ ] **Step 5: Run `go test ./internal/audio -run TestManager`.** Expected: FAIL.
- [ ] **Step 6: Implement manager and reconciler.** Keep preferred and active devices separate, and use a bounded clock/runner interface for deterministic tests.
- [ ] **Step 7: Run player and manager tests.** Expected: PASS.
- [ ] **Step 8: Commit runtime audio management.**

### Task 3: Admin audio API and Pi packages

**Files:** Create `internal/app/audio.go`, `audio_test.go`; modify `internal/app/app.go`, `cmd/raspi-media-player/main.go`, `scripts/install-dependencies.sh`, `scripts/service-manager.sh`, `scripts/build-release.sh`.

**Interfaces:** Web routes: `GET /api/v1/admin/audio`, `GET /api/v1/admin/audio/scan`, `POST /api/v1/admin/audio/pair`, `POST /api/v1/admin/audio/connect`, `POST /api/v1/admin/audio/disconnect`, `DELETE /api/v1/admin/audio/device`, `PUT /api/v1/admin/audio/output`, `PUT /api/v1/admin/audio/fallback`. `app.Options` adds `Audio audio.Service`; failures return bounded error messages and do not expose command output.

- [ ] **Step 1: Write failing API and install tests.** Assert non-admin and missing-CSRF rejection, selection of unknown/unpaired device fails, helper unavailable leaves local choices, and dependency check detects missing `bluetoothctl` or BlueALSA.
- [ ] **Step 2: Run `go test ./internal/app -run TestAdminAudio` and package checks.** Expected: FAIL.
- [ ] **Step 3: Implement API and runtime wiring.** Add BlueZ and BlueALSA packages to idempotent install/check, start/enable their services, and keep no-adapter installs viable for local audio.
- [ ] **Step 4: Run focused tests and `scripts/install-dependencies.sh --check` on a configured Pi.** Expected: tests PASS; the Pi check reports complete packages or a named missing package.
- [ ] **Step 5: Commit API and installation.**

### Task 4: Admin audio panel and documentation

**Files:** Modify `internal/app/web/index.html`, `app.js`, `style.css`, `docs/playback.md`, `docs/administration.md`, `docs/installation.md`, `docs/configuration.md`.

**Interfaces:** Audio panel shows preferred/active/fallback outputs, local output selector, Bluetooth scan/device rows, pairing and connection actions, and pairing-mode/restart interruption guidance. It uses text nodes for untrusted device names and refreshes after each action.

- [ ] **Step 1: Write failing UI smoke check.** At phone width, verify audio panel fits, device name markup is inert, connected speaker can be selected, fallback state is shown, and failed pairing presents actionable text.
- [ ] **Step 2: Run UI smoke check.** Expected: FAIL.
- [ ] **Step 3: Implement panel and docs.** Preserve current Admin visual language, disable buttons while pending, and surface the actual active output alongside preference.
- [ ] **Step 4: Run `go test ./...`, `make check`, and browser smoke on phone width.** Expected: PASS; document any physical Pi checks not runnable locally.
- [ ] **Step 5: Commit UI and docs.**
