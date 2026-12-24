# Configuration

Capataz uses two config layers in the user config directory:

- `config.json`: general settings for the whole app.
- `services.json`: per-service overrides. A service value wins over the app value.

Config directory:

- Linux: `~/.config/Capataz/`
- macOS: `~/Library/Application Support/Capataz/`
- Windows: `%AppData%\Capataz\`

Missing files and missing fields use defaults.

## App config

```json
{
  "user_agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.3 Safari/605.1.15",
  "adblock": true
}
```

| Key | Values | Default |
|---|---|---|
| `user_agent` | string | Safari 27.3 macOS user agent |
| `adblock` | bool | `true`. Block ads and trackers using EasyList, EasyPrivacy, and Peter Lowe's list |
| `adblock_disabled_lists` | string array | `[]`. Filter list IDs to skip: `easylist`, `easyprivacy`, `peterlowes` |

## Per-service config

`services.json` overrides built-in service templates by `id`. Fields keep the built-in value when omitted.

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
      "id": "gmail-2",
      "name": "Gmail 2",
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

A service whose URL template has an unresolved option does not load until the option is set.

Ad blocking downloads filter lists at runtime and caches raw lists and converted rules under the user cache directory (`<cache>/Capataz/adblock`). Lists refresh every four days with conditional GET. Scriptlets, HTML filtering, procedural cosmetic filters, `$redirect`, `$csp`, and `$removeparam` are not supported. On Windows, WebSockets and popups are not blocked by the WebView2 matcher.
