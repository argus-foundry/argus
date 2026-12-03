## MODIFIED Requirements

### Requirement: Durable action and board todo completion

An action SHALL resolve as `done` with optional note. A board todo SHALL resolve as `done` or `dropped` with optional note. Before start either Aaron or its coordinator can resolve it. After start its coordinator owns final resolution. Resolution SHALL store outcome in resolution_choice, resolver and note, atomically enqueue a durable coordinator notice and publish an event only after commit. Human operations SHALL require expected revision, use idempotent action receipts and reject incompatible outcomes/kinds. Agent resolution SHALL default to done for these kinds and accept an explicit dropped outcome only for board todos. Read/acknowledgment SHALL NOT complete either kind, and no UI SHALL execute commands. Existing decision/FYI resolution and notice semantics SHALL remain unchanged.

#### Scenario: Human completion survives delivery loss

- **WHEN** Aaron marks an action done, the transaction commits and the HTTP response or live notice delivery is lost
- **THEN** the optional note and done outcome persist, retry replays the same receipt and exactly one notice remains deliverable

#### Scenario: Team work dropped

- **WHEN** Aaron or its coordinator resolves a board todo as dropped
- **THEN** it resolves with dropped outcome and its notice distinguishes dropped from done

#### Scenario: Invalid or stale completion

- **WHEN** Aaron attempts dropped on an action or completes a stale revision
- **THEN** the operation returns invalid or conflict without changing the item or sending a completion notice

### Requirement: Action and board todo controls

The TUI and SPA board SHALL label all four kinds and show action blocking state, trigger/readiness and exact copyable step. The TUI SHALL provide a rebindable universal clear action (hera_board.dismiss, default x): dismiss FYIs and decisions, resolve actions and board todos as done, and retain the resident approval review-and-deny flow. No separate hera_board.done action SHALL exist. The default d binding SHALL defer or restore the selected item and D SHALL show or hide deferred entries. The focused TUI board SHALL expose a rebindable Start it action (default s) on unstarted todos and indicate the started state. Dropping an unstarted board todo SHALL remain available on the web Decide page. A copy action SHALL copy the exact command/step. Optional completion notes SHALL be available in the browser completion UI. Keymap help and Reference documentation SHALL describe the new controls. Coordinator orientation, board tools and builtin Hera/remind-me guidance SHALL distinguish human steps, future team work, choices and FYIs, including explicit trigger updates and the Things naming distinction. New operations SHALL log success, failure and skipped/stale work without command contents.

#### Scenario: One-key done

- **WHEN** Aaron presses x on the selected action or board todo
- **THEN** the exact visible revision resolves done without requiring a note and the coordinator receives its durable completion notice

#### Scenario: Copy human step

- **WHEN** Aaron invokes Copy on an action's command
- **THEN** the exact stored text is copied without execution

#### Scenario: Guidance classifies reminders

- **WHEN** a coordinator captures future team work or a later command Aaron must run
- **THEN** guidance selects board todo for the former and later action for the latter, with typed trigger data

#### Scenario: Clear informational and decision items

- **WHEN** Aaron presses x on a selected FYI or decision
- **THEN** existing dismissal semantics remain, including silent FYI dismissal and the durable decision notice

#### Scenario: Deny resident call

- **WHEN** Aaron presses x on a resident approval call
- **THEN** the existing review and explicit denial flow remains and generic dismissal/completion is not invoked

#### Scenario: Separate done key removed

- **WHEN** Aaron presses d with default bindings on any board item
- **THEN** no board completion or dismissal occurs

#### Scenario: Browser todo dropping retained

- **WHEN** Aaron needs to drop rather than complete a todo
- **THEN** web Decide still offers Dropped while TUI x records done

## ADDED Requirements

### Requirement: Durable board todo start

Aaron SHALL be able to start an open, unstarted todo via the human board action batch using `action: "start"` and an optional note. The action SHALL record `started_at`, advance `updated_at`, and atomically store a `started` action receipt and a durable notice to the owning coordinator through the board completion feedback path. It SHALL publish the normal board update after commit. The todo SHALL remain open, quiet and listable with its started timestamp until resolved. Existing deferral and trigger metadata SHALL be preserved. Coordinators SHALL be able to identify started work in board recovery and SHALL finalize it as done or dropped. A started todo's kind SHALL remain todo.

#### Scenario: Approve work

- **WHEN** Aaron starts a todo at the current revision
- **THEN** the board displays it as Started and the owning coordinator's inbox contains “Aaron said start todo #N”

#### Scenario: Retry and close

- **WHEN** the identical start action is retried after the coordinator marks it done or dropped
- **THEN** its original receipt is returned without a second start notice or reopening the item

#### Scenario: Reject invalid or stale start

- **WHEN** the action targets a non-todo, a stale revision, or a todo already started or resolved
- **THEN** it cannot create a new approval or notice
