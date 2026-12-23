# Configuration

Per-service options live in `services.json` under the user config directory:

- Linux: `~/.config/Capataz/services.json`
- macOS: `~/Library/Application Support/Capataz/services.json`
- Windows: `%AppData%\Capataz\services.json`

The file overrides built-in service templates by `id`. Missing fields keep the built-in value.

## Example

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
      "name": "Gmail 2"
    }
  ]
}
```

## Service options

| Service | Option | Result |
|---|---|---|
| `harvest` | `workspace` | `https://<workspace>.harvestapp.com/` |
| any | `name`, `url`, `user_agent` | Overrides the built-in field |

A service whose URL template has an unresolved option does not load until the option is set.
