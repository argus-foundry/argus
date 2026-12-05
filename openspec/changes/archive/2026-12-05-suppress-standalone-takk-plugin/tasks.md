## 1. Config

- [x] 1.1 `StandaloneTakkPluginID`, `StandaloneTakkDisabledEnv` constants and `[board] suppress_standalone_plugin` (default true) with `SuppressStandalonePluginEnabled()`

## 2. Spawn

- [x] 2.1 `TAKK_PLUGIN_DISABLED=1` in every spawned session's environment
- [x] 2.2 Claude family `DisablePluginsFlag`; merged into the resident's `--settings`; skipped when the backend command has its own `--settings`
- [x] 2.3 Supervisor spawn surface 73 and digest re-record

## 3. Tests and docs

- [x] 3.1 Tests: env for every family, Claude-only args, opt-out, resident merge, existing `--settings` skip
- [x] 3.2 `docs/board.md`, README `[board]` table, gotcha entry
