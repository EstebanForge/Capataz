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
  "theme": "system",
  "sidebar_collapsed": true,
  "user_agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.3 Safari/605.1.15"
}
```

| Key | Values | Default |
|---|---|---|
| `theme` | `system`, `light`, `dark` | `system` |
| `sidebar_collapsed` | `true` shows icons only, `false` shows names | `true` |
| `user_agent` | string | Safari 27.3 macOS user agent |

`CAPATAZ_THEME` overrides `theme` for a single launch.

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

A service whose URL template has an unresolved option does not load until the option is set.
