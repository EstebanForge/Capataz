# 0001: Use MyGo as the desktop framework

- Status: Accepted
- Date: 2026-12-23

## Context

Capataz replicates the core of Ferdium: a shell that hosts several web services in isolated sessions. The candidates were Tauri v2, Wails v3, and MyGo. All three use the system webviews: WKWebView on macOS, WebView2 on Windows, WebKitGTK on Linux.

The hard requirements are several embedded webviews in one window, one persistent session per service, per-service proxy, preload script injection, and content blocking.

Tauri has child webviews behind an `unstable` feature flag and per-webview profiles via `profile_identifier`. Wails v3 has neither: `WebviewPanel` is an open PR, and WebView2 shares one browser environment per user data path.

MyGo provides all of them as documented features: `Window.NewWebView` embeds webviews in a native UI window, `mygo.NewSession` isolates storage per name, and `NewSessionWithOptions` configures a proxy per session. Preload scripts, content rules, cookies, and permission handlers are exposed on pages. It compiles without cgo on desktop.

## Decision

Use MyGo with a native UI shell and embedded system webviews for service content.

## Consequences

- The shell costs no webview. Service content still costs the same RAM as in any system-webview app.
- The recipe ecosystem must be rewritten. Electron preload and Node APIs are not available.
- MyGo is beta (`v1.0.0-beta.14` at the time of this record). Pin the version and test upgrades.
- Engine differences stay: WebKitGTK quirks, WKWebView permissions, WebView2 process model. The existing cross-engine experience from Baluard applies.
- Desktop builds cross-compile from one machine because there is no cgo.
