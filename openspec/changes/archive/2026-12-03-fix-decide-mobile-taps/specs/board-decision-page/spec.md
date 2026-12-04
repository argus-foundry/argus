## ADDED Requirements

### Requirement: Phone decision touch interaction

On phones, the Decide page SHALL keep the submit controls visible and reserve their space outside the board's scrolling area. A touch on an available choice SHALL queue it and run the answer hand-off when the answer is complete.

#### Scenario: Select choices with the submit bar visible

- **WHEN** the reader scrolls an option on the first decision into view and taps it
- **THEN** Decide SHALL queue the choice, fold the answered card, and hand focus to the next unanswered decision
- **AND** the reader SHALL be able to scroll to and tap a choice on the next card with the submit bar still visible

#### Scenario: Navigate by touch

- **WHEN** the reader taps a dimmed waiting card's heading, an enabled progress arrow, or a progress dot
- **THEN** Decide SHALL activate the corresponding card
