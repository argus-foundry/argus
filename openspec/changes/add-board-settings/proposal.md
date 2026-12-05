## Why

The embedded Takk board has settings (theme, the human's display name, listener port) but no way to change them short of hand-editing `~/.argus/config.toml`. Takk's own Settings page is only mounted when Takk runs standalone; the embedded Decide page has no theme picker, no theme route and no gear link, so today Argus has no theme UI at all.

## What Changes

- Add a **Board** category to Argus's own Settings (TUI, REST `/api/settings`, web SPA) with three rows: theme, display name, port.
- Argus becomes the source of truth for these three values. Precedence matches every other Argus setting: built-in default < Settings (SQLite kv `board.theme`, `board.human_name`, `board.port`) < `config.toml [board]`. A key set in `config.toml` shows read-only.
- Apply theme and display name **live**, with no daemon restart: a daemon-side board-settings reconciler pushes the effective values into the running Takk (`embed.Server.SetTheme`, and the idempotent `Bootstrap` that already updates the human's `display_name`). The port is **restart-required** and the row says so.
- **BREAKING (semantics of the 10a "Board theme" requirement):** Argus's effective theme now wins over a theme Takk saved in `~/.argus/takk/config.toml`; the reconciler writes the effective theme into Takk's file so the two cannot disagree. Before, a stale Takk-saved theme silently beat `[board] theme`.
- No Takk change is required.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `board-service`: Board theme precedence flips to Argus-wins; adds live reconciliation of theme and display name; port change is restart-required.
- `settings-view`: adds the Board category and its rows.
- `rest-api`: `GET/PUT /api/settings` gains a `board` section.

## Impact

- Code: `internal/config` (key constants, DB layer), `internal/db/config.go`, `internal/daemon/board.go` (+ reconciler), `internal/api/settings.go`, `internal/tui/settings*.go`, `internal/api/static/index.html` + `sw.js` (`SW_VERSION`), README reference tables, a gotchas entry.
- Takk pin unchanged (v0.7.0).
- Frontend parity: TUI and web ship here. **Named follow-ups (Non-Goals):** (1) native macOS Board controls (ArgusKit decodes `/api/settings` tolerantly, so the new field is ignored, not broken); (2) remote-TUI (`--remote`) Board rows via `apistore`; (3) a Takk-exported theme list/custom-theme editor (see design D4).

## Non-Goals

- Reusing or exposing Takk's standalone Settings page (design option A, rejected).
- Takk custom-theme authoring, board storage settings, token/credential handling.
- Restarting or reloading the daemon automatically for a port change.
