## ADDED Requirements

### Requirement: Getting started owner task

Seeding SHALL create, if absent, one ordinary task named "Getting started" that has no worktree and no session and is never started automatically. It SHALL belong to the playground project when one exists and otherwise to no project. It SHALL be listed and archivable like any task.

#### Scenario: Created once

- **WHEN** seeding runs twice
- **THEN** exactly one Getting started task exists

#### Scenario: No agent started

- **WHEN** the Getting started task is created
- **THEN** no worktree, branch, or agent session is created for it

### Requirement: Daemon-side board seeding

The daemon SHALL create the Getting started task's board through the same atomic transaction used for task-owned board creation and SHALL add onboarding items to it. Each item SHALL carry a stable `onboarding_key` in its metadata. Seeding SHALL skip any item whose key already exists on the board in any state, including resolved and dismissed.

#### Scenario: Resolved items are not re-added

- **WHEN** the user dismissed the `bonus.mobile` todo and seeding runs again
- **THEN** no new `bonus.mobile` item is created

### Requirement: Onboarding item catalog

Seeding SHALL add, each only when its condition holds: an fyi `welcome` item explaining the board; an action item `prereq.<check-id>` for each prerequisite check that ended at `fail` or `warn`, carrying that check's fix; and todo items `plugin.iris`, `plugin.playwright`, `tool.gh` (only when `gh` is missing or signed out), `bonus.mobile`, `bonus.mac_app`, `bonus.kb` (only when the knowledge base is off), `bonus.second_backend` (only when one backend was chosen), and `bonus.resident` (only when the knowledge base and Remote API are on). Each todo SHALL state what the extra does and the concrete steps to set it up.

#### Scenario: Failing prerequisite becomes an action

- **WHEN** the wizard finished with `launchd.path.codex` failing
- **THEN** the board has an action item keyed `prereq.launchd.path.codex` whose text includes the fix `argus daemon install`

#### Scenario: Conditional todo omitted

- **WHEN** `gh` is installed and signed in
- **THEN** no `tool.gh` item is seeded

### Requirement: Board seeding wizard step

The onboarding wizard SHALL include a `board.seed` step immediately before `finish` that requests seeding from the daemon. The REST API SHALL expose the same operation at `POST /api/onboarding/board`. When the daemon is unreachable, the step SHALL be skipped with a warning naming `argus init --step board.seed`.

#### Scenario: Daemon down

- **WHEN** the `board.seed` step runs with the daemon unreachable
- **THEN** the step is skipped, nothing is written, and the summary shows the re-run command
