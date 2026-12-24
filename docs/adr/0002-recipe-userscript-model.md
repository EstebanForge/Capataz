# 0002: Recipe and userscript model

- Status: Accepted
- Date: 2026-12-23

## Context

Ferdium recipes are JS modules coupled to Electron preload, `ipcRenderer`, and Node. Capataz has no Node in the page. The reference use case is `ferdium-asana-harvest`, which injects a Harvest button into Asana, renders a Shadow DOM modal, and calls Harvest API v2 through Node `https` to bypass CSP and CORS.

## Decision

A recipe is a directory with a manifest, userscripts, and CSS.

- The manifest declares `id`, `name`, `version`, `url`, `user_agent`, `preload`, `css`, `hosts`, and `secrets`.
- Each service instance gets one named MyGo session and one embedded webview with `PageOptions{Session, PreloadScript, UserAgent, ContentRules}`.
- Userscripts get a `capataz` bridge from the preload wrapper:
  - `capataz.http`: Go performs the request, enforces the manifest host allowlist, and injects secrets.
  - `capataz.secrets`: stored by Go, not in a recipe config file.
  - `capataz.notify`, `capataz.badge`: native notifications and badges.
  - `capataz.storage`: small per-recipe key-value state.
- The bridge is passed in a closure. It is not attached to `window`, because the service page is untrusted and shares the JS world.
- The closure also holds a capability token of the mod, which every bridge call carries and Go checks. The service page shares the JS world with the preload script, so the token and the preload locks are best-effort hardening only. Go enforces the real boundary: manifest capabilities, host allowlists and limits. See [ADR 0004](0004-mod-threat-model.md).

## Consequences

- Secrets never enter page JS. Harvest tokens stay in Go storage.
- CSP and CORS do not affect recipe HTTP calls.
- Recipes from Ferdium need a port, not a copy. The port is small for the current six services.
- A recipe that needs a capability not in the bridge needs a new bridge method and an allowlist entry.
