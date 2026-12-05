## 0. Takk release (separate project)

- [x] 0.1 Takk worker 10c ships the embed Settings option and host fields and cuts the release. **Argus tasks below start only after it is out.**

## 1. Pin

- [x] 1.1 `make takk-bump VERSION=<release>`; verify the build loads Decide assets and opens the board DB

## 2. Port

- [x] 2.1 kv `board.port` loaded into `cfg.Board.Port` before the config.toml overlay (tests: default < kv < toml); `FileLoader` accessor for whether config.toml defines it
- [x] 2.2 Validator (range, collision with REST and MCP ports) and host-field Read/Update: `unavailable` for toml, kv write, `restart_pending` + restart message/command, running-port accessor
- [x] 2.3 Tests: precedence, invalid, toml-locked, restart_pending; no real daemon, `t.TempDir()` HOME

## 3. Daemon

- [x] 3.1 Enable the embedded Settings option with owner `argus-human`; external board enables nothing
- [x] 3.2 Display name stays config.toml-only (Takk v0.8.0 ships no name field; documented in the gotchas)
- [x] 3.3 Tests: gear link in Decide HTML, `/settings` loads for a session

## 4. Proxy

- [x] 4.1 Extend `takkDecideRoute` and the middleware branch for `/settings*` and `/api/v1/settings` (GET/HEAD/PATCH only)
- [x] 4.2 Tests: allowed/denied method+path matrix, DELETE themes 404, trailing-slash and encoded-path rejection, Tailscale origin PATCH passes
- [x] 4.3 End-to-end test against a real embedded Takk behind the proxy: page loads, a PATCH changes the Decide page theme

## 5. TUI and web

- [x] 5.1 TUI Board category with the pointer row (configured port + restart note); settings render tests
- [x] 5.2 Web Settings "Board settings" button reusing the Decide launcher; bump `SW_VERSION` in `internal/api/static/sw.js`

## 6. Close-out

- [x] 6.1 README reference (config keys, routes), gotchas entry in `context/knowledge/gotchas/board-service.md` (precedence flip, late-bound server, no DELETE route, restart-required port)
- [x] 6.2 `make pre-pr` green; `/ralph-review add-board-settings`; archive the change in the PR
