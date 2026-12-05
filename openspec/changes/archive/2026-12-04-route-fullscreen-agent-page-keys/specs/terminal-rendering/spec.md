## ADDED Requirements

### Requirement: Native page navigation in live full-screen Hera terminals

For a focused Hera terminal pane with a live session on the alternate screen, unmodified Page Up and Page Down SHALL reach the agent as normal PTY key input instead of entering the pane's own scrollback. This is distinct from local keyboard scrollback, which remains suppressed on the alternate screen. Routing SHALL use the pane's active screen and session liveness, not the backend identity. Modified page keys, mouse-wheel handling, and non-terminal pane navigation SHALL retain their existing behavior.

#### Scenario: Live alternate-screen transcript receives page navigation

- **GIVEN** a focused Hera terminal pane attached to a live agent drawing on the alternate screen
- **WHEN** the user presses unmodified Page Up or Page Down
- **THEN** the corresponding page key SHALL be forwarded once to the live session
- **AND** the pane SHALL stay at the local live tail without a no-scrollback notice

#### Scenario: Main-screen terminal retains local scrollback

- **GIVEN** a focused Hera terminal pane drawing main-screen output, live or replayed
- **WHEN** the user presses unmodified Page Up or Page Down
- **THEN** the pane SHALL navigate local scrollback and SHALL NOT write the key to a session

#### Scenario: Replay-only alternate-screen content has no target

- **GIVEN** a focused Hera terminal pane showing alternate-screen content without a live session
- **WHEN** the user presses unmodified Page Up or Page Down
- **THEN** the pane SHALL neither enter local scrollback nor forward the key
- **AND** Page Up SHALL offer the existing no-recorded-scrollback notice
