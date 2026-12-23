## Why

Takk v1.13.1 makes a file path written in backticks clickable in Decide. The Argus spec still says code spans never contain links.

## What Changes

- Pin embedded Takk to v1.13.1 and vendor its `local-paths.js` in the web app.
- In Decide, a code span that is exactly one local path offers the file viewer. URLs and other code stay literal.
- The file viewer closes on one press while its details menu is open (Takk fix).

## Capabilities

### Modified Capabilities

- `board-decision-page`: code spans may link a local file path.

## Impact

`go.mod`, `go.sum`, the vendored viewer script, service worker version and browser tests. No Argus Go code.
