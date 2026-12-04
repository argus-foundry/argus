## Why

A local path in a board item or note currently has to be selected and copied by hand. The browser can make that handoff easier while leaving file access to the operator's browser and OS.

## What Changes

- Identify absolute and home-relative local paths in Decide and the web workspace coordinator board.
- Provide a file URL for an absolute path and a copy-path action for every recognized path.
- Copy the file URL with address-bar instructions when the page is served over HTTP(S), where browser tests show direct file navigation is blocked.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `board-decision-page` gains local path links and clipboard actions.
- `desktop-web-workspace` gains the same actions in its coordinator board renderer.

## Impact

The change is limited to browser assets and the shell cache version. Browser and OS access controls govern whether the operator can open a copied location.

## Non-goals

- **TUI board local path actions.** Those are a named follow-up.
- **Native macOS board local path actions.** Those are a named follow-up.
