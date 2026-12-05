## ADDED Requirements

### Requirement: Decide keeps the Tasks tab

Argus SHALL pass `embed.Options.TaskBoards` with its task kind key and task-board external-key prefix wherever it builds the embedded Takk, so Decide shows the Tasks tab and the flat Tasks board group.

#### Scenario: Tasks group present

- **WHEN** the embedded board starts
- **THEN** its options name `argus/task` as the task kind and `argus:task:` as the board key prefix

### Requirement: Task kind publishing conflict is explicit

When Takk refuses to publish Argus's task kind because the key is managed in Takk Settings, Argus SHALL log an error that names Settings > Kinds and leave the board unavailable. It SHALL NOT retry in a loop or stop the daemon. A conflict meaning "version already published" SHALL remain harmless.

#### Scenario: Key created in Settings

- **WHEN** the human created a kind with key `argus/task` in Takk Settings and the daemon starts
- **THEN** the board reports unavailable with a message naming Settings > Kinds and the daemon keeps running

### Requirement: New boards follow the default kind list

The embedded board's default kind list SHALL include the task kind, so a board created by Argus follows kinds the human adds in Takk Settings. Argus SHALL still grant the human board membership on every board it ensures.

#### Scenario: Human adds a kind

- **WHEN** the human adds a kind in Takk Settings and a board created after this change is read
- **THEN** the kind is on that board without Argus writing a list
