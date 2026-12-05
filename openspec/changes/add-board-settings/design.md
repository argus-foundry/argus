## Context

Verified against Takk v0.7.0 source:

- `cmd/takk/serve.go` mounts Settings with `api.MountSettings(mux, service, owner, backend, appearance)`. `internal/api` is a Go `internal` package and `embed` re-exports only `Server`, `Options`, `Settings`, `BootstrapOptions`, so embedded hosts cannot mount it.
- The Decide page shows its gear link only when `GET /settings` is registered on the same mux (checked per request in `mountPageAssets`).
- The page: `GET /settings` (HTML), `GET /settings/settings.js`, `GET /settings/settings.css`; data: `GET` and `PATCH /api/v1/settings` (plus `DELETE /api/v1/settings/themes/{theme}`). All data routes require a human browser session cookie, CSRF and Origin checks, and `session.PrincipalID == owner && CanRespond`.
- `SettingField` supports types `text`, `integer`, `boolean`, `choice`, `list`; per-field `unavailable` (disables the input and shows the reason), `requires_restart`, `restart_pending`; the view has `restart_message` and `restart_command` (the banner shows when `restart_command` is set). A field keyed `theme` gets its options filled with the built-ins, `System` and installed custom themes.
- `embed.Server.SetTheme` persists to `<dataDir>/config.toml` (re-read on every page load); `Bootstrap` is idempotent and updates the human's `display_name`.
- Argus mints human sessions for `argus-human` through Decide tickets, so that principal is the page's owner.

## Decision (made by Aaron): reuse Takk's Settings page (option A)

Alternatives considered and set aside:

- **B. Board category in Argus's own Settings** (TUI + REST + web, no Takk change). Ships without a Takk release, but duplicates Takk's theme list and cannot offer custom themes. Not chosen.
- **C. config.toml only.** Not acceptable, it is the hand-editing the request wants gone.

Cost of A accepted: Takk PR + v0.8.0 release (spec: `takk-embed-settings.md`), then an Argus pin bump.

## Argus side

### D1. Argus is the source of truth

Effective value = `config.toml [board]` key if set, else SQLite kv, else default. The backend's `Read` reports each field with `value` = effective, and `unavailable` = "Set in ~/.argus/config.toml. Edit it there." when config.toml defines it. `Update` on such a key is rejected (`ErrInvalid`, 400).

### D2. Fields

| key | type | group | notes |
|---|---|---|---|
| `theme` | `choice` | Appearance | Takk fills options. Update validates through `Server.SetTheme` (unknown id returns `ErrInvalid`). |
| `human_name` | `text` | Identity | trimmed, 1 to 256 chars, no control characters. |
| `port` | `integer` | Listener | 1024 to 65535, not equal to the API or MCP port. `requires_restart`; `restart_pending` while effective != running listener port. |

The view sets `restart_message` ("Restart the Argus daemon to apply the new board port.") and `restart_command` (`argus daemon restart`) only while a port change is pending.

### D3. Apply path

`Update` runs in the daemon: validate, write the kv row, then apply live: theme via `Server.SetTheme`, name via `Bootstrap` with the saved token and new `HumanName`. If the live apply fails, the kv write is rolled back and the error returned, so storage and the running board cannot diverge. `Read` and daemon start run the same `reconcile` (effective theme/name vs the running Takk) so a hand edit to `config.toml` is picked up on the next page load or restart. Port is persisted only. No periodic tick.

### D4. Startup precedence flip

At startup after Takk opens, reconcile applies a non-empty valid effective theme with `SetTheme`, overriding a Takk-saved theme. Empty effective theme (never chosen anywhere) leaves Takk's saved theme or default alone. An unknown config.toml theme is logged and skipped.

### D5. Proxy and auth

`takkDecideRoute` additionally allows `GET|HEAD /settings`, `/settings/settings.js`, `/settings/settings.css`, `GET|PATCH /api/v1/settings`. It does NOT allow `DELETE /api/v1/settings/themes/*` (embedded Takk has no theme installer). The `/settings` paths join the existing `/decide` middleware branch, so they get the same `no-store`, no-referrer, exact-path matching and Tailscale origin handling (`TrustedOrigins` / forwarded headers) as Decide. The web SPA uses `/` hash views and the REST `/api/settings`, so `/settings` does not collide.

### D6. External board

With `[board] url` set, the daemon starts no embedded Takk and mounts no backend. The allowlist still passes the Settings routes, so the external board's own Settings page (if it runs one) answers. Argus fields are N/A there.

### D7. TUI and web

No field duplication. TUI Settings gets a Board category with one info row naming where board settings live (the gear in Decide) plus the effective port and restart notice; web Settings gets a "Board settings" button that reuses the existing Decide launcher. No new TUI keys, so no keymap change.

## Risks

- **Blocked on Takk release.** Mitigation: exact Takk API is specified now so the Takk worker and this change agree.
- Flipping precedence rewrites Takk's saved theme at daemon start. Accepted: the embedded page had no picker, so no deliberate Takk-saved choice exists.
- `SettingsBackend` needs the `Server` (for `SetTheme`) but is passed to `embed.New` before the `Server` exists. The Argus backend holds a late-bound `*embed.Server` set right after `New` returns; calls before that return a transient error (the page cannot be requested before the listener starts).
- Rollback-on-apply-failure ordering is covered by a fake-applier test.
