## ADDED Requirements

### Requirement: Board settings point to the board's own page

Settings SHALL include a Board category with one info row stating that board theme, display name and port are edited on the board's Settings page (the gear in Decide), showing the configured board port and a note that a port change applies after a daemon restart. A `--remote` client SHALL omit the port. The category SHALL NOT offer editable theme, display name or port rows.

#### Scenario: Pointer row shown

- **WHEN** the user opens the Board category
- **THEN** one row names the board's Settings page and no editable theme, name or port row exists

#### Scenario: Detail shows the configured port

- **WHEN** the board port is stored as 7800
- **THEN** the Board detail shows "Configured board port: 7800" and the daemon-restart note

#### Scenario: External board

- **WHEN** `[board] url` selects an external board
- **THEN** the row says the board is external and no port is shown
