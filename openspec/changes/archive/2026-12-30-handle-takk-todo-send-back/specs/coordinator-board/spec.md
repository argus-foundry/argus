## RENAMED Requirements

- FROM: `### Requirement: Sent-back actions are never treated as done`
- TO: `### Requirement: Sent-back items are never treated as done`
- FROM: `### Requirement: Closing a sent-back action`
- TO: `### Requirement: Closing a sent-back item`

## MODIFIED Requirements

### Requirement: Sent-back items are never treated as done

An action or a todo that the human sent back SHALL be treated the same way: not done (and, for a todo, not started) and waiting on the agent. Argus SHALL carry its state, reason, annotations and image count through its board projection, SHALL count it wherever it decides whether a board is empty, blocks an archive or matches a migration, SHALL exclude it from human attention, and SHALL NOT count it as an open action or todo.

#### Scenario: Board holds only a sent-back action
- **WHEN** a board's only unresolved item is sent back
- **THEN** the board is still listed and the item shows its sent-back reason

#### Scenario: Archive with a sent-back action
- **WHEN** a coordinator tries to archive a unit whose board holds a sent-back action
- **THEN** the archive is refused

#### Scenario: Forced archive closes it
- **WHEN** an archive job closes a sent-back action or todo
- **THEN** it is recorded as dropped, never done

#### Scenario: Per-board item counts
- **WHEN** a client reads a board holding a sent-back todo and an open todo
- **THEN** the todo count is one and both items are listed

### Requirement: Send back notice

The agent notice for a send back SHALL state that the item was sent back and is NOT done, and SHALL include the note, annotations, image references and the next steps (rewrite, replace or resolve). For a todo it SHALL also say the todo was not started.

#### Scenario: Reason given only as an annotation
- **WHEN** the human sends an action back with an annotation and no note
- **THEN** the notice contains the quoted text and the comment

#### Scenario: A sent-back todo
- **WHEN** the human sends a todo back
- **THEN** the notice names the todo and says it was not started and not done

#### Scenario: Later comment on a sent-back action
- **WHEN** the human comments on a sent-back item
- **THEN** the notice says it is still sent back and does not say "still open"

### Requirement: Closing a sent-back item

An agent SHALL be able to withdraw a sent-back action or todo with outcome `dropped`, which does not record it as done. Resolving a sent-back action or todo without an outcome SHALL be rejected with a message naming the choices. A todo that was dismissed rather than dropped SHALL read as dropped.

#### Scenario: Resolve without an outcome
- **WHEN** an agent calls `hera_board_resolve` on a sent-back action or todo with no outcome
- **THEN** the call fails and the item stays sent back

#### Scenario: Dropped on an action that was not sent back
- **WHEN** an agent resolves an open action with outcome `dropped`
- **THEN** the call fails

### Requirement: Human send back

Argus SHALL accept `send_back` on an open action, or an open todo that is not started, when it carries a note or an annotation, and SHALL reject it without either. Clients SHALL show a sent-back item's state and reason and SHALL NOT offer Defer on it. The TUI SHALL offer Send back with a required reason. A sent-back todo SHALL still accept done, dropped, start and comment from the human. Clients SHALL NOT offer Dismiss on actions or todos.

#### Scenario: TUI send back without a reason
- **WHEN** the human submits the TUI send back form empty
- **THEN** nothing is sent

#### Scenario: A started todo
- **WHEN** the selected todo is started
- **THEN** the TUI does not offer Send back and Argus rejects the request

#### Scenario: The human says to go ahead after all
- **WHEN** the human selects Start it on a sent-back todo
- **THEN** it is started and no longer sent back

#### Scenario: macOS action row
- **WHEN** the macOS board shows an action
- **THEN** its menu has no Dismiss
