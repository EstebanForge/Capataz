# Configuration

Capataz uses two config layers in the user config directory:

- `config.json`: general settings for the whole app.
- `services.json`: the configured services. A service value wins over the app value.

Config directory:

- Linux: `~/.config/Capataz/`
- macOS: `~/Library/Application Support/Capataz/`
- Windows: `%AppData%\Capataz\`

Missing files and missing fields use defaults. Icon fetches only connect to public IP addresses and ignore `HTTP(S)_PROXY`, so custom services on localhost or private networks may load without an icon.

## App config

```json
{
  "adblock": true
}
```

| Key | Values | Default |
|---|---|---|
| `user_agent` | string | Platform default: Safari 27.3 user agent on macOS and Linux (WebKitGTK apps stall with an X11+Safari hybrid); empty on Windows so Edge WebView2 keeps its native Chromium user agent and client hints |
| `global_mods` | string array | `[]`. Mod IDs injected into every service as CSS/userscripts with `capataz.id` and `capataz.injectCSS` only |
| `close_to_tray` | bool | `false`. Hide the window to the tray instead of quitting on close. On Linux the tray host is detected asynchronously; if none is present the window closes normally |
| `idle_suspend_minutes` | integer | `0`. Minutes of background inactivity before non-audible services are auto-suspended; `0` disables; max `10080`. Suspended services stop notifications and unread updates until selected. On Windows pages suspend in place; on macOS and Linux Capataz saves page session state and unloads the idle WebView, then restores it when selected |
| `zoom_percent` | integer | `100`. Default page zoom percentage (`25`–`500`) applied to all services unless overridden per service |
| `adblock` | bool | `true`. Block ads and trackers using EasyList, EasyPrivacy, and Peter Lowe's list |
| `adblock_disabled_lists` | string array | `[]`. Filter list IDs to skip: `easylist`, `easyprivacy`, `peterlowes` |

On Linux, pages draw with WebKitGTK's DMA-BUF renderer on a Wayland desktop with a Mesa GPU, and with NVIDIA's driver when WebKitGTK 6.0 is 2.54.3 or newer. It stays off on X11, in containers, WSL, virtual machines, with software GL, and on NVIDIA with an older WebKitGTK, which is slower but never shows a blank window. Set `WEBKIT_DISABLE_DMABUF_RENDERER=1` to force CPU drawing, or `=0` to force the renderer, regardless of that choice.

## Per-service config

`services.json` is the sole source of truth for which services are configured: every listed entry becomes a service on the Rail, and removing an entry removes that service. When the file is missing, Capataz starts with the built-in defaults: `gmail`, `whatsapp`, `gmail-2`, `slack`, `asana-harvest`, and `harvest`.

On Linux, WebKitGTK popups do not expose `window.opener`, so auth-host `window.open` URLs load in the Service view instead. Popup-based OAuth SDKs that require a popup handle may fail there; redirect-based login works.

Custom or tenant-specific SSO hosts (for example Okta or Auth0 tenants, corporate ADFS, or separate MFA hosts) must be listed in the Service's `in_app_hosts`.

An in-app `window.open` whose HTTPS path carries one of the Service's `auth_popup_paths` words (within the first two path segments, matched as a whole segment or an `_`/`-` part of one, so `sso` matches `/start_google_sso` but not `/lesson`) opens as a popup that keeps `window.opener` for `postMessage`, instead of loading in the Service view; on Linux, where popups do not expose `window.opener`, it still loads in the Service view. Presets set their own words (Figma `sso`); add others in the Service editor.

Each listed `id` that matches a built-in Catalog preset inherits that preset's omitted fields (`name`, `url`, `in_app_hosts`, `auth_popup_paths`, `user_agent`). Second instances (`<preset>-2`, `<preset>-3`, ...) inherit the same preset. When Capataz saves, the `in_app_hosts` and `auth_popup_paths` lists are omitted if they still equal the preset, so later preset fixes reach existing configs; an explicit list replaces the preset's. A saved Bitbucket host list identical to the old default (`id.atlassian.com`, `auth.atlassian.com`) is treated as un-customized once and picks up the current preset hosts. An `id` that matches no preset loads as a custom service when `url` is set; a preset id without `url` cannot occur, and an unknown id without `url` is an error.

```json
{
  "services": [
    {
      "id": "harvest",
      "options": { "workspace": "your-workspace" }
    },
    {
      "id": "slack",
      "url": "https://your-workspace.slack.com/"
    },
    {
      "id": "gmail",
      "name": "Work Gmail",
      "user_agent": "Mozilla/5.0 ..."
    }
  ]
}
```

| Key | Meaning |
|---|---|
| `name` | Sidebar label |
| `url` | Page URL, may contain `{{option}}` placeholders |
| `user_agent` | Per-service user agent, wins over `config.json` |
| `in_app_hosts` | Extra HTTPS hostnames (or `*.domain` wildcards) that stay inside the Service webview |
| `auth_popup_paths` | Path words that mark an in-app `window.open` as an SSO/OAuth popup (for example `sso`, `oauth`) |
| `options` | Template values such as Harvest `workspace` |
| `adblock` | Per-service bool override of the app `adblock` setting |
| `zoom_percent` | Per-service zoom percentage (`25`–`500`), wins over `config.json` |
| `auto_suspend_enabled` | Enable per-service idle auto-suspend; defaults to `false` |
| `auto_suspend_minutes` | Minutes of background inactivity before auto-suspending (`1`–`60`) |

### Catalog presets

| id | Name | URL |
|---|---|---|
| `whatsapp` | WhatsApp | `https://web.whatsapp.com/` |
| `telegram` | Telegram | `https://web.telegram.org/a/` |
| `slack` | Slack | `https://app.slack.com/client` |
| `discord` | Discord | `https://discord.com/app` |
| `gmail` | Gmail | `https://mail.google.com/` |
| `outlook` | Outlook | `https://outlook.office.com/mail/` |
| `microsoft-teams` | Microsoft Teams | `https://teams.microsoft.com/` |
| `notion` | Notion | `https://www.notion.so/` |
| `todoist` | Todoist | `https://todoist.com/app/` |
| `trello` | Trello | `https://trello.com/` |
| `harvest` | Harvest | `https://{{workspace}}.harvestapp.com/` |
| `asana-harvest` | Asana | `https://app.asana.com/` |
| `jira` | Jira | `https://{{site}}.atlassian.net/` |
| `github` | GitHub | `https://github.com/` |
| `google-calendar` | Google Calendar | `https://calendar.google.com/` |
| `google-drive` | Google Drive | `https://drive.google.com/` |
| `google-chat` | Google Chat | `https://chat.google.com/` |
| `gemini` | Gemini | `https://gemini.google.com/` |
| `bitbucket` | Bitbucket | `https://bitbucket.org/` |
| `antigravity` | Antigravity | `https://antigravity.google.com/remote` |
| `figma` | Figma | `https://www.figma.com/` |
| `penpot` | Penpot | `https://penpot.app/` |
| `gitlab` | GitLab | `https://gitlab.com/` |
| `miro` | Miro | `https://miro.com/` |

A preset URL may contain `{{option}}` placeholders, such as Harvest `{{workspace}}` or Jira `{{site}}`; `options` supplies their values. A service whose URL template has an unresolved option does not load until the option is set.

Ad blocking downloads filter lists at runtime and caches raw lists and converted rules under the user cache directory (`<cache>/Capataz/adblock`). Lists refresh every four days with conditional GET. Scriptlets, HTML filtering, procedural cosmetic filters, `$redirect`, `$csp`, and `$removeparam` are not supported. On Windows, WebSockets and popups are not blocked by the WebView2 matcher.
