# Changelog

## 20261224.3

- Added a popular services catalog (19 presets) and a preset picker in the Add Service dialog, including Harvest and Jira URL placeholder options.
- Made `services.json` the source of truth for configured services; removing a service removes it. Missing files still yield the six built-in defaults, and legacy `gmail-2` entries load.
- Added the URL options editor, canonical preset IDs, resolved-URL token revocation, and hostname-label validation for option values.
- Ported from O'car Campos (@OcarCampos)'s `feat/global-mods-live-reload` branch: global mods (`global_mods`, `id` and `injectCSS` only), live service reload and clean webview teardown, quick switcher (`Cmd/Ctrl+K`), reactive panel fixes, in-app About dialog, and UI tests.
- Added `Cmd/Ctrl+1..0` quick service switching with numbered hint badges, and native macOS Command tracking.
- Added a new app icon with a `#37414b` plate, changed the app background to `#37414b`, and kept the helmet at its previous visual size.
- Restyled the services sidebar with dark rounded tiles, subtle borders, golden active ring and glow, and removed the synthetic white icon border.
- Updated the tray icon to the helmet with ridge lines cut into the template silhouette.
- Global mods with manifest hosts are filtered to matching services; mods requiring bridge capabilities are skipped.
- Fixed panel reloads keeping a destroyed webview, cleared catalog fields returning on load, and Escape leaving settings panels.

## 20261224.2

- Added a 3px white silhouette border to service icons.
- Improved service icon contrast on the tile background.
