## Why

Aaron installed the standalone Takk Claude Code plugin globally, so Claude Code loads it in every session, including sessions Argus spawns. Inside Argus it shows a "board: 0 open 0 answered offline" band (the sandbox blocks the standalone board's port), registers its own board MCP tools and skills, and competes with Argus's embedded board that Argus agents must use through the `hera_board_*` tools.

## What Changes

- Every Claude-family session Argus spawns disables the standalone plugin (`takk@takk`) through an inline `--settings` JSON `{"enabledPlugins":{"takk@takk":false}}`. Verified with claude 2.1.337: the plugin, its MCP server, skills, slash commands and tools are all absent, and an id that is not installed is a silent no-op. Normal (non-Argus) sessions are unaffected.
- The resident already passes an inline `--settings` JSON, and a second `--settings` flag replaces the first, so the disable is merged into the resident's JSON. A backend command that already carries its own `--settings` is left alone (only the environment switch applies).
- Every session on every backend gets `TAKK_PLUGIN_DISABLED=1` in its environment. Takk v0.10.2+ makes the plugin's band, hooks and MCP server inert when it is set.
- `[board] suppress_standalone_plugin` (default `true`) opts out of both.
- The plugin id and environment variable are single constants in `internal/config/board.go`.
- Supervisor spawn surface 72 to 73: the supervisor must be restarted to pick this up.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `board-service`: spawned sessions keep the standalone Takk plugin out.

## Impact

Code: `internal/config/board.go`, `internal/agent/agent.go`, `internal/agent/backends.go`, `internal/daemon/surface.go`. Docs: `docs/board.md`, README `[board]` table, `context/knowledge/gotchas/board-service.md`.

## Non-Goals (named follow-ups)

- A Settings UI row for `suppress_standalone_plugin` (config.toml only).
- Suppression for non-Claude families that have no per-launch plugin switch (they get only the environment variable).
