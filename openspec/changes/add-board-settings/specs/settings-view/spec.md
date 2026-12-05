## ADDED Requirements

### Requirement: Board category with theme, display name and port

Settings SHALL include a Board category with three rows: theme (choice among the built-in Takk themes and `system`), display name (inline text edit), and port (inline integer edit). Each row SHALL show its source (default, settings, or config.toml) and SHALL be read-only when `config.toml [board]` defines that key. Invalid input SHALL be rejected inline with the reason and the stored value left unchanged. The port row SHALL show a restart-required notice while the effective port differs from the running listener's. When `[board] url` selects an external board, the rows SHALL render disabled with an explanation.

#### Scenario: Pick a theme

- **WHEN** the user cycles the theme row to `ink` and confirms
- **THEN** `board.theme` is stored as `ink` and the row shows source "settings"

#### Scenario: config.toml wins and locks the row

- **WHEN** `config.toml [board] theme = "terminal"` is set
- **THEN** the theme row shows `terminal` marked "config.toml — read-only" and rejects edits

#### Scenario: Invalid port rejected inline

- **WHEN** the user enters port 80
- **THEN** the row shows an out-of-range error and the stored port is unchanged

#### Scenario: Port change shows restart notice

- **WHEN** the port is saved as 7800 while the listener runs on 7746
- **THEN** the row shows "restart the daemon to apply"

#### Scenario: External board disables rows

- **WHEN** `[board] url` is set
- **THEN** the three rows are disabled with "external board in use"
