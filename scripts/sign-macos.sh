#!/usr/bin/env bash
# Signs and notarizes a macOS app bundle off a Mac with rcodesign.
# Uses the shared xyz-actitud signing keys unless RELEASE_SIGN_KEYS is set.
set -euo pipefail

app="${1:?usage: $0 <app-bundle>}"
keys_dir="${RELEASE_SIGN_KEYS:-$HOME/Dev/Sign-Keys-Certs/xyz-actitud}"
p12="${keys_dir}/developer-id-application.p12"
p12_password="${keys_dir}/p12-password"
api_key="${keys_dir}/asc-api-key.json"

for f in "$p12" "$p12_password" "$api_key"; do
  [[ -r "$f" ]] || { echo "missing or unreadable: $f" >&2; exit 1; }
done
command -v rcodesign >/dev/null || { echo "rcodesign not found" >&2; exit 1; }

signed=0
for attempt in 1 2 3 4 5; do
  if rcodesign sign \
    --for-notarization \
    --code-signature-flags runtime \
    --p12-file "$p12" \
    --p12-password-file "$p12_password" \
    "$app"; then
    signed=1
    break
  fi
  echo "rcodesign sign attempt ${attempt}/5 failed (tsa/network flake); retrying" >&2
  sleep 5
done
[[ $signed -eq 1 ]] || { echo "signing failed for $app" >&2; exit 1; }

tmpdir="$(mktemp -d /tmp/capataz-notarize-XXXXXX)"
trap 'rm -rf "$tmpdir"' EXIT
zip_file="${tmpdir}/Capataz.zip"
(
  cd "$(dirname "$app")"
  zip -q -rX "$zip_file" "$(basename "$app")"
)

submitted=0
for attempt in 1 2 3 4 5; do
  if submit_out="$(rcodesign notary-submit --api-key-file "$api_key" "$zip_file" 2>&1)"; then
    submitted=1
    break
  fi
  echo "notary submit attempt ${attempt}/5 failed (network flake); retrying" >&2
  sleep 8
done
if [[ $submitted -ne 1 ]]; then
  echo "${submit_out:-notary submit failed}" >&2
  exit 1
fi
submission_id="$(grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' <<<"$submit_out" | head -1)"
[[ -n "$submission_id" ]] || { echo "${submit_out}" >&2; echo "could not read submission id" >&2; exit 1; }
echo "notarization submitted: $submission_id"

wait_ok=0
for attempt in $(seq 1 20); do
  if rcodesign notary-wait --api-key-file "$api_key" --max-wait-seconds 60 "$submission_id" >/dev/null 2>&1; then
    wait_ok=1
    break
  fi
  sleep 10
done
if [[ $wait_ok -ne 1 ]]; then
  echo "notary polling failed; resume with: rcodesign notary-wait --api-key-file $api_key $submission_id" >&2
  exit 1
fi

final_state="$(rcodesign notary-list --api-key-file "$api_key" 2>/dev/null | grep "$submission_id" | awk '{print $NF}' || true)"
if [[ -z "$final_state" ]]; then
  final_state="$(rcodesign notary-log --api-key-file "$api_key" "$submission_id" 2>/dev/null | grep -o '"status": *"[^"]*"' | head -1 | sed 's/.*"status": *"\([^"]*\)".*/\1/' || true)"
fi
if [[ "${final_state,,}" != "accepted" ]]; then
  rcodesign notary-log --api-key-file "$api_key" "$submission_id" 2>&1 | tail -40 >&2 || true
  echo "notarization verdict: ${final_state:-unknown}" >&2
  exit 1
fi
echo "notarization accepted: $submission_id"

stapled=0
for attempt in 1 2 3 4 5; do
  if rcodesign staple "$app" >/dev/null 2>&1; then
    stapled=1
    break
  fi
  echo "rcodesign staple attempt ${attempt}/5 failed; retrying" >&2
  sleep 10
done
[[ $stapled -eq 1 ]] || { echo "stapling failed for $app" >&2; exit 1; }
echo "signed and notarized $app"
