## Why

The TUI shows numbered decision options on its boards. Pressing the displayed number currently leaves the selected decision unanswered.

## What changes

- Answer an open, selected decision from a focused TUI board with keys `1`–`9`.
- Confirm successful answers in the status bar and show the shortcut in the footer when available.
- Show open-attention counts in board titles and use solid blue count pills, with space between tab labels and counts.
- Move resolved rows behind Show finished on each terminal board tab and remove the board context meter and status-bar chip.
- Identify the Plan pane by its own title and omit its empty-state authoring hint when it cannot fit.

## Capabilities

### Modified capabilities

- `coordinator-board` adds numbered answers and updates presentation and history in shared terminal boards.

## Impact

The shortcut uses the existing decision transaction. Web Decide and macOS keep their existing decision controls. Remote TUI availability follows the existing Decide launcher.
