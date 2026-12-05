## MODIFIED Requirements

### Requirement: Backend selection for handoff tasks

The builtin `argus-handoff` skill SHALL accept a standalone `backend=<name>` argument for the follow-up task. It SHALL omit the directive from the handoff body and pass its value as `backend` to MCP `task_create` in either delivery mode. The skill SHALL surface a creation error from an invalid or incompatible selection without retrying on a different backend.

#### Scenario: Backend choice survives a duplicate task name

- **WHEN** `argus-handoff` with `backend=codex` retries task creation after a duplicate-name error
- **THEN** it retries with the same backend selection and a new task name

#### Scenario: No backend selection

- **WHEN** `argus-handoff` creates a task without a backend directive
- **THEN** it omits the `backend` field and passes `use_default_backend: true` in either delivery mode and on duplicate-name retries
- **AND** it does not infer a backend from the calling task, but still identifies the caller for account inheritance and sandbox validation

#### Scenario: Handoff without task creation

- **WHEN** `argus-handoff` receives `no-task` alongside a backend directive
- **THEN** it delivers the handoff without creating a task or resolving the backend
