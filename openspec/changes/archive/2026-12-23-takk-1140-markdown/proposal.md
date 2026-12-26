## Why

Takk v1.14.0 renders much more GitHub-style Markdown in Decide item bodies. Argus agents are not told what renders.

## What Changes

- Pin embedded Takk to v1.14.0 and vendor its `local-paths.js` in the web app.
- Decide item bodies render the wider Markdown set.
- The builtin `hera` and `hera-remind-me` skills say what renders and to put code and paths in backticks.

## Capabilities

### Modified Capabilities

- `board-decision-page`: item bodies render GitHub-style Markdown.
- `coordinator-board`: builtin guidance describes board formatting.

## Non-Goals

Named follow-up `board-markdown-client-parity`: render the wider Markdown in the other board clients. Until then the TUI board renders only bold and list layout, the macOS board only inline formats, the Theia Inbox plain text, and the Argus web app's file previews keep their own converter.

## Impact

`go.mod`, `go.sum`, the vendored viewer script, service worker version, two builtin skills and browser tests.
