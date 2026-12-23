# 0001: MVP spike

- Status: Active
- Date: 2026-12-23

## Goal

Prove the MyGo architecture with the six services before building the full app.

Services: Gmail, WhatsApp, a second Gmail account, Slack, Asana + Harvest, Harvest.

## Steps

1. Scaffold the Go module and a MyGo window with a native sidebar, two embedded webviews, two named sessions, and preserved state when switching.
2. Log into all six services on macOS, Windows, and Linux. Confirm each session survives an app restart.
3. Port `ferdium-asana-harvest` to a manifest, a preload userscript, CSS, and the Go HTTP bridge.
4. Verify notifications, tray badge, QR camera permission, and screen share.
5. Measure RAM with all six services loaded, then with hibernation.

## Gate

Steps 2 and 3 must pass on all three platforms before the recipe format and app structure are fixed.

## Risks to check early

- WhatsApp Web camera and service worker persistence.
- Gmail user agent on WebKitGTK.
- Slack notifications and screen share.
- Keyboard and IME focus in embedded webviews inside native UI.
- Unread count source per service: page title or DOM selector.

## Step 1 status (2026-12-23)

Done on Linux (Fedora 44, Go 1.27.5, WebKitGTK 2.54.2, GTK 3.24.52) with `github.com/egoist/mygo@v1.0.0-beta.15`.

- Scaffolded `go.mod`, `Justfile`, `.gitignore`, `internal/services`, and `cmd/capataz`.
- Window starts with two embedded webviews (`gmail`, `whatsapp`) in distinct persistent sessions (`svc-gmail`, `svc-whatsapp`) and lazy-loads the other four (`gmail-2`, `slack`, `asana-harvest`, `harvest`).
- Includes Back, Forward, Reload, Mute, Suspend/Resume, DevTools, Open URL, tray icon with unread tooltip and menu, `StateKey` window persistence, and title-based unread badge parsing.
- Sidebar starts icon-only (like Ferdium) with a toggle for names and session state. Icons are cached under the user cache directory (`Capataz/icons/<id>.png`).
- Verified: `gofmt`, `go vet`, `go test -race ./...`, `golangci-lint run ./...` (0 issues), `CGO_ENABLED=0` Linux build (17 MB), `CGO_ENABLED=0` cross-compiles for `darwin/arm64` and `windows/amd64`.
- Headless Xvfb run rendered the native sidebar, toolbar, status bar, and Gmail inside WebKitGTK; both Gmail and WhatsApp fired `finish_load` in ~1 s.

### Findings from the Linux run

- Session isolation on Linux writes separate mode `0700` directories under `~/.config/Capataz/Sessions/<uuid-v8>/` (each with `cookies.sqlite`) and `~/.cache/Capataz/Sessions/<uuid-v8>/`.
- Per-service options come from `services.json` in the user config directory; see [configuration](../configuration.md).
- Window state persisted to `~/.config/Capataz/window-state.json`.
- Default WebKitGTK 2.54.2 user agent: `Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/60.5 Safari/605.1.15`.
- `Page.ProcessID()` and `Page.GPUProcessID()` return `0` on Linux (`internal/linux/window_web.go` stubs them in `v1.0.0-beta.15`), so the in-app meter shows `App RAM` on Linux instead of per-service RSS. `ps` measured ~162 MB for `capataz`, ~99 MB for `WebKitNetworkPr`, and ~610 MB across three `WebKitWebProces` processes (~871 MB total for Gmail + WhatsApp before login).
- `PageOptions.Untrusted: true` blocks cross-origin navigation unless `OnWillNavigate` allows it, which would break OAuth redirects across Google/Slack/Asana. The spike leaves `Untrusted: false` with empty `TrustedOrigins`, so pages still cannot call bound Go methods while normal OAuth navigation works.
- Preload bridge note for Step 3: `window.mygo` is only available on trusted origins, so injecting the `capataz` bridge into `app.asana.com` without exposing it to untrusted page JS needs careful verification (capture-and-delete in preload vs custom scheme + `CallerPage`).

### Remaining human steps

- Step 2: Run `./bin/capataz` interactively, log into all six services, restart, and confirm sessions persist on Linux, macOS, and Windows. Confirm whether Gmail rejects the default WebKitGTK UA during real sign-in.
- Step 3: Port `ferdium-asana-harvest` to the recipe manifest, preload userscript, CSS, and Go HTTP bridge.
- Step 4: Verify notifications, tray badge, WhatsApp QR camera permission, and Slack screen share on all three OSes.
- Step 5: Click `Load all 6`, measure total RSS across the process tree, suspend idle services, and record the delta.
