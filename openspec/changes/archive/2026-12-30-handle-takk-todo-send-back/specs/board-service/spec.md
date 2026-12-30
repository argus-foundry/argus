## ADDED Requirements

### Requirement: Todos survive the board upgrade

Upgrading a board written by Takk v1.16.0 SHALL keep every todo, open, deferred, commented, started or closed, with its state and history. Open todos SHALL gain Send back; started and closed todos SHALL be unchanged. A resumed legacy migration SHALL NOT fail only because Takk stored an open todo at a newer kind version.

#### Scenario: Upgrade with todos in every state
- **WHEN** Argus opens a v1.16.0 board holding open, deferred, commented, started and closed todos
- **THEN** each reads back in the same state and the unstarted open ones can be sent back

#### Scenario: Resumed migration
- **WHEN** a migration pinned to the earlier todo definition is resumed
- **THEN** an open todo still verifies
