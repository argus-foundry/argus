## 1. Config layer

- [ ] 1.1 Add `ConfigKeyBoardTheme/HumanName/Port` kv constants and load them into `cfg.Board` in `db.Config()` before the config.toml overlay (tests: precedence default < kv < toml)
- [ ] 1.2 Add `FileLoader` accessor for which `[board]` keys config.toml defines (mirrors the accounts/resident `*Defined` helpers)
- [ ] 1.3 Validation helpers: theme list constant + `ValidateBoardTheme/Name/Port` (tests, incl. port collisions)
- [ ] 1.4 Drift test: every built-in theme id has a rule in a real embedded server's `/decide/themes.css`

## 2. Daemon

- [ ] 2.1 `boardApplier` interface + reconciler (startup, tick, nudge), `[board-settings]` logs, external-board no-op
- [ ] 2.2 Startup precedence flip: apply effective theme before first serve; empty theme does nothing
- [ ] 2.3 Live display name via `Bootstrap` with the saved token
- [ ] 2.4 Expose running listener port for `restart_required`
- [ ] 2.5 Tests with fake applier and injected tick (no real daemon, `t.TempDir()` HOME)

## 3. REST

- [ ] 3.1 `board` section in `GET/PUT /api/settings` with validation, 400/409 handling, reconciler nudge
- [ ] 3.2 REST tests (read, update, invalid, config.toml-locked, external)

## 4. TUI

- [ ] 4.1 Board category rows (theme cycle, name edit with `PasteHandler`, port edit), sources and read-only markers, restart notice, external-disabled state
- [ ] 4.2 Settings render + key tests, SimulationScreen smoke for the new category

## 5. Web SPA

- [ ] 5.1 Board section in the Settings view (select, two inputs, source badges, restart notice)
- [ ] 5.2 Bump `SW_VERSION` in `internal/api/static/sw.js`; Playwright harness check if the existing settings spec has a pattern

## 6. Docs and close-out

- [ ] 6.1 README Reference: REST settings fields, config keys
- [ ] 6.2 Gotchas entry (`context/knowledge/gotchas/board-service.md`): precedence flip, reconciler-only apply path, port restart-required, duplicated theme list
- [ ] 6.3 `make pre-pr` green; `/ralph-review add-board-settings`; archive the change in the PR
