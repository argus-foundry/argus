## Why

The TUI board shipped its controls and layout before the approved terminal mockup’s card and tab styling. Task and coordinator boards need a shared visual treatment that works in character cells.

## What changes

- Add rounded cards, gradient badges, compact tabs, and an animated selected border.
- Style decision options and show recent completed items in the board.

## Capabilities

### Modified capabilities

- `agent-view` covers the shared presentation of task and coordinator boards.

## Impact

The terminal client uses the existing board data and keybindings. Decide on the web and the macOS board surfaces keep their own presentation.
