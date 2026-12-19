## Why

Takk v1.9.0 adds a search button to Decide that calls `GET /api/v1/search?q=&limit=`. Argus proxies Decide through an exact-path allowlist, so without a route the search fails when Decide is opened through Argus.

## What changes

- Pin embedded Takk to v1.9.0.
- Allow `GET /api/v1/search` through the Decide proxy with the query string intact and the existing scoped review-session handling.

## Capabilities

### Modified capabilities

- `board-decision-page` adds the search route to the Decide proxy.

## Non-goals

- The web app inherits search through proxied Decide, so it needs no change.
- macOS and the TUI do not embed Decide, and neither has a Decide search surface. They need nothing.
- No service worker change: nothing under `internal/api/static` is touched.

## Impact

The change affects the embedded Takk pin, the Argus Decide proxy allowlist and its tests.
