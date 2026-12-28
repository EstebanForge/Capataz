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
  "user_agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.3 Safari/605.1.15",
  "adblock": true
}
```

| Key | Values | Default |
|---|---|---|
| `user_agent` | string | Safari 27.3 user agent on all platforms (WebKitGTK apps stall with an X11+Safari hybrid) |
| `global_mods` | string array | `[]`. Mod IDs injected into every service as CSS/userscripts with `capataz.id` and `capataz.injectCSS` only |
| `close_to_tray` | bool | `false`. Hide the window to the tray instead of quitting on close. On Linux the tray host is detected asynchronously; if none is present the window closes normally |
| `idle_suspend_minutes` | integer | `0`. Minutes of background inactivity before non-audible services are auto-suspended; `0` disables; max `10080`. Suspended services stop notifications and unread updates until selected. On Windows pages suspend in place; on macOS and Linux Capataz saves page session state and unloads the idle WebView, then restores it when selected |
| `zoom_percent` | integer | `100`. Default page zoom percentage (`25`–`500`) applied to all services unless overridden per service |
| `adblock` | bool | `true`. Block ads and trackers using EasyList, EasyPrivacy, and Peter Lowe's list |
| `adblock_disabled_lists` | string array | `[]`. Filter list IDs to skip: `easylist`, `easyprivacy`, `peterlowes` |

## Per-service config

`services.json` is the sole source of truth for which services are configured: every listed entry becomes a service on the Rail, and removing an entry removes that service. When the file is missing, Capataz starts with the built-in defaults: `gmail`, `whatsapp`, `gmail-2`, `slack`, `asana-harvest`, and `harvest`.

On Linux, WebKitGTK popups do not expose `window.opener`, so auth-host `window.open` URLs load in the Service view instead. Popup-based OAuth SDKs that require a popup handle may fail there; redirect-based login works.

Custom or tenant-specific SSO hosts (for example Okta or Auth0 tenants, corporate ADFS, or separate MFA hosts) must be listed in the Service's `in_app_hosts`.

Each listed `id` that matches a built-in Catalog preset inherits that preset's omitted fields (`name`, `url`, `in_app_hosts`, `user_agent`). An `id` that matches no preset loads as a custom service when `url` is set; a preset id without `url` cannot occur, and an unknown id without `url` is an error.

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
