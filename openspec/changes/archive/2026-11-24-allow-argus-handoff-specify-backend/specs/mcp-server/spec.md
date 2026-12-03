## ADDED Requirements

### Requirement: Backend selection for MCP task creation

MCP `task_create` SHALL accept an optional `backend` string. When creating a new task, a configured backend name SHALL be passed as an explicit selection to shared task creation. The supported `dynamic` selector SHALL use existing dynamic routing. Backend selection SHALL use existing account compatibility and sandbox rules.

#### Scenario: Create with an explicit backend

- **WHEN** `task_create` creates a task with a configured backend name
- **THEN** the named backend is selected even when the project has a different default

#### Scenario: Create without a backend

- **WHEN** `task_create` creates a task with the backend omitted or empty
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
