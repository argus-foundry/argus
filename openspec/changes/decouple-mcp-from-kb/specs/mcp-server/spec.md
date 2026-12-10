## MODIFIED Requirements

### Requirement: Tool surface is gated on wired capabilities

`tools/list` SHALL include the knowledge-base tools only when the knowledge base is wired, which requires `kb.enabled` to be true and the configured vault directory to exist. Task tools (and dependency-linking tools) SHALL appear only when task management is wired; clipboard, messaging, and artifact tools SHALL appear only when their dependency AND task management are both wired; schedule tools SHALL appear only when both schedule store and runner are wired. Plugin-registered tools SHALL be unioned in additively, and a registry failure MUST NOT break the listing of built-in tools. Calling a tool whose capability is not wired MUST return a tool error stating the capability is not configured; for the knowledge-base tools the error SHALL name the `kb.enabled` and `kb.metis_vault_path` settings.

#### Scenario: KB tools listed only when the knowledge base is wired

- **WHEN** `tools/list` is called on a server whose knowledge base is not wired
- **THEN** the knowledge-base tools are absent from the result

#### Scenario: Calling a KB tool with the knowledge base off

- **WHEN** `kb_search` is called on a server whose knowledge base is not wired
- **THEN** the response is a tool error that names `kb.enabled` and `kb.metis_vault_path`

#### Scenario: Task tools appear only when wired

- **WHEN** task management has been wired and `tools/list` is called
- **THEN** the task tools (including the linking tools) appear in the result

#### Scenario: Calling an unwired task tool errors

- **WHEN** a task tool is called on a server where task management is not wired
- **THEN** the response is a tool error indicating task management is not configured

## ADDED Requirements

### Requirement: MCP server starts regardless of the knowledge-base setting

The daemon SHALL start the MCP server on `kb.http_port` at every start-up, whether or not `kb.enabled` is true, and SHALL wire task, Hera, board, schedule, messaging, clipboard and artifact capabilities exactly as it does with the knowledge base on. The knowledge-base indexer SHALL run only when the knowledge base is wired.

#### Scenario: Fresh install exposes agent tools

- **WHEN** the daemon starts with the default configuration, in which `kb.enabled` is false
- **THEN** the MCP server accepts connections and `tools/list` includes the task and Hera tools

#### Scenario: Indexer stays off without the knowledge base

- **WHEN** the daemon starts with `kb.enabled` false
- **THEN** no knowledge-base indexing runs and no vault directory is read
