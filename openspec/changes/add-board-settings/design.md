## Context

Verified against Takk v0.7.0 source:

- `cmd/takk/serve.go` mounts the Settings page with `api.MountSettings(mux, service, owner, backend, appearance)`. `internal/api` is a Go `internal` package; `embed` re-exports only `Server`, `Options`, `Settings`, `BootstrapOptions`. Embedded mode mounts no settings, so the Decide page's gear link never appears.
- `embed.Server` already exposes `Theme()` and `SetTheme(id)`. `SetTheme` persists to `<dataDir>/config.toml`, which Takk re-reads on every page load, so a theme change is live for the next page load.
- `embed.Server.Bootstrap` is idempotent and runs `UPDATE principals SET display_name=?` for the human, so the display name can be changed live with the saved administrator token (Argus's existing `bootstrapBoard` already calls it every start).
- The listener is owned by Argus (`startBoard`); a port change needs a re-bind.
- Argus Settings precedence today: `DefaultConfig() < SQLite config kv < config.toml`. `Config.Board` is `json:"-"` and read only from config.toml, so it has no DB layer yet.

## Goals

Change theme, display name and port from a UI. Name which source of truth wins. Say what is live and what needs a restart.

## Options considered

### A. Reuse Takk's Settings page through embed

Needs a **Takk PR + release**: export `MountSettings`/`SettingsBackend`/`SettingsView` from `embed`, add an Argus `SettingsBackend`, bump the pin, extend `takkDecideRoute` for `/settings`, `/settings/*.js|css` and `PATCH /api/.../settings`, and make Takk's owner-only browser-session check work through Argus's minted Decide links. Upside: Takk's richer theme preview and custom-theme management for free. Downsides: two release trains for three fields; Takk's field registry is shaped for the standalone service (data dir, ports, restart commands) so we would hide most of it; the TUI and macOS would still need their own rows for parity; and theme/name would live behind a Takk page while port lives in Argus config, a split brain.

### B. Board category in Argus Settings (chosen)

TUI + REST + web SPA, no Takk change. Downsides: the built-in theme list is duplicated in Argus (D4), and Takk's custom themes are not selectable here.

### C. Document `[board]` in config.toml only (status quo)

Zero code, but the user's request is explicitly no hand-editing.

## Decisions

### D1. Argus is the source of truth

Effective value = `config.toml [board]` key if set, else SQLite kv, else default. The Settings row marks each value's source (`default`, `settings`, `config.toml`) and is read-only when `config.toml` defines it, exactly like the accounts rows.

### D2. One apply path: a daemon board-settings reconciler

The TUI writes SQLite directly (as every other setting does), REST writes SQLite then nudges, and the daemon runs a small reconciler (5s tick plus an immediate nudge) that compares the effective config (`db.Config()`, already cached on file mtime) to the last applied values and applies the difference:

- **Theme:** `takk.SetTheme(effective)` when it differs from `takk.Theme()`. Takk's file then always equals Argus's effective theme. At daemon start the same reconcile runs once, which is the deliberate precedence flip: a stale Takk-saved theme no longer beats Argus. An empty effective theme (never chosen anywhere) does nothing and leaves Takk's own saved value or its default.
- **Display name:** re-run `Bootstrap` with the saved token and the new `HumanName`.
- **Port:** not applied live. The row compares the effective port to the running listener's port and shows "restart the daemon to apply" while they differ. Nothing restarts the daemon automatically.

This also picks up hand edits to `config.toml` live, consistent with the existing mtime live-reload. Failures are logged with a `[board-settings]` prefix and retried next tick; they never crash the daemon. Rejected: a new TUI-to-daemon RPC (adds a protocol surface for no benefit over a tick).

### D3. Validation

- Theme: one of the built-in IDs or `system`. Unknown value rejected on write (REST 400, TUI inline error); a hand-edited unknown value in config.toml is logged and skipped, not applied.
- Display name: trimmed, 1 to 256 characters, no control characters (Takk `validText`).
- Port: 1024 to 65535, and not equal to the REST (`api.http_port`) or MCP port. Free-port probing is not done (a conflict surfaces at the next daemon start as the existing "embedded Takk unavailable" warning).
- `[board] url` set (external Takk): the three rows render disabled with "external board in use; configure it there", since the embedded host and its listener do not exist.

### D4. Theme list is duplicated, with a drift test

Takk's built-ins live in an `internal` package. Argus keeps a constant list (`prism, sparse, bookish, springtime, ink, terminal, afterglow, brassworks, system`). A test fetches `/decide/themes.css` from a real embedded server and asserts every listed ID has a rule in it, so a Takk bump that renames or drops a theme fails CI. A Takk change to export the list (`embed.ThemeChoices()`) is a small optional follow-up, not needed now. Takk custom themes are not selectable from Argus in this version.

### D5. REST shape

`GET /api/settings` adds `board`: `{theme, human_name, port, theme_options:[{id,name}], sources:{theme,human_name,port}, external:bool, restart_required:bool, running_port:int}`. `PUT /api/settings` accepts `board:{theme?,human_name?,port?}` (pointers, partial update). Not in the sandbox section, so it stays under the normal API token rules.

## Risks

- Flipping precedence rewrites Takk's saved theme at daemon start. Accepted: single user, and 10a had just shipped with no UI to set a Takk theme, so no one has a deliberate Takk-saved choice to lose.
- Reconciler and `Bootstrap` concurrency: `Bootstrap` is transactional; the reconciler is the only caller after startup and runs on one goroutine.
- Race-free testing: reconciler gets an injectable clock/tick channel and a fake `boardApplier` interface (SetTheme, Theme, Bootstrap-name, listenPort).
