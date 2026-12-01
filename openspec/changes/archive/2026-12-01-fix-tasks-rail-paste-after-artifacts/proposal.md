## Why

Closing the artifact browser from a Tasks rail terminal leaves the task's pane visible but assigns tview focus to the task list. Ordinary keystrokes still reach the agent through global input capture. Bracketed paste follows the focused widget instead, so it can silently drop a URL or other text.

## What Changes

- Restore the Tasks rail's focus routing when the artifact browser closes.
- Keep terminal input on the selected session when the browser was opened from its terminal. Keep rail navigation and filtering available when the browser was opened from the task list.

## Impact

The change applies to the local and remote TUI. The web and macOS clients own their focus routing independently. The REST contract is unaffected.
