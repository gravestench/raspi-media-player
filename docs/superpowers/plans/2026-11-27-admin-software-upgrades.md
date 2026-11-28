# Admin Software Upgrades Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an administrator inspect stable or edge GitHub releases and install only a newer verified ARM64 bundle from Admin, with restart and rollback reporting.

**Architecture:** A root-owned maintenance daemon exposes fixed operations on a group-restricted Unix socket. It queries the hard-coded `gravestench/raspi-media-player` release source, validates and stages a bundle, backs up SQLite and installed assets, invokes the service manager, then health-checks or rolls back. The web process proxies admin-only requests and the UI reconnects across its restart.

**Tech Stack:** Go 1.24, `net/http`, SQLite, Unix sockets, SysV/service manager shell, GitHub REST API, vanilla JS.

**Spec:** `docs/superpowers/specs/2026-11-27-admin-upgrades-bluetooth-audio-design.md`

## Global Constraints

- Debian 12 / Raspberry Pi OS ARM64 is the supported production target.
- Only stable and rolling edge channels; installation needs an admin click and a provably newer build.
- No arbitrary repository, URL, command, or filesystem path supplied over HTTP.
- Preserve existing config and data; take a consistent SQLite backup before running migrations.
- Existing administrator auth and CSRF protection apply to every mutation.
- One operator deployment bootstraps the new helper on previously installed Pis.

## Review Focus

- GitHub rate limit or network outage: check reports unavailability and leaves the installed player running (Task 2 test).
- A redirected download or malicious tar entry: installer refuses the bundle before stopping playback (Task 3 test).
- Edge release tag moves while downloading: install revalidates the candidate asset identity and digest (Task 3 test).
- New service fails after a migration: rollback restores the database and old assets, with durable failure status (Task 3 test).
- Browser connection drops during restart: status reload shows success or rollback, without starting a second attempt (Task 5 test).

---

## File map

- `scripts/build-release.sh`, `scripts/deploy-pi.sh`, `scripts/test-release-bundle.sh`: complete and verify release archive contents.
- `internal/maintenance/release.go`, `release_test.go`: GitHub metadata, strict version/commit ordering, asset and checksum selection.
- `internal/maintenance/updater.go`, `updater_test.go`: bounded download, archive inspection, staging, backup, install, health check, rollback, durable status.
- `internal/maintenance/server.go`, `client.go`, `server_test.go`: fixed Unix-socket protocol and access; client used by the web app.
- `cmd/raspi-media-player-maintd/main.go`: root daemon entry point.
- `scripts/service-manager.sh`, `scripts/build-pi.sh`, `scripts/install-dependencies.sh`, `deploy/raspi-media-player-maintd.service`: install/upgrade/uninstall the helper.
- `internal/app/updates.go`, `updates_test.go`, `internal/app/app.go`, `cmd/raspi-media-player/main.go`: admin API and dependency injection.
- `internal/app/web/index.html`, `app.js`, `style.css`: update panel and reconnecting progress UI.
- `docs/administration.md`, `docs/releases.md`, `docs/operations.md`: operator behavior and bootstrap requirement.

### Task 1: Release bundle is installable

**Files:** Modify `scripts/build-release.sh`; create `scripts/test-release-bundle.sh`; modify `.github/workflows/release.yml`, `.github/workflows/edge.yml`.

**Interfaces:** Produces `raspi-media-player_VERSION_linux_arm64.tar.gz` with every currently required asset from `service-manager.sh preflight_assets`. `scripts/test-release-bundle.sh ARCHIVE` exits nonzero when any required path is absent; Task 5 extends it for the maintenance helper.

- [ ] **Step 1: Write failing bundle test.** Assert that an extracted archive contains the network binary, network unit, preflight and identity scripts, in addition to all existing assets.
- [ ] **Step 2: Run test against a built archive.** Expected: FAIL because network assets are missing today.
- [ ] **Step 3: Update release build and both workflows.** Copy the missing network assets, build both existing service binaries, and run the bundle test before publishing either channel.
- [ ] **Step 4: Run `scripts/test-release-bundle.sh` on a fresh local build.** Expected: PASS; `tar -tzf` shows the required paths.
- [ ] **Step 5: Commit the complete bundle change.**

### Task 2: Release discovery and ordering

**Files:** Create `internal/maintenance/release.go`, `internal/maintenance/release_test.go`.

**Interfaces:** Produce `type InstalledBuild struct { Version, Commit string }`, `type Candidate struct { Channel, Version, Commit, Tag, URL, ArchiveName, ChecksumURL string; PublishedAt time.Time; Newer bool; Reason string }`; `type ReleaseSource struct { Client *http.Client; APIBase string }`; `func (s *ReleaseSource) Check(ctx context.Context, channel string, installed InstalledBuild) (Candidate, error)`. Keep the production API base and repo fixed in the caller; tests inject an `httptest` server. A candidate is installable only when SemVer/commit ancestry proves it newer; across channels require ancestry.

