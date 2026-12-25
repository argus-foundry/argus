## ADDED Requirements

### Requirement: Sidebar blocker mark

The Hera sidebar SHALL show a warning symbol and number, described "N blocking", on a role with `board_blockers`, separate from the unread count, and SHALL treat such a role as ongoing.

#### Scenario: Read blocker

- **WHEN** a coordinator has one blocker and no unread items
- **THEN** its row shows the warning symbol with 1 and no unread capsule
