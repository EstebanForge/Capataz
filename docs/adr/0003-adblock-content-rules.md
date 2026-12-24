# 0003: Ad blocking with MyGo content rules

- Status: Accepted
- Date: 2026-12-24

## Context

Capataz must block ads and trackers on macOS, Linux, and Windows before a page loads content. Filter lists use uBlock Origin and Adblock Plus syntax. MyGo already exposes WebKit content blocker rules (`mygo.CompileContentRules`, `PageOptions.ContentRules`, `Page.SetContentRules`) and applies them with native WebKit on macOS and Linux and a Go matcher on WebView2 on Windows.

## Decision

- Add `internal/adblock`: download EasyList, EasyPrivacy, and Peter Lowe's list at runtime, convert uBlock Origin syntax to WebKit content blocker JSON, cache raw lists and converted chunks in the user cache directory, and refresh with a four-day TTL and conditional GET.
- Keep the converter permissive-licensed and in-tree. Do not link GPL or AGPL filter engines.
- Split converted rules into chunks of at most 150,000 rules. Every chunk carries all exceptions of its source list because `ignore-previous-rules` only applies within the same compiled list.
- Compile each chunk with `mygo.CompileContentRules` off the main thread at startup. Gate the first load of ad-blocked services on compilation with a 10 second timeout.
- Ad blocking is on by default with EasyList, EasyPrivacy, and Peter Lowe's list. `config.json` sets `adblock`; `services.json` sets a per-service `adblock` override.
- Skip filter syntax that WebKit cannot express: scriptlets, HTML filtering, procedural cosmetic filters, cosmetic exceptions (`#@#`), `$redirect`, `$csp`, `$removeparam`, mixed `$domain`, and entity domains. Count dropped filters per list.
- Plain network filters exclude `document` and `popup` unless those types are named, matching Adblock Plus and uBlock Origin defaults.
- Accept the Windows gaps of MyGo's WebView2 matcher: WebSockets and popups are not blocked, and inline `!important` styles beat element hiding.

## Consequences

- Network blocking and basic element hiding work on all three platforms with one converter.
- YouTube-style blocking and scriptlet-based filters are out of scope. A local MITM proxy would be needed for those.
- Windows re-parses rules on every launch and does not block WebSockets or popups.
- Filter lists are fetched at runtime, never bundled, so their licenses do not affect Capataz.
