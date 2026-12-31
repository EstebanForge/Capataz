# Changelog

## 20261231.2

- Added cross-platform system notification support for web services (such as WhatsApp, Gmail, and Slack) by bridging `window.Notification`, `ServiceWorkerRegistration.showNotification`, and notification permission queries to native desktop notifications.
- Clicking a service notification brings Capataz to the front, activates that service, and dispatches the page `click` handler when the originating page is still active.
- Notification tags deduplicate updates, `close()` dismisses the underlying notification, Linux escapes Pango markup characters, and each service is rate-limited to 20 notifications per minute.
- Normalized service origins (lowercase scheme/host, default ports stripped) so the bridge matches consistently.

## 20261231.1

- Linux: pages now use WebKitGTK's DMA-BUF renderer on Wayland desktops with a Mesa GPU, and with NVIDIA's driver when WebKitGTK 6.0 is 2.54.3 or newer. Drawing on the CPU made typing and scrolling in services crawl. X11, containers, WSL, virtual machines, software GL and older NVIDIA stacks keep the renderer off, and `WEBKIT_DISABLE_DMABUF_RENDERER=0|1` still overrides the choice.

## 20261230.2

- macOS: Paste and Match Style now uses Cmd+Shift+V in the Edit menu, matching Chrome and other apps; WebKit leaves Cmd+Shift+V unbound, so the shortcut did nothing in services.

## 20261229.1

