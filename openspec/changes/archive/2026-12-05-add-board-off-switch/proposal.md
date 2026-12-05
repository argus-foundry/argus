## Why

Takk stays built into Argus, but a user must be able to run Argus without a board at all: no loopback listener, no migration, no `~/.argus/takk` directory, and no board outage markers on every surface. Today the embedded board always starts, and the only way to see "no board" is a startup failure that reads as an outage.

## What Changes

- Add `[board] enabled` (config.toml, default `true`). When `false` the daemon does not start the embedded Takk listener, does not run the startup migration and does not create or touch `~/.argus/takk`.
- `enabled = false` wins over `[board] url`: no board of any kind, embedded or external.
- Boards report a distinct **disabled** state (`board.ErrBoardDisabled`), not an outage. It also satisfies `errors.Is(err, board.ErrBoardUnavailable)`, so every existing degrade path still works.
- Every consumer says so: MCP board tools return a clear "disabled in config" error; REST board routes and the Decide/Settings proxy answer 503 with code `board_disabled` (a short page for `/decide` and `/settings`); the TUI board panes, Board settings row and Hera rail show "Board disabled ([board] enabled = false)"; the web Board settings button is disabled with the reason, and the Decide entry shows `off`; `argus doctor` reports DISABLED.
- Nothing retries, spams logs or lights unread markers: the notice watcher, task-evidence poller and TUI feed idle.
- One startup line: `[board] disabled in config`.
- Documentation: a Board guide (`docs/board.md`) and README reference updates.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `board-service`: the off switch and the disabled state.
- `settings-view`: the Board category reports a disabled board.

## Impact

Code: `internal/config/board.go`, `internal/board` (store, notices), `internal/daemon` (daemon.go, board.go), `internal/api` (decisions_takk.go, settings.go, hera.go, bridge_ui.go, hera_board_mutate.go, static index.html + `SW_VERSION`), `internal/mcp/hera_board.go`, `internal/tui` (board_store.go, task_board.go, resident.go, settings_board.go, heraboard.go, hera/*), `internal/doctor/board.go`.

## Non-Goals (named follow-ups)

- **Native macOS** already has a named follow-up to render `board_unavailable`; that follow-up now also covers `board_disabled` (the REST responses and roster omit the outage flag when disabled, so macOS shows no outage marker, but it has no explicit "Board disabled" text yet).
- Remote TUI (`--remote`) cannot see the daemon's `[board]` config; it shows whatever the REST API reports.
- Toggling the board live: `enabled` is read at daemon start, so a change needs a daemon restart.
- No Settings UI toggle: `enabled` is config.toml-only.
