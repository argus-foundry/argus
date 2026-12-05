## Context

`Daemon.Serve` always calls `startBoardWith`, then `migrateBoardOnStartup`, then `board.ForServer`, which returns an "unavailable" store on any startup error. Every consumer already degrades on `board.ErrBoardUnavailable`.

## Decisions

### D1. Disabled is a sentinel that wraps unavailable

`board.ErrBoardDisabled` wraps `board.ErrBoardUnavailable`. Existing degrade paths (archive guard, rail unread, REST write mapping) keep working with no edits; consumers that can say more check for the disabled sentinel first. A `Disabled(db)` store is the unavailable store with a `disabled` flag; `IsDisabled(store)` lets background loops skip work.

### D2. Config shape

`Enabled *bool` plus `BoardEnabled()`. A bare `BoardConfig{}` built in code (tests, helpers) means on, so only an explicit `enabled = false` disables.

### D3. Daemon

When disabled, `Serve` skips the listener and the migration entirely (so no `~/.argus/takk` and no `board_migration` row), sets the startup error to `ErrBoardDisabled` and logs `[board] disabled in config`. `ForServer` also checks the flag, so any caller gets the disabled store. The REST server gets `SetBoardDisabled(true)` and an empty Takk endpoint even when `[board] url` is set. The notice watcher, the Hera notice delivery tick and the task-evidence poller skip a disabled store.

### D4. REST

`takkDecideMiddleware` answers every board route (`/api/hera/.../board*`, `/decide*`, `/settings*`, `/api/v1/*`) with 503 `board_disabled` before routing; `/decide` and `/settings` pages get a short HTML explanation. Roster and bridge responses omit `board_unavailable` for a disabled board. `GET /api/settings` gains `board.enabled`.

### D5. MCP and error text

Board tool errors carry `ErrBoardDisabled`'s text: `board unavailable: disabled in config ([board] enabled = false)`. The store does not wrap or log the sentinel per call.

### D6. TUI and web

The TUI does not start the Takk feed (it would reread the migration marker every second forever), reads no items, and the Hera page, task board and Settings row show "Board disabled ([board] enabled = false)". The web Settings button is disabled with the reason and the Decide badge shows `off`.
