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

**Display name:** Takk v0.8.1 owns it. The Settings page has a Takk-owned `display_name` field, and while the page is enabled `Bootstrap` keeps a saved name and ignores `HumanName`, so Argus keeps passing `[board] human_name` at every start purely as the seed. Argus does not mirror or store it.

### D2. Argus-owned setting: the port

The embedded listener is Argus's. The port is the one setting Argus owns, shown on Takk's page as a host field. Storage: the existing `config.toml [board] port` plus a SQLite kv fallback `board.port` (precedence default < kv < config.toml, like other Argus settings), so the page can write it. A value defined in `config.toml` is shown `unavailable` ("Set in ~/.argus/config.toml"). Validation: 1024 to 65535, not equal to the REST or MCP port. A change is persisted only; while the effective port differs from the running listener port the field reports `restart_pending` and the view carries a `restart_message` that names `launchctl kickstart -k gui/$(id -u)/com.drn.argus.daemon` (never `argus daemon restart`: it runs the daemon in the foreground and launchd will not respawn it) (Takk v0.8.0's host view has no separate command field). Argus never restarts the daemon. Takk v0.8.0 ships the hook (`embed.HostSettings`, key prefix `host.`), so the field is `host.port`; its `Unavailable` text carries the config.toml reason and its `RestartMessage` the restart note.

### D3. Proxy and auth

`takkDecideRoute` additionally allows `GET|HEAD /settings`, `/settings/settings.js`, `/settings/settings.css` and `GET|PATCH /api/v1/settings`. It does NOT allow `DELETE /api/v1/settings/themes/*` (embedded Takk has no theme installer, so the page needs nothing from it). The paths join the existing `/decide` middleware branch: same exact-path matching, `no-store`, no-referrer, human-session auth and trusted-origin / Tailscale handling. The web SPA uses `/` hash views and REST `/api/settings`, so `/settings` does not collide.

### D4. External board

With `[board] url` set, no embedded Takk exists and Argus enables no page or host field. The proxy still allows the Settings routes, so the external board's own page answers.

### D5. Argus surfaces

The TUI Settings Board category gets one info row ("Board settings: open the board and use the gear") whose detail shows the configured port and the restart note; a `--remote` client omits the port, since it cannot see the daemon's `[board]` config. The web SPA Settings gets a "Board settings" button reusing the existing Decide launcher. No new TUI keys, so no keymap change. macOS is a named follow-up.

## Risks

- Takk v0.8.1 is the pinned release this change targets (v0.8.0 would let a restart overwrite a saved display name).
- Port is stored in a kv/config path that the daemon reads at startup only, which is why the change needs a restart.
