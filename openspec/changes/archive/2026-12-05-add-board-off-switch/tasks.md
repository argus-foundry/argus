## 1. Config and store

- [x] 1.1 `[board] enabled` (default true) with `BoardEnabled()`; tests for default and parsing
- [x] 1.2 `board.ErrBoardDisabled`, `Disabled`, `IsDisabled`; notice watcher idles; tests

## 2. Daemon

- [x] 2.1 Skip listener, migration and `~/.argus/takk` when disabled; `enabled=false` beats `url`; startup log line
- [x] 2.2 Skip notice delivery and task-evidence polling; test with a temp HOME (no takk dir, no listener)

## 3. Consumers

- [x] 3.1 REST: `board_disabled` 503 on board, Decide, Settings and `/api/v1` routes; settings `board.enabled`; no outage flag in roster/bridge; tests
- [x] 3.2 MCP: clear disabled error text; test
- [x] 3.3 TUI: no feed, disabled panes, task board, resident box, Settings row; tests
- [x] 3.4 Web: disabled Board settings button, Decide badge, toast; bump `SW_VERSION`
- [x] 3.5 `argus doctor` reports DISABLED; test

## 4. Docs

- [x] 4.1 `docs/board.md` guide, README reference updates, gotchas, deploy-script dry-run line fix