- [ ] **Step 1: Write failing table tests.** Cover stable `v1.2.3` ordering, equal and older versions, edge commit ancestry, cross-channel ancestry, invalid release/tag/assets, and GitHub 403/timeout returning an error without a candidate.
- [ ] **Step 2: Run `go test ./internal/maintenance -run TestRelease`.** Expected: FAIL because the package/functions do not exist.
- [ ] **Step 3: Implement `ReleaseSource.Check`.** Call `/releases/latest` or `/releases/tags/edge`, resolve the release tag to a commit, use `/compare/{installed}...{candidate}` where needed, and select the exact ARM64 archive and `checksums.txt` from the same release response. Bound metadata body size.
- [ ] **Step 4: Run release tests.** Expected: PASS.
- [ ] **Step 5: Commit release discovery.**

### Task 3: Verified transaction and rollback

**Files:** Create `internal/maintenance/updater.go`, `internal/maintenance/updater_test.go`.

**Interfaces:** `type UpdateStatus struct { Phase, Channel, FromVersion, ToVersion, Error string; StartedAt, FinishedAt time.Time }`; `type Updater struct { Source *ReleaseSource; Runner CommandRunner; Paths Paths; HTTP *http.Client }`; `func (u *Updater) Install(ctx context.Context, candidate Candidate) error`; `func (u *Updater) Status() UpdateStatus`. `CommandRunner` executes fixed commands and has a fake in tests. Status is written atomically under `/var/lib/raspi-media-player-maintd/`.

- [ ] **Step 1: Write failing transaction tests.** Assert checksum mismatch, oversized download, traversal/symlink archive entry, redirect outside approved GitHub asset hosts, moved edge release, and concurrent install all fail before service stop; assert successful health check records the new version; assert failed health after a migration restores SQLite backup and old assets and records rollback.
- [ ] **Step 2: Run `go test ./internal/maintenance -run TestUpdater`.** Expected: FAIL.
- [ ] **Step 3: Implement download/stage/backup/install/health/rollback.** Use `archive/tar`, `compress/gzip`, SHA-256, `sqlite3 .backup`, atomic status writes, fixed service-manager command arguments, and a private staging directory. Determine installed DB path from trusted operator config, not request data. Validate the candidate again before download.
- [ ] **Step 4: Run updater tests.** Expected: PASS, including fail-before-stop cases and database rollback.
- [ ] **Step 5: Commit transaction code.**

### Task 4: Local helper and Admin API

**Files:** Create `internal/maintenance/server.go`, `client.go`, `server_test.go`, `cmd/raspi-media-player-maintd/main.go`, `internal/app/updates.go`, `updates_test.go`; modify `internal/app/app.go`, `cmd/raspi-media-player/main.go`.

**Interfaces:** Helper protocol: `GET /update/status`, `POST /update/check {channel}`, `POST /update/install {channel, version, commit}`. Web protocol: `GET /api/v1/admin/update`, `POST /api/v1/admin/update/check`, `POST /api/v1/admin/update/install`. `maintenance.Client` provides `Status`, `Check`, `Install` methods; `app.Options` adds `Maintenance maintenance.Service`. Helper install starts asynchronously and returns `202` before the web process restarts.

- [ ] **Step 1: Write failing HTTP tests.** Assert missing admin gets 401/403, mutation without CSRF fails, valid check returns candidate, install with stale candidate fails, duplicate install conflicts, and helper failure becomes a bounded service-unavailable response.
- [ ] **Step 2: Run `go test ./internal/maintenance ./internal/app -run 'Test(Update|Maintenance)'`.** Expected: FAIL.
- [ ] **Step 3: Implement fixed helper routes and web bridge.** Reuse the network helper's Unix-socket transport pattern, validate channel and identity again in the helper, and log results without arbitrary URL/path data.
- [ ] **Step 4: Run the focused tests.** Expected: PASS.
- [ ] **Step 5: Commit helper and API.**

### Task 5: Pi installation and Admin update panel

**Files:** Modify `scripts/service-manager.sh`, `scripts/build-pi.sh`, `scripts/deploy-pi.sh`, `scripts/build-release.sh`, `scripts/test-release-bundle.sh`, `scripts/install-dependencies.sh`, `internal/app/web/index.html`, `app.js`, `style.css`, `docs/administration.md`, `docs/releases.md`, `docs/operations.md`; create `deploy/raspi-media-player-maintd.service`; create/update browser smoke checklist.

**Interfaces:** The helper socket is group-readable only by the player service user; the helper is installed and enabled by service manager. The Admin panel displays current/candidate versions, channel selector, check button, release link, and an Upgrade button only for a newer candidate.

- [ ] **Step 1: Write failing shell/UI smoke checks.** Assert release bundle and service-manager install/upgrade assets include helper and its service; simulate a dropped fetch during restart and assert UI re-reads status without sending another install request.
- [ ] **Step 2: Run the focused checks.** Expected: FAIL.
- [ ] **Step 3: Implement install wiring, panel, and docs.** Use `confirm()` before installation, disable duplicate submissions, poll status after a `202`, and recover after web restart. Explain one-time bootstrap deployment and checksum/rollback behavior.
- [ ] **Step 4: Run `go test ./...`, `scripts/test-release-bundle.sh` on a fresh archive, and the browser smoke check.** Expected: PASS.
- [ ] **Step 5: Commit the install and UI change.**
