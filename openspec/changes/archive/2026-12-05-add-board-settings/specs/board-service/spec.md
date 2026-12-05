## ADDED Requirements

### Requirement: Takk owns board settings

The daemon SHALL NOT mirror, override or reconcile Takk-owned settings (theme, display name and any other setting Takk's Settings page stores in its data directory). `[board] theme` SHALL remain only the initial default and a theme saved by Takk SHALL win. The one setting Argus owns is the board listener port.

#### Scenario: Saved display name survives a daemon restart

- **WHEN** the owner saves a Display name on Takk's Settings page and the daemon restarts with `[board] human_name` set
- **THEN** the board keeps the saved name and `[board] human_name` only seeds a board that has none

#### Scenario: Takk-saved theme persists across restarts

- **WHEN** the user selects a theme on Takk's Settings page and the daemon restarts
- **THEN** the board keeps that theme regardless of `[board] theme`

### Requirement: Embedded board Settings page

When the daemon hosts the embedded Takk, it SHALL enable Takk's Settings page with the human principal `argus-human` as owner. When `[board] url` selects an external board, it SHALL enable no page.

#### Scenario: Gear link appears in the embedded Decide page

- **WHEN** the embedded Takk serves the Decide page through Argus
- **THEN** the page includes its Settings gear link and `/settings` loads for a Decide session

#### Scenario: External board enables no page

- **WHEN** `[board] url` is set
- **THEN** the daemon enables no embedded Settings page

### Requirement: Board port is a restart-required host setting

The effective board port SHALL be `config.toml [board] port` if defined, else the Settings kv value `board.port`, else the default. The port SHALL appear on Takk's Settings page as a host-supplied field: validated to 1024 to 65535 and different from the REST and MCP ports, reported `unavailable` with the reason when defined in `config.toml`, persisted without moving the running listener, and reported `restart_pending` with a restart message naming `launchctl kickstart -k gui/$(id -u)/com.drn.argus.daemon` (never `argus daemon restart`, which runs the daemon in the foreground and launchd will not respawn it) while it differs from the running listener's port. The daemon SHALL never restart itself for a port change.

#### Scenario: Port edit does not move the listener

- **WHEN** the owner changes the port to 7800 while the board listens on 7746
- **THEN** the listener stays on 7746 and the next view reports the port restart-pending with that restart message

#### Scenario: Invalid port rejected

- **WHEN** the owner submits port 80
- **THEN** the page shows an out-of-range error and nothing is stored

#### Scenario: config.toml-defined port is read-only

- **WHEN** `config.toml [board] port` is defined
- **THEN** the port field is reported `unavailable` and rejects updates

### Requirement: Settings routes through the Decide proxy

The Argus Decide proxy SHALL allow `GET` and `HEAD` for `/settings`, `/settings/settings.js` and `/settings/settings.css`, and `GET` and `PATCH` for `/api/v1/settings`, under the same exact-path matching, `no-store` and no-referrer headers, human-session auth and trusted-origin handling (including Tailscale) as `/decide`, and SHALL NOT allow other methods on these paths or `DELETE /api/v1/settings/themes/*`.

#### Scenario: Settings reachable over Tailscale like Decide

- **WHEN** a browser holding a Decide session opens `/settings` through the Tailscale origin
- **THEN** the page loads and its data calls pass the origin and CSRF checks

#### Scenario: Theme deletion route stays closed

- **WHEN** a client sends `DELETE /api/v1/settings/themes/foo` through Argus
- **THEN** the response is 404
