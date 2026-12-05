## MODIFIED Requirements

### Requirement: Board theme

The daemon SHALL treat the effective Argus board theme as authoritative for the embedded Takk. The effective theme is `config.toml [board] theme` if defined, else the Settings value `board.theme`, else empty. When the effective theme is non-empty and valid, the daemon SHALL write it to Takk (`SetTheme`) at startup and whenever it changes, so a theme previously saved in Takk's data directory no longer takes precedence. An empty effective theme SHALL leave Takk's saved theme or its default untouched. An unknown value SHALL be logged and not applied.

#### Scenario: Argus theme overrides a stale Takk-saved theme

- **WHEN** Takk's data directory holds a saved theme `terminal` and the effective Argus theme is `ink`
- **THEN** after daemon start the served Decide page carries `ink` and Takk's saved theme is `ink`

#### Scenario: Empty effective theme leaves Takk alone

- **WHEN** no Argus source sets a board theme and Takk has a saved theme
- **THEN** Takk's saved theme is unchanged

#### Scenario: Unknown theme is not applied

- **WHEN** `config.toml [board] theme` holds an unrecognized id
- **THEN** the daemon logs it and Takk's theme is unchanged

## ADDED Requirements

### Requirement: Live board settings reconciliation

The daemon SHALL run a board-settings reconciler that compares the effective board theme and human display name against the values last applied and applies differences to the running embedded Takk without a restart: theme via `SetTheme`, display name via the idempotent principal bootstrap with the saved administrator token. The reconciler SHALL run once at startup, on a periodic tick, and immediately when the REST settings handler signals a change. A failed apply SHALL be logged with a `[board-settings]` prefix and retried on the next tick. It SHALL do nothing when `[board] url` selects an external board.

#### Scenario: Theme change applies live

- **WHEN** the Settings theme changes from `prism` to `ink` while the daemon runs
- **THEN** the next Decide page load carries `ink` and the daemon did not restart

#### Scenario: Display name change applies live

- **WHEN** the Settings display name changes to "Aaron N."
- **THEN** the human principal's display name on the board becomes "Aaron N." without a restart

#### Scenario: Failed apply retries

- **WHEN** applying a theme fails once
- **THEN** the failure is logged and the next tick applies it

### Requirement: Board port change is restart-required

The effective board port is `config.toml [board] port` if defined, else the Settings value `board.port`, else the default. The daemon SHALL NOT re-bind the embedded listener while running. The settings surfaces SHALL report `restart_required` when the effective port differs from the running listener's port.

#### Scenario: Port edit does not move the listener

- **WHEN** the port setting changes while the board listens on 7746
- **THEN** the listener stays on 7746 and the settings report `restart_required` true

#### Scenario: Restart applies it

- **WHEN** the daemon restarts after the port setting changed
- **THEN** the embedded Takk listens on the new port
