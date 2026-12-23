#!/usr/bin/env bash
# Bumps mygo.json version to YYYYMMDD.N (N increments within the same day).
set -euo pipefail

file="${1:-mygo.json}"

python3 - "$file" <<'PY'
import json
import sys
from datetime import datetime, timezone
from pathlib import Path

path = Path(sys.argv[1])
cfg = json.loads(path.read_text())
today = datetime.now(timezone.utc).strftime("%Y%m%d")
current = str(cfg.get("version", ""))
date_part, _, build = current.partition(".")
if date_part == today and build.isdigit():
    n = int(build) + 1
else:
    n = 1
version = f"{today}.{n}"
cfg["version"] = version
path.write_text(json.dumps(cfg, indent=2) + "\n")
print(version)
PY
