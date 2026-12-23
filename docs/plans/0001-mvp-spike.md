# 0001: MVP spike

- Status: Active
- Date: 2026-12-23

## Goal

Prove the MyGo architecture with the five services before building the full app.

Services: Gmail, WhatsApp Web, Slack, Asana, Asana + Harvest.

## Steps

1. Scaffold the Go module and a MyGo window with a native sidebar, two embedded webviews, two named sessions, and preserved state when switching.
2. Log into all five services on macOS, Windows, and Linux. Confirm each session survives an app restart.
3. Port `ferdium-asana-harvest` to a manifest, a preload userscript, CSS, and the Go HTTP bridge.
4. Verify notifications, tray badge, QR camera permission, and screen share.
5. Measure RAM with all five services loaded, then with hibernation.

## Gate

Steps 2 and 3 must pass on all three platforms before the recipe format and app structure are fixed.

## Risks to check early

- WhatsApp Web camera and service worker persistence.
- Gmail user agent on WebKitGTK.
- Slack notifications and screen share.
- Keyboard and IME focus in embedded webviews inside native UI.
- Unread count source per service: page title or DOM selector.
