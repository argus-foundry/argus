## ADDED Requirements

### Requirement: Board task read fields and scope

Role board reads and scoped Decide item reads SHALL include `kind: "task"` and a `task` object for Tasks. The object SHALL include `state`, `effective_state`, `state_detail` when they differ, optional `blocker` with kind and detail, optional `work_link` with kind and ID, optional authored `pr_url`, `allow_no_ci` and `evidence` with link availability, role/node statuses and tracked PR URL, source, state, draft flag, head SHA, CI classification, observation timestamp, freshness and `no_ci_override_active` where applicable. Other kinds SHALL omit `task`. Role-scoped history SHALL honor `include_resolved=true` under existing credentials. Decide sessions SHALL retain existing exact route and rail-role scope. On `GET /api/hera/roles/{role_id}/board/decide-items`, `include_finished_tasks=true` SHALL include the authorized role's resolved Tasks with their outcomes and notes. Default reads SHALL exclude them. Opting in SHALL leave open counts unchanged and SHALL NOT include historical rows from other kinds. Human board mutation routes SHALL reject Task targets under all credential classes.

#### Scenario: Read Tasks without broadening a session

- **WHEN** a rail-board session reads Decide items for a rail-visible coordinator with an open Task
- **THEN** it receives its task state and evidence under that coordinator's scope, with mutation and the general resolved-history route denied

#### Scenario: Opt in to finished tasks

- **WHEN** a rail-board session requests `include_finished_tasks=true` for a visible coordinator with open and resolved items of several kinds
- **THEN** the result includes the ordinary open rows and only resolved Tasks, with outcome and note, and leaves open counts unchanged
- **AND** a request with the same flag for an out-of-scope coordinator returns 403

#### Scenario: Evidence refresh preserves the authored revision

- **WHEN** a linked PR check status changes
- **THEN** the role board and Decide reads expose new evidence with the same authored revision and the change event retains the same attention unread count

## MODIFIED Requirements

### Requirement: Board change event

The system SHALL emit `hera.board_changed` after each committed board post, material edit, read-state change or resolution in the daemon process and after a board task's observable evidence changes, with payload `{role_id, item_id, unread_count, operation}` and no item bodies. Evidence-only changes SHALL use operation `task_evidence` and preserve authored `updated_at` and attention counts. Forwarding TUI-originated events across the process boundary to daemon SSE is deferred to ENG-1125; those writes remain durable and clients can refetch the roster for `board_unread`.

#### Scenario: Event follows commit

- **WHEN** a board mutation commits
- **THEN** one event is emitted with the updated unread count

#### Scenario: Reopening an acknowledged item

- **WHEN** a legacy reader acknowledges the same open board item more than once without an intervening unread transition
- **THEN** only the first unread to read transition emits an event

### Requirement: Aggregate open board counts

`GET /api/hera/board/decision-counts` SHALL require master/device authentication and return kind counts `decisions`, `fyis`, `actions`, `todos` and `tasks`, plus `ready_actions`, `total` and `roles` with per-role counts for the same canonical rail visibility/order policy as navigation, including visible empty and nested coordinators. Counts SHALL include open items regardless of read state, exclude resolved and human-deferred items and leave read state and timestamps unchanged. The Tasks count SHALL include coordinator-deferred work. The Decide CTA `total` SHALL sum decisions, FYIs and ready actions. Totals and per-role counts SHALL come from one consistent read snapshot. Decision sessions SHALL NOT call this discovery endpoint.

#### Scenario: Count both kinds

- **WHEN** eligible boards contain two unread decisions, a read FYI and a resolved FYI and a coordinator-deferred task
- **THEN** counts are decisions 2, FYIs 1, Tasks 1 and total 3 without mutating board state

### Requirement: Mixed decision page item reads

`GET /api/hera/roles/{role_id}/board/decide-items` SHALL accept master/device tokens for an eligible coordinator or a rail-board session for a currently rail-visible coordinator. It SHALL return role ID, orchestrator and coordinator names, per-kind counts and `items` from a consistent snapshot, with all open board kinds in board order and human-deferred items excluded by default. Each item SHALL include existing decision fields plus `kind`; FYIs SHALL have null structured data. Task rows SHALL carry the shared task object. The decision-navigation response SHALL include the per-role open `tasks` count, including coordinator-deferred stories. The endpoint SHALL NOT mark items read or change timestamps. Existing `/board/decisions` SHALL retain its decision-only filter and response shape; a rail-board session SHALL access it only for currently rail-visible coordinators.

#### Scenario: Mixed read

- **WHEN** an eligible board has a decision, an FYI, an open Task and a resolved item
- **THEN** decide-items returns the three open items with kind and counts while decisions returns only the open decision

#### Scenario: Wrong role

- **WHEN** a session requests decide-items for a role not visible under canonical rail rules
- **THEN** it receives 403 and no board data

### Requirement: Authenticated aggregate decision launch

`POST /api/hera/board/decision-link` SHALL require a master or device token, reject other authenticated token classes with 403 and unauthenticated requests with 401, and return `{"path":"/decide","ticket":"<opaque>","expires_at":"<RFC3339>"}`. It SHALL accept an empty body or one empty JSON object and reject malformed/trailing JSON with 400 before minting. The server SHALL mint the rail-board auth class, whose permitted coordinator membership is resolved through current canonical rail visibility rules, including empty and unbound visible coordinators and nested sub-coordinators. Clients SHALL NOT supply authorization scope. The initial role SHALL be the first coordinator with an open visible human-facing item in rail order, or the first visible row when all are empty, or null when no rows exist. The ticket SHALL have 256 bits of randomness, be held only as a hash in daemon memory, expire in 90 seconds and exchange once through the existing session endpoint. The path SHALL be same-origin relative and contain no credentials. The role-specific launch endpoint SHALL use the same session class with its requested coordinator as preselection.

#### Scenario: Phone launch without the TUI

- **WHEN** a device-authenticated PWA requests an aggregate launch
- **THEN** it receives a ticket exchangeable for the rail-board session without any TUI action

#### Scenario: No eligible coordinators

- **WHEN** the eligible role set is empty
- **THEN** launch succeeds with no initial selection and the page shows no visible coordinators without broadening API access

#### Scenario: Scoped credential rejected

- **WHEN** a plugin scope token or decision session tries to mint an aggregate ticket
- **THEN** it receives 403 and no ticket exists
