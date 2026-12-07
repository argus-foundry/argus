# Wire item keys on the task view board

## Why

The always-present board in the task view has its own key handler, which covers browsing, picks, Start it and Decide only. `x`, `d`, `r`, `c`, `j`/`k` and read-on-expand are silently dropped even with the board focused, and its one-row footer never mentions them.

## What Changes

- The task board and the coordinator board share one item-key handler, so a focused task board clears, defers, replies, copies, starts, marks read and moves the same way.
- Reply on the task board pastes the item prefix into the task agent's composer and focuses the terminal.
- Both board footers wrap onto extra rows instead of dropping hints. An unfocused task board says how to focus it.
- The status bar lists the board keys while the task board has focus.
- Mutations from the task board update the panel as soon as the board feed publishes.

## Non-Goals

- Web Decide and the macOS board use buttons and their own controls and do not have this bug.
