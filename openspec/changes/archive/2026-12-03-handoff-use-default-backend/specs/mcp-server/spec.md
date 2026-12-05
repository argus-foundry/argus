## MODIFIED Requirements

### Requirement: Backend selection for MCP task creation

MCP `task_create` SHALL accept an optional `backend` string. When creating a new task, a configured backend name SHALL be passed as an explicit selection to shared task creation. The supported `dynamic` selector SHALL use existing dynamic routing. Backend selection SHALL use existing account compatibility and sandbox rules.

MCP `task_create` SHALL accept an optional boolean `use_default_backend`. When true and no explicit `backend` was provided, new task creation SHALL select the effective global `defaults.backend` from the daemon configuration read for that creation, bypassing the destination project's backend selection. A configured concrete backend SHALL remain selected even when usage tiers would normally pick another backend; account selection and validation SHALL remain in effect. The reserved `dynamic` value SHALL retain the existing dynamic routing semantics and persist only the concrete result. A missing or unknown global default SHALL fail rather than switch to another backend. A non-empty explicit `backend` SHALL take precedence over the flag.

#### Scenario: Create with an explicit backend

- **WHEN** `task_create` creates a task with a configured backend name
- **THEN** the named backend is selected even when the project has a different default

#### Scenario: Create without a backend

- **WHEN** `task_create` creates a task with the backend omitted or empty and `use_default_backend` not enabled
- **THEN** the existing task routing behavior applies

#### Scenario: Choose dynamic routing

- **WHEN** `task_create` creates a task with `backend: "dynamic"`
- **THEN** the existing dynamic routing rules select the backend

#### Scenario: Unknown backend

- **WHEN** `task_create` would create a new task with an unknown backend
- **THEN** it returns a tool error before creating a worktree, task row, or session

#### Scenario: Upsert reuses an existing task

- **WHEN** `task_create` finds an existing task with the same name and project and upsert returns that task
- **THEN** the task's backend stays unchanged

#### Scenario: Concrete default wins over a project backend and another usage tier

- **WHEN** `task_create` requests `use_default_backend: true` and the current global default is a configured concrete backend
- **THEN** the task starts on that backend even if the destination project or usage tiers prefer another backend

#### Scenario: Next creation uses a changed default

- **WHEN** the effective global default is changed between two fresh requests with `use_default_backend: true`
- **THEN** the later request uses the new default without restarting the daemon

#### Scenario: Dynamic remains dynamic

- **WHEN** `use_default_backend: true` is requested and the global default is `dynamic`
- **THEN** backend routing selects a concrete backend from the configured tiers rather than using the project backend or persisting `dynamic`

#### Scenario: Invalid default

- **WHEN** `use_default_backend: true` is requested and the effective global default is blank or is neither a configured backend nor `dynamic`
- **THEN** creation returns an error without creating a worktree or task

#### Scenario: Inherited account cannot run the default backend

- **WHEN** `use_default_backend: true` selects a concrete backend incompatible with the caller's inherited pinned account
- **THEN** creation fails with the existing incompatible-account error rather than switching accounts or backends

#### Scenario: Explicit backend takes precedence

- **WHEN** `task_create` has both a non-empty `backend` and `use_default_backend: true`
- **THEN** the explicit backend selection applies
