## 1. Store helpers

- [x] 1.1 Export `db.ValidateProjectName` and add `SaveProject` `RequireAbsent`
- [x] 1.2 Add `gitutil.IsRepo` for path validation

## 2. MCP tools

- [x] 2.1 Add `project_list` / `project_create` / `project_update` defs, handlers, and `SetProjectManager`
- [x] 2.2 Wire the daemon MCP server to the live DB
- [x] 2.3 Reject sandbox weakening and omit `project_delete`

## 3. Tests and docs

- [x] 3.1 Unit tests: happy path, duplicate, missing path, list visibility, sandbox reject, update
- [x] 3.2 Integration: MCP create is visible on `GET /api/projects`
- [x] 3.3 README MCP table and gotcha note
- [x] 3.4 Archive this change into `openspec/specs/mcp-server/spec.md`
