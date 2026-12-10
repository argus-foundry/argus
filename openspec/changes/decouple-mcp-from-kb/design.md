## Context

`kb.enabled` was added when the MCP server's only job was the Metis knowledge base. Since then the same server has picked up every agent-facing tool (tasks, Hera, board, schedules, messaging, artifacts, clipboard, profile resolve). The start-up gate never moved. Aaron's own install has the KB on, so the gap has been invisible.

## Goals / Non-Goals

**Goals:**

- Agent tools work on a fresh install with default config.
- The KB stays opt-in and costs nothing when off (no indexer, no vault reads).

**Non-Goals:**

- Renaming `kb.http_port`, which would break existing config for no user benefit. The catalog gives it a clearer label instead.
- Changing which features require the KB.

## Decisions

- **D1: always start the server and gate the KB tools.** The alternative was to default `kb.enabled` to true, but that would index a vault the user never chose and fail when the default path is missing (see `neutralize-personal-defaults`).
- **D2: a KB tool called while the KB is off returns a tool error rather than vanishing silently.** Agents that hard-code `kb_search` get an actionable message: "knowledge base is off; set kb.enabled = true and kb.metis_vault_path".
- **D3: the "always lists KB tools" scenario is replaced, not kept.** The old scenario existed because KB was the server's reason to exist.

## Risks / Trade-offs

- [The port opens on every install] → It is already loopback-only and token-scoped per launch. No new exposure compared with any user who turned the KB on.
- [Existing tests assume the KB tools are always listed] → Update them in the same PR. The suite fails loudly if any are missed.
