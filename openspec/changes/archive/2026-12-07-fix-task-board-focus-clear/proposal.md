## Why

The Tasks view's board stayed drawn as focused, with its focused footer, after focus moved to the Tasks rail, so two panels looked focused. Switching tasks, or leaving and re-entering the agent view, did the same. Clicking the Git panel left the board holding the keyboard, so `x` still cleared items.

The board's focused flag was copied from the app's focus state by one function that several focus transitions did not call.

## What Changes

- Every focus transition out of the task board or checklist clears its focused border, footer and keys.
- Clicking the Git panel while the board or checklist has focus returns the keyboard to the agent terminal.

## Capabilities

### Modified Capabilities

- `agent-view`: task board focus is dropped on every transition away from it.

## Impact

TUI only (`internal/tui`). The web app and macOS app have no Tasks view board panel.
