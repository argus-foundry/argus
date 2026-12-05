## 0. Takk release (separate project)

- [ ] 0.1 Takk worker implements `takk-embed-settings.md` and cuts the release (v0.8.0 or whatever its RELEASE.md says). **Argus tasks below start only after it is out.**

## 1. Pin

- [ ] 1.1 `make takk-bump VERSION=<release>`; verify the build loads Decide assets and opens the board DB

## 2. Port (only if the release supports host fields)

- [ ] 2.1 kv `board.port` loaded into `cfg.Board.Port` before the config.toml overlay (tests: default < kv < toml); `FileLoader` accessor for whether config.toml defines it
- [ ] 2.2 Validator (range, collision with REST and MCP ports) and host-field Read/Update: `unavailable` for toml, kv write, `restart_pending` + restart message/command, running-port accessor
- [ ] 2.3 Tests: precedence, invalid, toml-locked, restart_pending; no real daemon, `t.TempDir()` HOME

## 3. Daemon

- [ ] 3.1 Enable the embedded Settings option with owner `argus-human`; external board enables nothing
- [ ] 3.2 Resolve the display-name overwrite on restart with 10c (design D1 open item); test the chosen behavior
- [ ] 3.3 Tests: gear link in Decide HTML, `/settings` loads for a session

## 4. Proxy

- [ ] 4.1 Extend `takkDecideRoute` and the middleware branch for `/settings*` and `/api/v1/settings` (GET/HEAD/PATCH only)
- [ ] 4.2 Tests: allowed/denied method+path matrix, DELETE themes 404, trailing-slash and encoded-path rejection, Tailscale origin PATCH passes
- [ ] 4.3 End-to-end test against a real embedded Takk behind the proxy: page loads, a PATCH changes the Decide page theme

## 5. TUI and web

- [ ] 5.1 TUI Board category with the pointer row (effective port + restart notice); settings render test
- [ ] 5.2 Web Settings "Board settings" button reusing the Decide launcher; bump `SW_VERSION` in `internal/api/static/sw.js`

## 6. Close-out

- [ ] 6.1 README reference (config keys, routes), gotchas entry in `context/knowledge/gotchas/board-service.md` (precedence flip, late-bound server, no DELETE route, restart-required port)
- [ ] 6.2 `make pre-pr` green; `/ralph-review add-board-settings`; archive the change in the PR
