## ADDED Requirements

### Requirement: Settings expose board theme, display name and port

`GET /api/settings` SHALL include a `board` object with `theme`, `human_name`, `port`, `theme_options`, per-key `sources`, `external`, `running_port` and `restart_required`. `PUT /api/settings` SHALL accept `board` with optional `theme`, `human_name` and `port`, validate them (known theme, 1 to 256 character display name without control characters, port 1024 to 65535 distinct from the API and MCP ports), store them, signal the daemon's board reconciler, and answer 400 with the reason on invalid input. A key defined in `config.toml` SHALL be rejected with 409 and a read-only reason.

#### Scenario: Read board settings

- **WHEN** a client calls `GET /api/settings`
- **THEN** the response carries `board.theme`, `board.human_name`, `board.port` and `board.sources`

#### Scenario: Update theme

- **WHEN** a client sends `PUT /api/settings` with `{"board":{"theme":"ink"}}`
- **THEN** the response is 200, `board.theme` is `ink`, and the reconciler is signaled

#### Scenario: Invalid value

- **WHEN** a client sends `{"board":{"theme":"nope"}}`
- **THEN** the response is 400 naming the unknown theme and nothing is stored

#### Scenario: config.toml-defined key

- **WHEN** `config.toml` defines `[board] port` and a client sends a new port
- **THEN** the response is 409 stating the key is read-only
