## Why

The embedded Takk board has settings (theme, the human's display name, listener port) but no way to change them short of hand-editing `~/.argus/config.toml`. Takk ships a Settings page, but only the standalone CLI mounts it; the embedded Decide page has no theme picker, no theme route and no gear link. Aaron chose to reuse Takk's own Settings page, reached through Argus, so every board setting lives on one page.

## What Changes

- **Takk side (separate project, new release, spec in `takk-embed-settings.md`):** the `embed` package gains an option that mounts Takk's Settings page backed by a host-supplied `SettingsBackend`. This is a Takk PR plus a minor release (v0.8.0).
- **Argus side (this change, implemented after that release):** bump the Takk pin, implement an Argus `SettingsBackend` for three fields (theme, display name, port), mount it, and let Argus's Decide proxy pass `/settings`, its assets and `GET/PATCH /api/v1/settings` with the same human-session auth as `/decide`, including over Tailscale.
- Source of truth is Argus. Precedence matches every other Argus setting: built-in default < SQLite kv (`board.theme`, `board.human_name`, `board.port`) < `config.toml [board]`. A key defined in `config.toml` renders disabled on the page with the reason (Takk's per-field `unavailable`).
- Theme and display name apply **live** inside the PATCH call (`Server.SetTheme`, and the idempotent principal `Bootstrap`). The port is persisted and marked restart-required using Takk's `restart_pending`, `restart_message` and `restart_command`. Argus never restarts the daemon.
- **BREAKING (semantics of the 10a "Board theme" requirement):** Argus's effective theme now wins over a theme Takk saved in `~/.argus/takk/config.toml`; it is written into Takk's file at daemon start and on every change, so the two cannot disagree.
- With an external board (`[board] url`), Argus mounts no backend and its proxy passes `/settings` through to that board's own page.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `board-service`: theme precedence flips to Argus-wins; adds the Argus settings backend (fields, sources, live apply, restart-required port) and the Settings routes through the Decide proxy.
- `settings-view`: a Board category with one pointer row to the board's own Settings page.

## Impact

- **Blocked on** the Takk embed-settings release. Argus code starts only after it is out.
- Code (Argus, later): `go.mod` pin via `make takk-bump`, `internal/daemon/board.go` (+ a `boardsettings` backend), `internal/config` + `internal/db/config.go` (kv layer), `internal/api/decisions_takk.go` (allowlist), `internal/tui/settings*.go` (pointer row), `internal/api/static` + `sw.js` (`SW_VERSION`, web link), README, gotchas.

## Non-Goals (named follow-ups)

- **TUI and web do not duplicate the fields.** Each gets a pointer to the board's Settings page; no theme/name/port rows of their own.
- **Native macOS** has no Board settings control (follow-up: open the page from the macOS board surface).
- **Remote TUI (`--remote`)** gets the same pointer row only if its Settings shows the Board category; no field editing.
- **Deep link:** landing directly on `/settings` from a Decide ticket (today the user opens Decide, then the gear).
- Takk custom-theme authoring in Argus; board storage and credential settings.
- Auto-restarting the daemon for a port change.
