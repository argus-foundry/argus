## Why

A brand-new Argus install has no working agent tools. The daemon starts its MCP server only when `kb.enabled` is true (`internal/daemon/daemon.go`, the `if cfg.KB.Enabled` block), and `kb.enabled` defaults to false. So on first run every spawned agent is missing `task_*`, `hera_*`, board, schedule, messaging and artifact tools. A first coordinator cannot spawn a worker or post to its board. That breaks the onboarding tutorial and every Hera feature before the user has done anything wrong. The knowledge base is an optional extra and must not gate the agent tools.

## What Changes

- The daemon always starts the MCP server on `kb.http_port`, whatever `kb.enabled` says.
- The knowledge-base tools (`kb_search`, `kb_read`, `kb_list`, `kb_ingest`, `kb_delete`) and the KB indexer are registered only when `kb.enabled` is true and the vault directory exists.
- **BREAKING**: `tools/list` no longer always includes the KB tools. Calling a KB tool while the KB is off returns a tool error naming the setting to turn on.
- Features that really need the KB (the resident agent, bounce-recovery notes) keep their own `kb.enabled` checks unchanged.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `mcp-server`: the tool surface is no longer KB-first. KB tools become a gated capability, and the server itself is no longer started only when the KB is on.

## Impact

- `internal/daemon/daemon.go` (MCP start-up block), `internal/mcp` (tool registration gating), MCP and daemon tests.
- `kb.http_port` keeps its name, so existing config is unaffected. The catalog change (`add-settings-catalog`) describes it as "Agent tools (MCP) port".
- Frontend parity: no client surface changes. TUI, web and macOS only observe that agent tools now work by default.
