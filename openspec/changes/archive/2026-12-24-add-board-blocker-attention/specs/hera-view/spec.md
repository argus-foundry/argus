## ADDED Requirements

### Requirement: Rail blocker mark

While `ui.coordinator_board` is on, a coordinator row whose board has blockers, top-level or nested, SHALL show a warning glyph and their number, read or unread, separate from the mailbox marker. A narrow rail SHALL shorten the name before dropping the mark. Without blockers the row SHALL be unchanged.

#### Scenario: Read blocker

- **WHEN** a coordinator's only blocking action has been read
- **THEN** its row keeps the ordinary coordinator glyph and shows the warning mark with 1

### Requirement: Projects tab blocker mark

The web Projects roster SHALL show a warning pill with the number on a team, or nested team row, whose coordinator has blockers, with the accessible name "N blocking". The unread envelope SHALL be unchanged.

#### Scenario: Read blocker

- **WHEN** a team has one read blocking action and no unread items
- **THEN** its row shows the warning pill and no envelope
