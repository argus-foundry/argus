## Why

The Argus web app defines none of the file viewer's theme variables, so the viewer draws a white frame around dark Markdown and shows light menus in a dark app.

## What Changes

- The web app gives the vendored viewer its theme colors, in Argus's own styles.

## Capabilities

### Modified Capabilities

- `local-file-viewer`: the viewer in the Argus web app follows the app's theme.

## Impact

`internal/api/static/index.html` only. Decide is already themed by Takk. The TUI and macOS app do not use this viewer.
