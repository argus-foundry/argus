## MODIFIED Requirements

### Requirement: Projects tab wide layout

On wide screens (at least 660 by 500 CSS pixels) the tab SHALL show the tree as a left rail of about 28% width and the selected coordinator's board on the right under a header with its name and "Join session". The board SHALL be framed only when the Decide response headers permit same-origin framing. Otherwise, the pane SHALL show an "Open board" link-out. A session opened from the board header's "Join session" button SHALL cover the full app viewport. Session joins from the Projects rail SHALL cover only the right pane.

#### Scenario: Framing allowed

- **WHEN** `/decide` permits same-origin framing
- **THEN** the pane shows the coordinator's board in a frame, and joining a session and returning does not reload it

#### Scenario: Framing refused

- **WHEN** `/decide` responds with `frame-ancestors 'none'`
- **THEN** the pane shows the "Open board" control and no frame

#### Scenario: Session over the board

- **WHEN** the user activates "Join session" in the board header
- **THEN** the terminal covers the full app viewport, including the Projects rail and board pane
- **AND** "‹ Board" reveals the same selected board

#### Scenario: Session from the rail

- **WHEN** the user opens a session from the Projects rail, including after returning from a fullscreen session
- **THEN** the terminal covers the board pane and the rail stays usable
