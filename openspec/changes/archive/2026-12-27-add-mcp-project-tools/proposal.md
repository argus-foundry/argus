## Why

MCP callers can list projects (`argus_projects`, `argus_api_get` on `/api/projects`) and start tasks in an existing project (`task_create`), but they cannot register a newly cloned repo. The REST create path needs an API token that outside MCP clients do not have, so adding a project currently means editing `~/.argus/data.sql` by hand.

## What Changes

- Add MCP tools `project_list`, `project_create`, and `project_update` that persist through the same `db.SaveProject` / account-default store the REST API uses.
- Validate name, existing git-repo path, duplicate names, backends, profiles, and accounts. Default `branch` from the repo's remote HEAD (`origin/main` / `origin/master`) when omitted.
- Keep security boundaries: no `project_delete`, no sandbox disable, no `extra_write` / `deny_read` / Apple Events grants, no master-token or global sandbox settings.
- Emit `config.changed` after a committed write so TUI/web/macOS clients refresh without a restart.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `mcp-server`: add project list/create/update tools with the validation and security limits above.

## Impact

- `internal/mcp/` — tool defs, handlers, daemon wiring.
- `internal/db/` — `ValidateProjectName`, `SaveProject` reject-on-duplicate.
- `internal/gitutil/` — git-repo probe used by path validation.
- README MCP tools table.
- REST `/api/projects` is unchanged; MCP writes the same SQLite rows those handlers read.
