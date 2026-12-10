## ADDED Requirements

### Requirement: Unconfirmed coordinator start keeps the team

When creating a new root coordinator (TUI new-coordinator form or `POST /api/hera/orchestrators`) the session start is ambiguous (the start request timed out or lost its reply, so the daemon may still be starting it), the system SHALL keep the orchestrator, coordinator role, binding, task and worktree, and SHALL report the creation as successful with its start unconfirmed. A definitive start failure SHALL still remove everything, as before.

#### Scenario: Slow start in the TUI

- **WHEN** the operator creates a coordinator and the start request times out
- **THEN** the pending row resolves to the real orchestrator with its coordinator role, and the status bar shows a notice that the session start is still being confirmed, not an error

#### Scenario: Slow start over REST

- **WHEN** a client creates a coordinator over REST and the start is ambiguous
- **THEN** the response is 201 with the orchestrator, role and task ids and `start_pending: true`

#### Scenario: Definitive failure still unwinds

- **WHEN** the session start fails definitively
- **THEN** no orchestrator, role, binding, or task row is left behind
