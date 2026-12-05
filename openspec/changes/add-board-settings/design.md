## Context

Verified against Takk v0.7.0 source:

- `api.MountSettings` (`internal/api`) is called only by `cmd/takk/serve.go`; `embed` re-exports no way to mount it.
- The Decide gear link shows only when `GET /settings` is registered on the mux.
- Page routes: `GET /settings`, `/settings/settings.js`, `/settings/settings.css`; data: `GET` and `PATCH /api/v1/settings`. Data routes need a human browser session (cookie, CSRF, Origin) whose principal is the owner and `CanRespond`. Argus mints sessions for `argus-human`.
- `SettingField` supports `unavailable`, `requires_restart`, `restart_pending`; the view supports `restart_message` and `restart_command`.
- Takk persists theme to `<dataDir>/config.toml` (`embed.Server.SetTheme`, re-read on each page load). `Bootstrap` re-applies the human display name.

## Decisions

### D1. Takk owns its settings (Aaron's rule)

Theme, display name and Takk's other settings are stored and applied by Takk in its data dir, as in standalone. Argus does not mirror, override or reconcile them. `[board] theme` stays an initial default only; a Takk-saved theme wins (the existing 10a requirement, untouched).

**Open item for 10c:** Argus's `bootstrapBoard` calls `Bootstrap` with `[board] human_name` on every start, and `Bootstrap` unconditionally updates the human's `display_name`. A display name the user edits on the Takk page would be overwritten at the next daemon restart. Resolution to agree with 10c: Takk's Settings page stores the display name itself and `Bootstrap`'s `HumanName` becomes first-run-only (or Argus passes the stored name back). Until then Argus must not claim the name is Takk-owned.

### D2. Argus-owned setting: the port

The embedded listener is Argus's. The port is the one setting Argus owns, shown on Takk's page as a host field when the Takk release supports host fields. Storage: the existing `config.toml [board] port` plus a SQLite kv fallback `board.port` (precedence default < kv < config.toml, like other Argus settings), so the page can write it. A value defined in `config.toml` is shown `unavailable` ("Set in ~/.argus/config.toml"). Validation: 1024 to 65535, not equal to the REST or MCP port. A change is persisted only; while the effective port differs from the running listener port the field reports `restart_pending` and the view carries `restart_message` and `restart_command` (`argus daemon restart`). Argus never restarts the daemon. If Takk ships no host-field hook, this decision is dropped and port stays config.toml-only.

### D3. Proxy and auth

`takkDecideRoute` additionally allows `GET|HEAD /settings`, `/settings/settings.js`, `/settings/settings.css` and `GET|PATCH /api/v1/settings`. It does NOT allow `DELETE /api/v1/settings/themes/*` (embedded Takk has no theme installer, so no need) unless 10c's release makes the page depend on it. The paths join the existing `/decide` middleware branch: same exact-path matching, `no-store`, no-referrer, human-session auth and trusted-origin / Tailscale handling. The web SPA uses `/` hash views and REST `/api/settings`, so `/settings` does not collide.

### D4. External board

With `[board] url` set, no embedded Takk exists and Argus enables no page or host field. The proxy still allows the Settings routes, so the external board's own page answers.

### D5. Argus surfaces

The TUI Settings Board category gets one info row ("Board settings: open the board in the browser and use the gear", plus the effective port and a restart notice when pending). The web SPA Settings gets a "Board settings" button reusing the existing Decide launcher. No new TUI keys, so no keymap change. macOS is a named follow-up.

## Risks

- Depends on the Takk release shape (option name, host-field hook, owner argument). This design is written to the shape 10c reports; update on receipt.
- Display-name overwrite on restart (D1 open item).
- Port is stored in a kv/config path that the daemon reads at startup only, which is why the change needs a restart.
