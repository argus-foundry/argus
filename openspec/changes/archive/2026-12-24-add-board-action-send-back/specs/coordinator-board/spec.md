## ADDED Requirements

### Requirement: Sent-back actions are never treated as done

Argus SHALL carry a sent-back action's state, reason, annotations and image count through its board projection, SHALL count it wherever it decides whether a board is empty, blocks an archive or matches a migration, and SHALL exclude it from human attention.

#### Scenario: Board holds only a sent-back action
- **WHEN** a board's only unresolved item is sent back
- **THEN** the board is still listed and the item shows its sent-back reason

#### Scenario: Archive with a sent-back action
- **WHEN** a coordinator tries to archive a unit whose board holds a sent-back action
- **THEN** the archive is refused

#### Scenario: Forced archive closes it
- **WHEN** an archive job closes a sent-back action
- **THEN** it is dismissed and recorded as dropped, never done

### Requirement: Send back notice

The agent notice for a send back SHALL state that the action was sent back and is NOT done, and SHALL include the note, annotations, image references and the next steps (rewrite, replace or resolve).

#### Scenario: Reason given only as an annotation
- **WHEN** the human sends an action back with an annotation and no note
- **THEN** the notice contains the quoted text and the comment

#### Scenario: Later comment on a sent-back action
- **WHEN** the human comments on a sent-back action
- **THEN** the notice says it is still sent back and does not say "still open"

### Requirement: Closing a sent-back action

An agent SHALL be able to withdraw a sent-back action with outcome `dropped`, which does not record it as done. Resolving a sent-back action without an outcome SHALL be rejected with a message naming the choices.

#### Scenario: Resolve without an outcome
- **WHEN** an agent calls `hera_board_resolve` on a sent-back action with no outcome
- **THEN** the call fails and the item stays sent back

#### Scenario: Dropped on an action that was not sent back
- **WHEN** an agent resolves an open action with outcome `dropped`
- **THEN** the call fails

### Requirement: Human send back

Argus SHALL accept `send_back` on an open action when it carries a note or an annotation, and SHALL reject it without either. Clients SHALL show a sent-back item's state and reason and SHALL NOT offer Defer on it. The TUI SHALL offer Send back with a required reason. Clients SHALL NOT offer Dismiss on actions or todos.

#### Scenario: TUI send back without a reason
- **WHEN** the human submits the TUI send back form empty
- **THEN** nothing is sent

#### Scenario: macOS action row
- **WHEN** the macOS board shows an action
- **THEN** its menu has no Dismiss
