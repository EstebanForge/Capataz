#!/usr/bin/env bash
# Assembles Capataz.app from a macOS binary.
# Usage: bundle-app.sh <binary> [output-dir]
set -euo pipefail

BIN=""
OUT=""
if [[ $# -ge 1 ]]; then BIN=$1; fi
if [[ $# -ge 2 ]]; then OUT=$2; fi
if [[ -z $BIN || ! -e $BIN ]]; then
  echo "usage: $0 <binary> [output-dir]" >&2
  exit 1
fi
BIN=$(readlink -f "$BIN")
OUT=${OUT:-dist}
APP_DIR="$OUT/Capataz.app"
CONTENTS="$APP_DIR/Contents"

rm -rf "$APP_DIR"
mkdir -p "$CONTENTS/MacOS" "$CONTENTS/Resources"

cat > "$CONTENTS/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key>
    <string>Capataz</string>
    <key>CFBundleDisplayName</key>
    <string>Capataz</string>
    <key>CFBundleIdentifier</key>
    <string>xyz.actitud.capataz</string>
    <key>CFBundleExecutable</key>
    <string>capataz</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleShortVersionString</key>
    <string>0.0.1</string>
    <key>CFBundleVersion</key>
    <string>0.0.1</string>
    <key>LSMinimumSystemVersion</key>
    <string>14.0</string>
    <key>NSHighResolutionCapable</key>
    <true/>
    <key>NSCameraUsageDescription</key>
    <string>Capataz needs the camera for services that scan QR codes or make video calls.</string>
    <key>NSMicrophoneUsageDescription</key>
    <string>Capataz needs the microphone for calls in web services.</string>
</dict>
</plist>
PLIST

cp "$BIN" "$CONTENTS/MacOS/capataz"
chmod +x "$CONTENTS/MacOS/capataz"

echo "assembled $APP_DIR"
file "$CONTENTS/MacOS/capataz"
