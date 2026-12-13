## Why

Joining a coordinator from its web board leaves the terminal confined to the right pane. The board already provides a return point, so the joined terminal can use the full viewport.

## What Changes

- Open the terminal fullscreen from the Projects board’s **Join session** button.
- Return to the selected board using the terminal’s **‹ Board** control, preserving the loaded board.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `mobile-pwa` — Projects tab wide-layout session join and return.

## Impact

Web SPA/PWA Projects board and its service-worker shell cache.

## Non-goals

- TUI and macOS session presentation. The trigger is in the web Projects board header and uses the existing task API.
- Rail session joins and cross-launch view restoration.
