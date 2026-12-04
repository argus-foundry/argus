## MODIFIED Requirements

### Requirement: Phone decision touch interaction

At phone widths of 600 CSS pixels or below, Decide SHALL show a single footer row with a wide Submit (N) button, where N is the number of queued responses, and an adjacent overflow button. The overflow button SHALL open a bottom sheet with Review queued, Copy responses, Submit & close, and the current queue help. Focus SHALL move into the sheet on open. Backdrop taps, Escape, and activating a sheet action SHALL close the sheet and return focus to the overflow button when it remains available. An empty queue SHALL show a thin Nothing queued line and SHALL offer overflow only while at least one sheet action applies. Wider layouts SHALL retain the existing footer.

The phone board SHALL reserve the footer's actual height outside the scrollport, including the empty state. A touch on an available response control SHALL queue it and run the hand-off when the response completes the card.

#### Scenario: Select choices with the submit bar visible

- **WHEN** the reader scrolls an option on the first decision into view and taps it
- **THEN** Decide SHALL queue the choice, fold the answered card, and hand focus to the next unanswered decision
- **AND** the reader SHALL be able to scroll to and tap the last choice above the submit bar

#### Scenario: Navigate by touch

- **WHEN** the reader taps a dimmed waiting card's heading, an enabled progress arrow, or a progress dot
- **THEN** Decide SHALL activate the corresponding card

#### Scenario: Submit actions at phone width

- **WHEN** the reader queues two responses at phone width
- **THEN** the footer SHALL show Submit (2) and an overflow button
- **AND** the overflow sheet SHALL run the selected action and close
- **AND** submitting the last queued response SHALL replace the controls with Nothing queued

#### Scenario: Dismiss the phone action sheet

- **WHEN** the reader opens the overflow sheet and taps the backdrop or presses Escape
- **THEN** the sheet SHALL close and focus SHALL return to the overflow button
