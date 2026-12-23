## Why

Takk v1.13.0 renders Markdown tables in Decide. The Argus web app renders Markdown previews itself and shows a pipe table as one run-on paragraph.

## What Changes

- The Argus web Markdown renderer draws pipe tables, used by file and artifact previews.
- A table wider than the preview scrolls inside its own box.

## Capabilities

### Modified Capabilities

- `local-file-viewer`: Markdown previews in the Argus web app render tables.

## Impact

`internal/api/static/index.html` only. Decide uses Takk's renderer and is unchanged. The TUI has no file preview. The macOS app's Markdown rendering is unchanged and is a named follow-up.
