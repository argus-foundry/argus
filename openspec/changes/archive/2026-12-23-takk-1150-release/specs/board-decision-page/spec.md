## ADDED Requirements

### Requirement: Items left counts what waits on the person
The Decide page through Argus SHALL count only open, non-deferred decisions, FYIs and actions that have not been sent back as items left, never todos or tasks.

#### Scenario: A board with one item of each kind
- **WHEN** a board holds one open decision, FYI, action, todo and task
- **THEN** the page says three items are left
