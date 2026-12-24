# 0004: Mod threat model

- Status: Accepted
- Date: 2026-12-24

## Context

Mods are userscripts injected into a service webview. MyGo v1.0.0-beta.15 injects the preload script in the same JS world as the page's own scripts and has no isolated world option. The service page is untrusted, including third-party scripts and any XSS.

## Decision

- Trusted: the mod code, which is local user code. A malicious mod owns everything.
- Untrusted: the service page and its scripts.
- The closure and the per-mod capability token are best-effort hardening. A hostile page can eventually reach any capability the mod can call for the session. The token is not a security boundary.
- Go is the authority. It enforces:
  - capabilities declared in the manifest, denied by default;
  - page owner and token match on every call;
  - exact HTTPS host allowlists, optional per-host methods and path prefixes;
  - request and response size caps, per-mod rate limits, header filtering;
  - blocking of loopback, private, link-local and multicast addresses after DNS resolution;
  - secret header injection recomputed per redirect hop;
  - storage key, value and size limits;
  - notification prefixing, truncation and rate limits.
- Secrets are entered in the native Capataz panel and stored in Go storage at mode `0600`. Page JS cannot write or list them. Secret values never return to JS; `inject_secrets` substitutes them only in Go for allowlisted hosts.
- A compromised page can still drive every capability the mod declared. Keep mod capabilities minimal and do not install mods on pages you do not trust.

## Consequences

- Mod authors lose in-page secret entry and `secrets.list`/`set`/`delete`. Secrets are set in Capataz > Services & Mods > Mod.
- A stolen token is limited to the mod's declared capabilities, hosts, paths and limits.
- An isolated JS world in MyGo remains the long-term fix for a real mod/page boundary.
