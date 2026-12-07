## ADDED Requirements

### Requirement: Hera coordinator creation endpoint

The API SHALL provide `POST /api/hera/orchestrators` accepting `{project, prompt, name?, backend?, model?, account?, branch?}`. It SHALL create a new orchestrator, coordinator role `coord`, binding and task through the same spawn primitive and the same coordinator orientation the TUI uses, and return `201` with `{orchestrator_id, role_id, task_id, name}`. The name SHALL be derived from the prompt when omitted, normalized to a slug, and de-collided; the orientation SHALL name the final orchestrator name. A missing project or prompt, an unknown project, backend or account, or an account no Claude-capable backend supports SHALL return `400`, and a disallowed model SHALL return `422` as task creation does; each creates nothing. The request SHALL require a master or device token.

#### Scenario: Start a coordinator
- **WHEN** a client posts a known project and a prompt
- **THEN** the response is 201 and a coordinator bound to a started task appears in `GET /api/hera`

#### Scenario: Name collision
- **WHEN** the requested name belongs to an active orchestrator
- **THEN** a suffixed name is used and the delivered orientation names it

#### Scenario: Invalid request
- **WHEN** the project is unknown or the prompt is empty
- **THEN** the response is 400 and no orchestrator or task is created

### Requirement: Hera roster carries project-tree fields

`GET /api/hera` SHALL additionally report, per role: `pinned`, `planned`, `cancelled`, `argus_project`, `active`, `session_running`, `shows_needs_input`, `pr_state` (empty when none) and, for coordinator roles, `board_level` (`""`, `info`, `warn` or `critical`, empty when `ui.coordinator_board` is off); and per orchestrator: `agent_count` and `total_cost_usd`, both rolled up across bridged sub-teams as the TUI rail computes them. Existing fields SHALL keep their meaning.

#### Scenario: Pinned and planned roles are visible
- **WHEN** a worker role is pinned, and another is a never-started plan node
- **THEN** the roster marks the first `pinned` and the second `planned`

#### Scenario: Cost includes sub-teams
- **WHEN** a nested sub-coordinator's roles have accrued cost
- **THEN** the parent's `total_cost_usd` includes it while `subtree_cost_usd` is unchanged

#### Scenario: Board urgency
- **WHEN** a coordinator has an unread blocking action
- **THEN** its coordinator role reports `board_level` `critical`
