# Mods (extensions / mods)

Capataz supports per-service mods (userscripts and CSS) loaded from the user config directory with an isolated Go bridge.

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
  "hosts": ["api.harvestapp.com"],
  "popup_hosts": ["platform.harvestapp.com", "id.getharvest.com"],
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
| `preload` | Relative JS paths injected in order inside an isolated closure |
| `css` | Relative CSS paths injected as `<style>` elements |
| `hosts` | Exact HTTPS hostnames the mod may call through `capataz.http` (no wildcards, ports, or paths) |
| `popup_hosts` | Exact HTTPS hostnames whose `window.open` / `target="_blank"` popups open in-app sharing the service's **Session** and `window.opener` |
| `secrets` | Secret key names stored by Go in `secrets/<id>.json` (`0600`) |
| `inject_secrets` | Per-host outbound header templates where Go substitutes `{{secret_name}}` |

All `preload` and `css` paths must be relative and stay inside the mod directory (symlinks escaping the directory are rejected).

## Bridge API

Each userscript executes inside `(function(capataz) { ... })(capataz);`. The `capataz` object is not attached to `window`, so untrusted page scripts cannot access it directly.

| Method | Behavior |
|---|---|
| `capataz.id` | Mod ID string |
| `capataz.injectCSS(css)` | Inject a CSS string into the page |
| `capataz.http({ method, url, headers, body })` | Execute an HTTPS request in Go against an allowlisted host; returns `{ status, headers, body }`. Bypasses page CSP/CORS. Redirects to non-allowlisted hosts are blocked. |
| `capataz.secrets.list()` | Returns configured secret key names (never values) |
| `capataz.secrets.has(name)` | Returns whether a declared secret is set |
| `capataz.secrets.set(name, value)` | Saves a declared secret in Go storage (`0600`) |
| `capataz.secrets.delete(name)` | Deletes a declared secret |
| `capataz.storage.get(key)` | Reads a string from per-mod storage (`storage/<id>.json`, `0600`) |
| `capataz.storage.set(key, value)` | Writes a string to per-mod storage |
| `capataz.storage.delete(key)` | Deletes a key from per-mod storage |
| `capataz.storage.keys()` | Returns sorted storage keys |
| `capataz.badge(count)` | Sets the service unread badge count in the sidebar |
| `capataz.notify({ title, body })` | Shows a native desktop notification |

## Security model

- Services without an installed mod do not grant `TrustedOrigins`, so their webviews cannot call any Go methods.
- Services with a mod grant `TrustedOrigins` only to that service's exact origin, and the Go bridge resolves the calling `*mygo.Page` to its own mod. One tab cannot read another tab's secrets or storage.
- Every bridge call carries the capability token of the mod. The token lives in the closure of the preload script and is not attached to `window`. The page shares the JS world with the preload script, so the preload also locks the globals MyGo reads while sending a call (`JSON.stringify`, `Array.prototype[Symbol.iterator]`, `toJSON` on the object and array prototypes): a page script cannot hook them to read the token, and a call without the token is refused. The token is replaced on service reload and dropped when the mod or service is disabled or removed.
- Secret values are never returned to page JavaScript. Callers cannot override headers declared in `inject_secrets`.

## Reference port

A complete port of `ferdium-asana-harvest` lives in [mods/asana-harvest/](../mods/asana-harvest/). Copy it into your config directory to enable it on the Asana tab:

```bash
cp -R mods/asana-harvest ~/.config/Capataz/mods/asana-harvest
```

On macOS use `~/Library/Application Support/Capataz/mods/asana-harvest`.

