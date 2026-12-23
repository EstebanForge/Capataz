#!/usr/bin/env bash
# Bumps the datever, builds all platforms with MyGo, and publishes a GitHub
# release tagged with the bare version (no leading v).
set -euo pipefail

repo="EstebanForge/Capataz"
platforms="${PLATFORMS:-darwin/arm64,linux/amd64,windows/amd64}"
version="$(./scripts/version-bump.sh)"
echo "releasing Capataz $version"

go tool mygo build -platform "$platforms"

python3 - "$version" dist/*/update-*.json <<'PY'
import json
import re
import sys
from pathlib import Path

version = sys.argv[1]
for raw in sys.argv[2:]:
    path = Path(raw)
    data = json.loads(path.read_text())

    def fix(value):
        if isinstance(value, str):
            return re.sub(r"/releases/download/v(?=\d)", "/releases/download/", value)
        if isinstance(value, list):
            return [fix(v) for v in value]
        if isinstance(value, dict):
            return {k: fix(v) for k, v in value.items()}
        return value

    data = fix(data)
    text = json.dumps(data, indent=2) + "\n"
    if re.search(r"/releases/download/v\d", text):
        raise SystemExit(f"manifest still has a v-prefixed tag: {path}")
    path.write_text(text)
PY

files=()
manifests=()
shopt -s nullglob
for f in dist/*/*; do
  name="$(basename "$f")"
  case "$name" in
    update-*.json) manifests+=("$f") ;;
    *.dmg|*-setup-*.exe|*.deb|*.rpm|*.tar.gz|*.delta|*.AppImage)
      files+=("$f") ;;
  esac
done
if [[ -f dist/SHA256SUMS ]]; then
  files+=("dist/SHA256SUMS")
fi
if [[ ${#files[@]} -eq 0 || ${#manifests[@]} -eq 0 ]]; then
  echo "missing build artifacts in dist/" >&2
  exit 1
fi

if gh release view "$version" --repo "$repo" >/dev/null 2>&1; then
  gh release upload "$version" --repo "$repo" --clobber "${files[@]}"
else
  gh release create "$version" --repo "$repo" --draft --title "$version" --notes "Capataz $version"
  gh release upload "$version" --repo "$repo" --clobber "${files[@]}"
fi
gh release upload "$version" --repo "$repo" --clobber "${manifests[@]}"
gh release edit "$version" --repo "$repo" --draft=false --latest
echo "published https://github.com/$repo/releases/tag/$version"