- Windows: service webviews now use Edge WebView2's native User-Agent instead of the Safari user agent, so Google sign-in no longer shows "This browser or app may not be secure".
- Bitbucket keeps Atlassian SSO hops (`*.atlassian.com`, `*.atlassian.net`, `*.bitbucket.org`) inside Capataz instead of opening the system browser.
- In-app `window.open` SSO popups (such as Figma's Google sign-in) open as popups that keep `window.opener`, so sign-in completes and closes without leaving the service view blank. Each service has an editable `auth_popup_paths` list; the Figma preset seeds `sso`.
- Preset `in_app_hosts` and `auth_popup_paths` updates now reach existing configs: lists equal to the preset are no longer pinned in `services.json`, a saved Bitbucket list matching the old default picks up the new hosts, and second instances (`<preset>-2`, ...) inherit their preset.
- Settings shows "System default (WebView2)" in blank User-Agent fields on Windows.

## 20261228.4

- Keep every navigation inside an in-app popup, and open `window.open` from a popup as another in-app popup, so account and OAuth flows no longer jump to the OS browser.
- Allow `*.domain` wildcards in mod `popup_hosts` and declare `*.harvestapp.com` in the reference asana-harvest mod.

## 20261228.3

- Added `in_app_hosts` to mod manifests so a mod can keep its hosts (links, redirects, iframes, popups) inside Capataz for the service it is loaded on. The reference asana-harvest mod declares the Harvest platform and identity hosts.

## 20261228.2

- Added Antigravity, Figma, Penpot, GitLab, and Miro to the service catalog presets.
- Added a setup card in the service view when a service URL is missing a required option, such as the Jira site, and made the missing option required when adding a service from a preset.

## 20261228.1

- Added page zoom (25 to 500 percent), set globally or per service and applied live without reloading pages.
- Added optional per-service auto-suspend after 1 to 60 idle minutes. It is off by default, and a blank timeout uses 15 minutes.
- Show suspended services with grayscale sidebar icons.
- Aligned the config schemas with the values the app accepts.

## 20261227.1

- Preload only the active Service at startup, dedupe modifier-key IPC, and skip the modifier preload on macOS.
- Added a warm-start adblock cache fast path with raw size and mtime validation, early chunk string release, a lower-allocation converter, and bounded parallel chunk compilation.
- Added real idle hibernation on Linux and macOS using `Page.SessionState()` plus WebView unload and restore; kept Windows page suspension with hibernation fallback.
- Replaced `godbus` with a purego GIO shared session-bus watcher for Linux tray host detection, including closed-connection handling, signal subscriptions, timeouts, and canceled-probe guards.
- Optimized icon loading and drop shadow rendering, cached global mods, mod stores, origins, and quick slots, skipped unchanged adblock-exempt reloads, byte-parsed `/proc` RSS, and stripped local builds with production tags.
- Added logo assets and documented Linux/macOS hibernation behavior.

## 20261226.1

- Required every permission in compound requests to be allowed, rejected empty requests, and restricted in-app host permissions to default HTTPS port 443.
- Tightened navigation and auth-chain rules: user gesture required for all popup and in-app `window.open` calls, plain HTTP excluded from auth chains, user-initiated unknown-host links from auth pages open externally, and cross-origin redirects reset the chain.
- Hardened the Linux tray D-Bus watcher with a connect timeout, context-timeout signal matches, coalesced probes, disconnect and match-failure fail-closed handling, and narrower signal matching.
- Fixed idle timer edge cases: stopped state, view replacement before error handling, nil-page failures, audio activity reset, zoom tolerance, and bounded external-open dedupe.
- Expanded tests for permissions, auth chains, popup policy, idle timers, zoom tolerance, and external dedupe.

## 20261225.3

- Ported from O'car Campos (@OcarCampos)'s `fix/linux-tray-links-shutdown` branch:
  - in-app navigation policy for auth/SSO hosts, popups, external links, and ignored navigations, wired to `window.open` and `OnWillNavigate`.
  - hidden WebView resize sync with stale-resize nudge, destroy guards, and zoom-drift protection.
  - tray and adblock teardown on quit, status bar `PID n/a` cleanup, and Safari macOS default user agent on Linux.
- Hardened the port after review: HTTP own-origin links, multi-step SSO auth chains, popup session/UA/policy/ownership, strict permission origins, external-open dedupe, and quit load guards.
- Replaced periodic resource polling with event-driven idle deadlines and on-demand RSS; added memory-pressure handling and background memory targets.
- Added asynchronous Linux tray-host detection with fail-closed close-to-tray behavior, settings warning, and hidden-window recovery when the tray host disappears.
- Documented Linux popup/opener limits and custom SSO `in_app_hosts` requirements.

## 20261225.2

- Deepened the Service runtime module: lifecycle, view ownership, pending loads, suspend/resume, activity, page wiring, preload assembly, Mod bridge registration, and active navigation now sit behind `serviceRuntime` with webview, adblock, Mod bridge, Mod loader, and global preload seams; merged the registry into the runtime and made signals read-only.
- Made Service edits transactional with `serviceCatalog`: persist first, commit once, return effects for token revocation, reloads, data deletion, active fallback, and adblock recompilation; panels share the runtime Rail list.
- Moved the adblock pipeline into `internal/adblock.Runtime` with `Compiler` and `Prepare` seams, generation supersession, readiness, chunk pruning, and cache writes; added bisect, supersede, deadline, and stale-save tests.
- Consolidated settings into `settingsForm` with `Load`, `Config`, and `settingsDiff`; panels render form signals and apply the returned effects.
- Added reactive Service name/disabled signals, kept the Services panel open on active fallback, applied adblock effects on Add, reset disabled adblock waits, wired page handlers before mount, and removed the decorative `Spec` accessor.

## 20261225.1

- Ported from O'car Campos (@OcarCampos)'s `feat/hardening-perf-lifecycle-linux` branch:
  - shared `netguard` public-IP dial guard and `fsutil` atomic writes; icon fetch now uses the public-only client.
  - concurrent adblock list preparation, chunk pruning persisted back to cache, and live adblock reload on settings save.
  - shadowed icon cache, service lifecycle FSM with renderer-crash recovery, RSS display, and optional idle auto-hibernate.
  - `capatazApp` registry split, quick-switcher signal refactor, Linux default user agent, and `just install-linux` desktop install script.
- Fixed adblock reload channel races, timeout publishing of partial/cached lists, generation checks for timeout/no-lists/status/SaveChunk, and concurrent channel close.
- Idle suspend now refreshes the previous service's activity when switching away, ignores stale callbacks, skips the visible service, and avoids duplicate in-flight suspends.
- Cleaned lifecycle state on unload, missing options, and webview creation failure; allowed adblock wait self-loop and crashed recovery.
- Replaced unlocked `view` reads with registry accessors; toggle suspend no longer sends an illegal resume transition.
- Shadowed icon cache invalidates when the raw icon changes and requires the raw icon to exist; empty pruned chunks are not re-saved.
- Hardened netguard with shared transport, idle timeout, and additional special IPv4/IPv6 ranges; atomic writes sync before rename; cache dirs keep 0755.
- Settings save no longer reloads services twice when global mods or UA change with adblock.
- Capped auto-hibernate at 10080 minutes with schema maximum; documented suspended-service notification behavior.
- Documented `idle_suspend_minutes`, `global_mods`, `close_to_tray`, public-IP and proxy icon fetch rules.
- Linux install script resizes the icon to 256px, honors XDG_BIN_HOME, refreshes icon cache, and quotes the Exec path.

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
