# Dedicated Wi-Fi Portal Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Open a focused administrator Wi-Fi setup page from the Pi's fallback hotspot captive prompt.

**Architecture:** Serve a standalone static page from the existing Go app. Reuse its administrator session and network API, leaving the ordinary Admin page in place.

**Tech Stack:** Go HTTP server and tests, existing vanilla JavaScript/CSS UI.

**Spec:** `docs/superpowers/specs/2026-12-03-dedicated-wifi-portal-design.md`

## Global Constraints

- Keep the open `Jukebox-<id>` hotspot and `10.42.0.1:8080` address.
- Keep network writes behind existing administrator authorization and CSRF checks.
- Do not replace saved Wi-Fi profiles or current credentials during deployment.

## Review Focus

- Captive prompt must land directly on the dedicated page, not the player.
- Anonymous and non-admin sessions must not expose network controls.
- Handoff must direct a phone back to the dedicated page for confirmation.
- Manual SSID entry must work when hotspot scanning is unavailable.
- Unknown usernames must not trigger account creation from the setup page.

---

### Task 1: Redirect captive HTTP to setup page

**Files:** `internal/network/portal.go`, `internal/network/portal_test.go`.

- [ ] Change the existing redirect test to expect `/wifi-setup.html`; verify it fails.
- [ ] Update `PortalHandler()` to redirect there; verify the test passes.

### Task 2: Standalone administrator Wi-Fi flow

**Files:** `internal/app/web/wifi-setup.html`, `wifi-setup.js`, `wifi-setup.css`, `internal/app/app_test.go`, `docs/browser-smoke.md`.

- [ ] Add a failing static route test for the dedicated page and its script.
- [ ] Build the mobile page with inline admin sign-in, network status, saved and nearby networks, SSID/password save-and-connect, and handoff confirmation.
- [ ] Verify the dedicated route, login authorization, existing Admin controls, and JavaScript syntax. Update the browser smoke checklist.

### Task 3: Verify, deploy, and push

- [ ] Run `go test ./...`, shell checks, `node --check`, and an ARM64 build.
- [ ] Inspect the dedicated page at phone width and correct concrete issues.
- [ ] Deploy to the same Pi with a backup; verify both services, original IP, and credentials remain intact.
- [ ] Commit and push `codex/dedicated-wifi-portal` to GitHub.
