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

### Requirement: Board settings page backed by Argus

When the daemon hosts the embedded Takk, it SHALL mount Takk's Settings page with an Argus-implemented backend exposing exactly three fields: `theme` (choice), `human_name` (text) and `port` (integer). The page owner SHALL be the board's human principal. The effective value of each field SHALL be `config.toml [board]` if defined, else the Settings kv value (`board.theme`, `board.human_name`, `board.port`), else the default. A field defined in `config.toml` SHALL be reported `unavailable` with the reason and SHALL reject updates. Validation: theme must be accepted by Takk; display name trimmed 1 to 256 characters with no control characters; port 1024 to 65535 and different from the REST and MCP ports. When `[board] url` selects an external board, no backend SHALL be mounted.

#### Scenario: Read effective values and sources

- **WHEN** the owner's session reads the settings view with `[board] port = 7800` in config.toml and no other board config
- **THEN** `port` is 7800 and `unavailable`, `theme` and `human_name` carry their defaults and are editable

#### Scenario: Invalid value rejected

- **WHEN** a PATCH sets `port` to 80
- **THEN** the response is 400 naming the range and nothing is stored

#### Scenario: config.toml-defined field rejects updates

- **WHEN** a PATCH sets `theme` while `config.toml [board] theme` is defined
- **THEN** the response is 400 stating the key is set in config.toml and nothing changes

#### Scenario: External board mounts no backend

- **WHEN** `[board] url` is set
- **THEN** the daemon mounts no Argus settings backend

### Requirement: Theme and display name apply live, port needs a restart

A PATCH that changes `theme` or `human_name` SHALL store the value and apply it to the running Takk within the same request (`SetTheme`; principal bootstrap with the saved administrator token). If the live apply fails, the stored value SHALL be rolled back and the request SHALL fail. A PATCH that changes `port` SHALL store it only; the running listener SHALL NOT move. While the effective port differs from the running listener's port, the view SHALL set `restart_pending` on the field and a `restart_message` and `restart_command`. The daemon SHALL never restart itself for this.

#### Scenario: Theme applies without restart

- **WHEN** the owner PATCHes `theme` to `ink`
- **THEN** the next Decide page load carries `ink` and the daemon did not restart

#### Scenario: Display name applies without restart

- **WHEN** the owner PATCHes `human_name` to "Aaron N."
- **THEN** the human principal's display name on the board is "Aaron N."

#### Scenario: Failed live apply rolls back

- **WHEN** applying a PATCHed theme to Takk fails
- **THEN** the kv value is unchanged and the response is an error

#### Scenario: Port edit shows restart notice

- **WHEN** the owner PATCHes `port` to 7800 while the board listens on 7746
- **THEN** the listener stays on 7746 and the next view reports `restart_pending` with a restart message and command

### Requirement: Settings routes through the Decide proxy

The Argus Decide proxy SHALL allow `GET` and `HEAD` for `/settings`, `/settings/settings.js` and `/settings/settings.css`, and `GET` and `PATCH` for `/api/v1/settings`, under the same exact-path matching, `no-store` and no-referrer headers, human-session auth and trusted-origin handling (including Tailscale) as `/decide`. It SHALL NOT allow `DELETE /api/v1/settings/themes/*`, and SHALL NOT allow other methods on these paths.

#### Scenario: Settings reachable over Tailscale like Decide

- **WHEN** a browser holding a Decide session opens `/settings` through the Tailscale origin
- **THEN** the page loads and its data calls pass the origin and CSRF checks

#### Scenario: Theme deletion route stays closed

- **WHEN** a client sends `DELETE /api/v1/settings/themes/foo` through Argus
- **THEN** the response is 404

#### Scenario: Gear link appears

- **WHEN** the embedded Takk serves the Decide page through Argus
- **THEN** the page includes its Settings gear link
