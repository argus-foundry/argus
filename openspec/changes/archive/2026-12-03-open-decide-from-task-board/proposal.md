## Why

The Tasks board display preference chooses where the board appears. Users also need a way to turn off the board panel across Tasks views and a direct way to open Decide from a focused board.

## What changes

- Add an on-by-default Tasks board toggle under Settings → Appearance.
- Apply changes immediately and retain the separately chosen display mode.
- Use the coordinator board's existing `o` binding to open Decide from a focused Tasks board.

## Capabilities

### New capabilities

### Modified capabilities

- `agent-view` — Add the Tasks board toggle and make Decide available from the focused panel.

## Impact

The change is limited to TUI Settings and the Tasks agent layout. Web and macOS have no equivalent TUI panel preference.
