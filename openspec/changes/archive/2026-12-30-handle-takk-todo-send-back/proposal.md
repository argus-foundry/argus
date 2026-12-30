## Why

Takk v1.17.0 lets Aaron send a todo back, as he already can an action, and stops counting actions with a pending trigger in "items left". Argus only treats sent-back actions as not done: a bare `hera_board_resolve` would record a sent-back todo as done.

## What Changes

- A sent-back todo is treated exactly like a sent-back action: not started, not done, waiting on the agent, with Aaron's reason. Resolving it needs an explicit outcome.
- The TUI offers Send back on open, unstarted todos.
- Agent guidance, notices and recovery summaries name todos as well as actions.
- Argus's per-board item counts leave out sent-back todos and actions with a pending trigger. Those actions stay listed in their tab.
- Migration verification accepts Takk repinning open todos to the new todo kind version.
- Embedded Takk moves to v1.17.0 (tag pinned when released). This is a one-way board schema upgrade, covered by the existing rollback requirement.

## Capabilities

### New Capabilities

### Modified Capabilities

- `coordinator-board`: send back covers todos.
- `board-decision-page`: items left leaves out actions waiting on a trigger.
- `board-service`: upgrading a board keeps every todo usable.

## Impact

`internal/board`, `internal/db`, `internal/api`, `internal/tui`, `internal/mcp`, `internal/hera`, the builtin `hera` skill (supervisor spawn surface) and README. macOS and the web Inbox already render a sent-back item of any kind; they gain no Send back control, as today for actions.
