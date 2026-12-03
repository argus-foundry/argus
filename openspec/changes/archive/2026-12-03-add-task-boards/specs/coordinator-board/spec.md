## MODIFIED Requirements

### Requirement: Durable coordinator-owned board

The system SHALL store stable numeric-id items owned by coordinator role, with decision/fyi/action/todo kind, one-line subject, body, created/updated timestamps, read state, resolved state, resolver and optional resolution note. Agent board tools SHALL authorize a real coordinator binding or the task's own solo board binding as defined by Task-owned board creation. Material edits SHALL mark unread; identical edits SHALL preserve read state.

#### Scenario: Material edit and recycle

- **WHEN** a coordinator changes a read item's body and its session recycles
- **THEN** the same role retains the same unread item id and the fresh coordinator sees open ids and subjects in join, status and recycle context

#### Scenario: Ownership enforcement

- **WHEN** a worker or another coordinator attempts to mutate an item
- **THEN** the operation is rejected without changing the item

#### Scenario: Edit races a read acknowledgment

- **WHEN** the agent materially edits an item after Aaron expands its prior revision but before the asynchronous read acknowledgment commits
- **THEN** the edited item remains unread

## ADDED Requirements

### Requirement: Task-owned board creation

An active ordinary Argus task with neither a team binding nor a solo board SHALL create its solo orchestrator, coordinator-kind role, live owner binding, and first item atomically on its first valid `hera_board_post`. The board SHALL be unique to the task and share the normal item kinds, metadata, authorization by owner, and board semantics.

#### Scenario: Concurrent first posts

- **WHEN** two valid posts race from the same eligible task
- **THEN** both items belong to the same single task board and live binding

#### Scenario: Calls before creation

- **WHEN** an eligible task with no board lists, updates, resolves, or makes an invalid post
- **THEN** list returns empty, update/resolve report item-not-found, an invalid post reports validation failure, and no board is created

#### Scenario: No fallback for team tools or targets

- **WHEN** a worker or freelancer lacking a task board calls a board tool, or a caller explicitly targets a nonexistent orchestrator
- **THEN** the existing failure behavior applies and the call creates no board

### Requirement: Task board lifecycle and recovery

A solo task board SHALL follow its owner's archive, restore, and deletion. Archival SHALL close open decisions, actions, and todos as dropped with a task-archive note, close open FYIs without forwarding, hide the board, and end the binding atomically with task archive. Archive SHALL create no notice for this cleanup. Restoring the task SHALL reactivate the same board with resolved history and earlier committed notices, without reopening items. Deleting or pruning the owner SHALL remove the entire board and its dependent records in the same transaction. These rules also apply after the owner joins a team as a worker or freelancer. On promotion to coordinator, normal coordinator board lifecycle rules SHALL take over.

#### Scenario: Archive races a board request

- **WHEN** a solo board request races the archive of its owner
- **THEN** the request either commits before archive or is rejected after archive, leaving no open items after archive and creating no post-archive notice

#### Scenario: Restore archived task

- **WHEN** an archived task is restored
- **THEN** its board has the same identity, resolved items and receipts, and previous committed notices are available again

#### Scenario: Hard deletion

- **WHEN** the task is deleted directly or pruned
- **THEN** no solo orchestrator, role, binding, board item, notice, or dependent receipt survives

#### Scenario: Recovery

- **WHEN** the agent recovers an active task with an existing solo board
- **THEN** board recovery includes open item IDs and subjects without marking anything read and gives task-specific guidance

### Requirement: Shared terminal board presentation

The TUI SHALL render task and coordinator boards through the same terminal component. An expanded coordinator board SHALL share the right rail below coordinator details. An open board SHALL remain beside the coordinator terminal in focus mode when the expanded and focus display preference is enabled and the terminal has room. The component SHALL use cell-rendered rounded borders, gradient chips, and an animated border and tinted ring for the selected card. Context meters SHALL use gradient cells where context data is available. Pill caps SHALL have a plain-cell fallback. The closed-rail status chip SHALL show the board attention count. New task board actions SHALL be discoverable without assigning default shortcuts. Existing coordinator controls and Decide response handling SHALL remain available.

#### Scenario: Open either board in the TUI

- **WHEN** Aaron opens a task or coordinator board in the expanded layout
- **THEN** the same board component appears below the corresponding details in the right rail, with colors and borders rendered in terminal cells

### Requirement: Task board todo approval

The shared terminal board and Decide SHALL expose Start it on eligible task-owned todos using the durable board todo start contract. The terminal task board SHALL honor the existing Hera board Start it binding while focused. Approval SHALL notify the owning task agent, preserve the todo as open with its started timestamp, and allow the owner to close the todo as done or dropped.

#### Scenario: Start task-owned work

- **WHEN** Aaron starts an eligible todo from the task's terminal board or Decide
- **THEN** the same todo displays as Started and the owning task agent receives the durable notice
