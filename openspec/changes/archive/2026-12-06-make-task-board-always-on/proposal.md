## Why

The TUI task board is hard to find. It opens on its own only for tasks that already had a board when you entered them. On a plain task it stays hidden until you find "Toggle task board" in the command palette, and the default display preference hides it whenever the agent view is zoomed. Worse, posting the first item to a plain task's board hides the task from the Tasks list. Aaron wants the board to be a fixed part of every task's right rail whenever the Tasks board setting is on.

## What Changes

- **BREAKING**: Remove the per-task board toggle (`agent.task_board`) and the "Task board display" preference (`ui.task_board_display`). The Tasks board setting alone decides whether the board shows.
- With the Tasks board setting on, every task that can have a board shows it in the right rail at all times, including tasks with no board yet, which show an empty board without creating one.
- Zoomed (full-screen) agent view: the right rail is the board.
- Split agent view: the right rail's top half holds Git/GitHub and Workspace, and its bottom half holds the board.
- Tasks tab with the persistent task rail: when the board is visible, the right rail takes about 25% of the window width, wider than the Git-only rail.
- Fix: a plain task that posts its first board item stays in the Tasks list. Its private task board no longer makes it count as Hera-managed.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `agent-view`: the task board becomes always present when enabled, with fixed zoomed and split layouts. The display preference and per-task toggle are removed.
- `persistent-task-rail`: the right rail widens to about 25% of the window when the board is visible.
- `coordinator-board`: a task that owns a solo task board remains an ordinary task for the Tasks list, the hide-Hera-managed filter, and the jump switcher.

## Impact

- `internal/tui/task_board.go` (visibility and layout), `internal/tui/tasksrail.go`, `internal/tui/settings*.go`, `internal/tui/keymap` (remove `agent.task_board`), `internal/config` (drop `TaskBoardDisplay`), help and README keybinding tables.
- `internal/db/hera.go` `ManagedTaskIDs` and any other Tasks-list managed-set query: exclude solo task-board orchestrators.
- Web and macOS have no equivalent agent-view rail, so there is no client change. That gap is a Non-Goal in design.md.
