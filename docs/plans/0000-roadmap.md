# 0000: Project roadmap

- Status: Active
- Date: 2026-12-23

## What Capataz is

A desktop container for web services, built with MyGo. Native shell, embedded system webviews, one isolated session per service, and a recipe model for userscripts and CSS. The first services are Gmail, WhatsApp, a second Gmail account, Slack, Asana + Harvest, and Harvest.

Decisions live in [ADR 0001](../adr/0001-framework-mygo.md) and [ADR 0002](../adr/0002-recipe-userscript-model.md).

## Current state

- Phase 0 is done.
- Phase 1 is active. The repo has docs only, no code yet.
- Spike details and the pass gate are in [0001-mvp-spike](0001-mvp-spike.md).

## Phases

| Phase | State | Gate |
|---|---|---|
| 0. Foundations | Done | Docs structure and ADRs accepted |
| 1. MVP spike | Active | Six services log in and persist on macOS, Windows, and Linux; Asana + Harvest runs on the bridge |
| 2. Core shell | Pending | Add, edit, remove, and switch services; state survives switch and restart |
| 3. Recipe system | Pending | All six services run from recipes; the Harvest recipe needs no Ferdium code |
| 4. Service behavior | Pending | Daily driver for one week on one OS, then the other two |
| 5. Packaging and release | Pending | Install and signed update on a clean machine per OS |
| 6. Hardening | Pending | No open security, data-loss, or crash issues |

### Phase 2: Core shell

- Service model and config store.
- Sidebar, service add/edit/remove, quick switch.
- Tray, menus, global shortcuts, single instance, deep links.
- Window state and start at login.

### Phase 3: Recipe system

- Manifest schema and loader.
- Preload bridge: `http`, `secrets`, `storage`, `notify`, `badge`.
- Host allowlist and secret injection in Go.
- Content rules, CSS, user agent.
- Dev recipe install and reload.

### Phase 4: Service behavior

- Unread badges and notifications per service.
- Permissions: camera, microphone, notifications.
- Hibernation and restore.
- Per-service proxy.
- Downloads, auth handlers, user agent overrides.

### Phase 5: Packaging and release

- Builds and installers for macOS, Windows, Linux.
- Signed auto-updates.
- CI build on tag.

### Phase 6: Hardening

- Bridge isolation review and untrusted page tests.
- Crash recovery and session corruption handling.
- Memory checks, accessibility, end-to-end tests.

## Open questions

- Recipe distribution: local directory only at first, registry repo later?
- Recipe API versioning.
- Built-in service presets or recipes only.
- Update channel and signing keys.
- Final product name; Capataz is a codename.
