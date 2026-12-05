## 0. Takk release (separate project)

- [ ] 0.1 Takk worker implements `takk-embed-settings.md` and cuts the release (v0.8.0 or whatever its RELEASE.md says). **Argus tasks below start only after it is out.**

## 1. Pin

- [ ] 1.1 `make takk-bump VERSION=<release>`; verify the build loads Decide assets and opens the board DB

## 2. Config layer

- [ ] 2.1 kv constants `board.theme`, `board.human_name`, `board.port`, loaded into `cfg.Board` in `db.Config()` before the config.toml overlay (tests: default < kv < toml)
- [ ] 2.2 `FileLoader` accessor for which `[board]` keys config.toml defines
- [ ] 2.3 Validators for name and port (collision with REST and MCP ports); theme validated by Takk

## 3. Daemon backend

- [ ] 3.1 `SettingsBackend` implementation: Read (effective values, `unavailable` for toml keys, restart fields), Update (validate, kv write, live apply, rollback on failure)
- [ ] 3.2 Late-bound `*embed.Server`; mount via the new embed option with owner = human ID; external board mounts nothing
- [ ] 3.3 Startup reconcile (the precedence flip) and reconcile on Read; `[board-settings]` uxlog/slog lines
- [ ] 3.4 Running-port accessor for `restart_pending`
- [ ] 3.5 Tests with a fake applier: precedence, toml-locked reject, invalid values, rollback, restart_pending, startup flip, external no-mount; no real daemon, `t.TempDir()` HOME

## 4. Proxy

- [ ] 4.1 Extend `takkDecideRoute` and the middleware branch for `/settings*` and `/api/v1/settings` (GET/HEAD/PATCH only)
- [ ] 4.2 Tests: allowed/denied method+path matrix, DELETE themes 404, trailing-slash and encoded-path rejection, Tailscale origin PATCH passes
- [ ] 4.3 End-to-end test against a real embedded Takk behind the proxy: page loads, theme PATCH changes the Decide page theme, gear link present

## 5. TUI and web

- [ ] 5.1 TUI Board category with the pointer row (+ restart notice); settings render test
- [ ] 5.2 Web Settings "Board settings" button reusing the Decide launcher; bump `SW_VERSION` in `internal/api/static/sw.js`

## 6. Close-out

- [ ] 6.1 README reference (config keys, routes), gotchas entry in `context/knowledge/gotchas/board-service.md` (precedence flip, late-bound server, no DELETE route, restart-required port)
- [ ] 6.2 `make pre-pr` green; `/ralph-review add-board-settings`; archive the change in the PR
