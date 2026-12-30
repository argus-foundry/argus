## ADDED Requirements

### Requirement: Project management tools

When a project store is wired, the MCP server SHALL expose `project_list`, `project_create`, and `project_update`. It SHALL NOT expose `project_delete`. The tools SHALL persist through the same project store the REST `/api/projects` handlers use, so a successful create or update is immediately visible to `GET /api/projects`, `GET /api/projects/full`, `argus_projects`, `argus_api_get`, and `task_create` with no daemon restart.

`project_list` SHALL return every live project (database rows plus config.toml overlay) with name, path, branch, backend, profile, account, and sandbox_mode.

`project_create` SHALL require `name` and `path`. `name` MUST pass the same project-name rules as REST rename (non-empty, not `.` or `..`, no path separators or control characters). `path` MUST be absolute or `~`-prefixed and resolve to an existing directory that is a git repository. A duplicate name, including a name defined in config.toml, SHALL be rejected. Optional `branch` SHALL be stored as given, except that a value starting with `-` or containing control characters SHALL be rejected; when omitted, the server SHALL default it from the repo's remote HEAD or the usual `origin/master` / `origin/main` fallbacks. Optional `backend`, `profile`, and `account` SHALL be validated against live config. Optional `sandbox_mode` MAY be `inherit` (default) or `enabled`; `disabled` and any sandbox path-grant fields SHALL be rejected.

`project_update` SHALL require `name` of an existing project, apply only supplied fields, preserve omitted profile and sandbox grants, and accept optional `new_name` under the same rename rules as REST. A config.toml-defined project SHALL be rejected. `project_update` SHALL apply the same sandbox_mode limits as create, and SHALL NOT change a project whose sandbox is forced `enabled` back to `inherit`. It SHALL validate every supplied field before its first write, so a rejected call changes nothing.

After a committed create, update, or rename the server SHALL emit `config.changed` with `{"resource":"projects","name":...}`.

#### Scenario: Create registers a repo for later task_create

- **WHEN** `project_create` is called with a new name and an existing git repo path
- **THEN** the project is stored and `project_list` plus the project map used by `task_create` include it

#### Scenario: Duplicate name is rejected

- **WHEN** `project_create` uses a name that already exists
- **THEN** the call returns a tool error and the stored project is unchanged

#### Scenario: Missing path is rejected

- **WHEN** `project_create` is called with a path that does not exist or is not a directory
- **THEN** the call returns a tool error and nothing is stored

#### Scenario: Sandbox cannot be weakened

- **WHEN** `project_create` or `project_update` requests `sandbox_mode` `disabled` or a sandbox extra-write / deny-read grant
- **THEN** the call returns a tool error and the stored sandbox settings are unchanged

#### Scenario: A forced-on sandbox stays on

- **WHEN** `project_update` requests `sandbox_mode` `inherit` for a project whose sandbox is `enabled`
- **THEN** the call returns a tool error and the project is unchanged

#### Scenario: A rejected update changes nothing

- **WHEN** `project_update` supplies `new_name` together with an invalid field
- **THEN** the call returns a tool error and the project keeps its old name and values

#### Scenario: Tools stay hidden until the store is wired

- **WHEN** `tools/list` is called on a server with no project store
- **THEN** `project_list`, `project_create`, and `project_update` are absent
