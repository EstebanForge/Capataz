#!/usr/bin/env bash
# Signs a macOS app bundle with rcodesign off a Mac.
# Requires MACOS_P12_FILE and MACOS_P12_PASSWORD_FILE.
set -euo pipefail

app="${1:?usage: $0 <app-bundle>}"
: "${MACOS_P12_FILE:?MACOS_P12_FILE is required}"
: "${MACOS_P12_PASSWORD_FILE:?MACOS_P12_PASSWORD_FILE is required}"

rcodesign sign \
  --p12-file "$MACOS_P12_FILE" \
  --p12-password-file "$MACOS_P12_PASSWORD_FILE" \
  --code-signature-flags runtime \
  "$app"
