# Mods (extensions / mods)

Capataz supports per-service mods (userscripts and CSS) loaded from the user config directory with a Go bridge. See [ADR 0004](adr/0004-mod-threat-model.md) for the threat model.

## Directory layout

Place a mod directory named after the service ID under:

- Linux: `~/.config/Capataz/mods/<service-id>/`
- macOS: `~/Library/Application Support/Capataz/mods/<service-id>/`
- Windows: `%AppData%\Capataz\mods\<service-id>\`

For example, an Asana mod lives at `mods/asana-harvest/` (the internal ID for the Asana tab).

## `manifest.json`

```json
{
  "id": "asana-harvest",
  "name": "Asana Harvest Timer",
  "version": "0.1.0",
  "preload": ["main.js"],
  "css": ["style.css"],
  "capabilities": ["http", "secrets", "storage", "badge", "notify"],
  "hosts": ["api.harvestapp.com"],
  "host_methods": {
    "api.harvestapp.com": ["GET", "POST", "PATCH"]
  },
  "host_paths": {
    "api.harvestapp.com": ["/v2/"]
  },
  "popup_hosts": ["*.harvestapp.com", "id.getharvest.com"],
  "in_app_hosts": ["*.harvestapp.com", "id.getharvest.com"],
  "secrets": ["harvest_account_id", "harvest_token"],
  "inject_secrets": {
    "api.harvestapp.com": {
      "headers": {
        "Harvest-Account-Id": "{{harvest_account_id}}",
        "Authorization": "Bearer {{harvest_token}}"
      }
    }
  }
}
```

| Field | Meaning |
|---|---|
| `id` | Lowercase identifier matching `[a-z0-9][a-z0-9_-]*` |
| `name` | Human-readable mod name |
| `version` | Optional version string |
| `preload` | Relative JS paths injected in order inside a closure |
| `css` | Relative CSS paths injected as `<style>` elements |
| `capabilities` | Bridge capabilities granted to the mod: `http`, `secrets`, `storage`, `badge`, `notify`. Denied by default. |
| `hosts` | Exact HTTPS hostnames the mod may call through `capataz.http` (no wildcards, ports, or paths) |
| `host_methods` | Optional per-host allowed HTTP methods. Defaults to GET, POST, PUT, PATCH, DELETE, HEAD. |
| `host_paths` | Optional per-host allowed path prefixes. Defaults to every path. |
| `popup_hosts` | HTTPS hostnames (exact or `*.domain`) whose `window.open` / `target="_blank"` popups open in-app sharing the service's **Session** and `window.opener`. Once a popup is in-app, its own navigations stay inside it. |
| `in_app_hosts` | Exact HTTPS hostnames or `*.domain` wildcards whose navigations (links, redirects, iframes) stay inside the service's webview and popups while the mod is loaded, instead of opening in the OS browser |
| `secrets` | Secret key names stored by Go in `secrets/<id>.json` (`0600`) |
| `inject_secrets` | Per-host outbound header templates where Go substitutes `{{secret_name}}` |

All `preload` and `css` paths must be relative and stay inside the mod directory (symlinks escaping the directory are rejected).

## Bridge API

Each userscript executes inside `(function(capataz) { ... })(capataz);`. The `capataz` object is not attached to `window`. The service page shares the JS world with the mod, so treat this as convenience, not isolation.

| Method | Behavior |
|---|---|
| `capataz.id` | Mod ID string |
| `capataz.injectCSS(css)` | Inject a CSS string into the page |
| `capataz.http({ method, url, headers, body })` | Execute an HTTPS request in Go against an allowlisted host; returns `{ status, headers, body }`. Bypasses page CSP/CORS. Redirects to non-allowlisted hosts are blocked. |
| `capataz.secrets.has(name)` | Returns whether a declared secret is set. Secret values are entered in the native Capataz panel, never from page JS. |
| `capataz.storage.get(key)` | Reads a string from per-mod storage (`storage/<id>.json`, `0600`) |
| `capataz.storage.set(key, value)` | Writes a string to per-mod storage |
| `capataz.storage.delete(key)` | Deletes a key from per-mod storage |
| `capataz.storage.keys()` | Returns sorted storage keys |
| `capataz.badge(count)` | Sets the service unread badge count in the sidebar |
| `capataz.notify({ title, body })` | Shows a native desktop notification |

## Security model

- The mod's script is trusted. The service page is untrusted and shares the JS world with the preload script.
- The preload closure and the per-mod token are best-effort hardening. A hostile page can eventually reach any capability granted to the mod for the session. The token is not a security boundary.
- Every service grants `TrustedOrigins` to its exact origin for the UI shortcut channel (`capatazui.SetModifierHeld`). Mod capabilities still require the mod token and the page owner check, so a service without a mod cannot reach mod capabilities.
- Capabilities are denied by default and must be declared in the manifest. Each bridge call checks the manifest capability, the token, and that the calling page belongs to the mod.
- `capataz.http` enforces exact HTTPS host allowlists, optional per-host methods and path prefixes, a request body cap, a response cap, a per-mod rate limit, and blocks loopback, private, link-local and multicast addresses after DNS resolution. Injected secret headers are recomputed on each redirect hop; cookies and authorization headers are dropped on cross-host redirects.
- Secrets are entered in the native Capataz Services & Mods panel and stored in Go storage (`0600`). Page JavaScript cannot write or list them, and secret values are never returned to JS. `inject_secrets` substitutes them only in Go for allowlisted hosts.
- Storage is namespaced per mod with key, value and size limits. Notifications are prefixed with the mod name, length-capped and rate-limited. Badge counts are clamped and rate-limited.
- A compromised service page can still drive every capability the mod declared (HTTP calls within its allowlist, storage reads and writes, badge and notifications). Keep mod capabilities minimal and do not install mods on pages you do not trust.
- Mod code is trusted local code. Secrets are stored as plaintext JSON at mode `0600`.

## Global mods

You can list mod IDs in `config.json` under `global_mods` (or in **Settings -> Global mods**) to inject shared CSS and userscripts into every **Service** from `<config>/Capataz/mods/<id>/`. Global mods execute in isolated closures receiving only `capataz.id` and `capataz.injectCSS(css)`; they never get a mod token or bridge capabilities. A global mod with manifest `hosts` is injected only into services whose host matches; a global mod that declares capabilities, secrets or `inject_secrets` is skipped with a log line. Saving Settings reloads loaded services when `global_mods` or the default user agent changes.

## Reference port

A complete port of `ferdium-asana-harvest` lives in [mods/asana-harvest/](../mods/asana-harvest/). Set its secrets in Capataz > Services & Mods > Mod. Copy it into your config directory to enable it on the Asana tab:

```bash
cp -R mods/asana-harvest ~/.config/Capataz/mods/asana-harvest
```

On macOS use `~/Library/Application Support/Capataz/mods/asana-harvest`.

