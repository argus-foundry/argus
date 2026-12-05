## Why

The board's cyan outline signals keyboard focus even when another pane receives input.

## What Changes

- Use the shared focused and unfocused pane styles for the board outline and title.
- Preserve the blue title count pill.

## Capabilities

### New Capabilities

### Modified Capabilities

- `agent-view` covers shared board presentation in Tasks and Hera.

## Impact

The change affects TUI rendering in the Tasks and Hera tabs. It has no REST surface impact, so web and macOS require no corresponding change.
