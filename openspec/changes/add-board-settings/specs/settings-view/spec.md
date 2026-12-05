## ADDED Requirements

### Requirement: Board settings point to the board's own page

Settings SHALL include a Board category with one info row stating that board theme, display name and port are edited on the board's Settings page (the gear in Decide), showing the effective port and a restart notice while a port change is pending. The category SHALL NOT offer editable theme, display name or port rows.

#### Scenario: Pointer row shown

- **WHEN** the user opens the Board category
- **THEN** one row names the board's Settings page and no editable theme, name or port row exists

#### Scenario: Restart notice mirrors pending port change

- **WHEN** the stored board port differs from the running listener's port
- **THEN** the row shows that a daemon restart is needed to apply the port
