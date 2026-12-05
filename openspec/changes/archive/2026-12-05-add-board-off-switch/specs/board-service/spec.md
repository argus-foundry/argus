## ADDED Requirements

### Requirement: Board off switch

`[board] enabled` in `config.toml` SHALL default to `true`. When it is `false` the daemon SHALL NOT start the embedded Takk listener, SHALL NOT run the startup migration and SHALL NOT create or touch `~/.argus/takk`, even when `[board] url` is set. The daemon SHALL log `[board] disabled in config` at startup. Non-board Argus features SHALL keep working.

#### Scenario: Disabled daemon starts no board

- **WHEN** the daemon starts with `[board] enabled = false`
- **THEN** no listener is started, no migration row is written and `~/.argus/takk` does not exist

#### Scenario: Disabled beats an external board

- **WHEN** `[board] enabled = false` and `[board] url` is set
- **THEN** the daemon connects to no board and Decide is not proxied

### Requirement: Disabled board state

A disabled board SHALL be reported as a distinct state, never as an outage. Board reads and writes SHALL fail with an error that names `[board] enabled = false` and still satisfies the board-unavailable check. MCP board tools SHALL return that error. REST board, Decide, Settings and `/api/v1` routes SHALL answer `503` with code `board_disabled` (a short explanatory page for `/decide` and `/settings`). Roster and bridge responses SHALL NOT set `board_unavailable` for a disabled board. The TUI and web SHALL show "Board disabled ([board] enabled = false)" instead of an outage or stale message, raise no unread or unavailable markers, and background board loops (notice drain, task-evidence poll, TUI feed) SHALL idle without logging per tick.

#### Scenario: MCP tool on a disabled board

- **WHEN** a coordinator calls `hera_board_list` while the board is disabled
- **THEN** the tool returns an error saying the board is disabled in config

#### Scenario: REST route on a disabled board

- **WHEN** a client calls a board route while the board is disabled
- **THEN** the response is `503` with code `board_disabled` and the explanation

#### Scenario: TUI shows disabled, not an outage

- **WHEN** the TUI runs against a config with the board disabled
- **THEN** no board feed starts, the board pane reads "Board disabled ([board] enabled = false)" and the rail shows no board-unavailable marker
