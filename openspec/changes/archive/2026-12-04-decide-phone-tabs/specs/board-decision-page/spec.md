## ADDED Requirements

### Requirement: Phone tab strip fits the board

At phone widths through 600 CSS pixels, Decide SHALL size the tabs from their contents, hide visual badges for zero counts, and retain accessible counts and nonzero badge colors. At 360 and 390 CSS pixels the strip SHALL display all five complete labels and up to two-digit counts in one row without clipping or horizontal scrolling. The selected pill and existing touch and keyboard navigation SHALL remain available. Wider layouts SHALL retain their existing tab presentation.

#### Scenario: Zero counts on a phone

- **WHEN** a reader views a board whose tab counts are all zero at 360 or 390 CSS pixels
- **THEN** all five labels fit in one row with zero badges hidden and accessible counts available

#### Scenario: Two-digit counts on a phone

- **WHEN** every tab has a count of 12 at either phone width
- **THEN** all five complete labels and badges fit inside the strip without horizontal scrolling
- **AND** tapping a tab selects its pill and opens its category

#### Scenario: Desktop tab presentation

- **WHEN** a reader opens the desktop layout
- **THEN** the existing tab spacing and visible zero badges are preserved

## MODIFIED Requirements

### Requirement: Phone decision touch interaction

At phone widths of 600 CSS pixels or below, Decide SHALL show a single footer row with a wide Submit (N) button, where N is the number of queued responses, and an adjacent overflow button. The overflow button SHALL open a bottom sheet with applicable actions. With queued responses the sheet SHALL include Review queued, Copy responses, Submit & close, and the current queue help. On a selected board with deferred items, the sheet SHALL contain Show deferred (N), where N is the board's deferred item count, or Hide deferred while they are shown. That action SHALL toggle the board filter and SHALL be reachable even while the footer shows Nothing queued. The phone board SHALL use the overflow sheet for this control and SHALL direct readers to it from the empty state when deferred items are available. Wider layouts SHALL retain the existing footer and toolbar toggle.

Focus SHALL move into the sheet on open. Backdrop taps, Escape, and activating a sheet action SHALL close the sheet and return focus to the overflow button when it remains available. An empty queue SHALL show a thin Nothing queued line and SHALL offer overflow only while at least one sheet action applies, including Hide deferred while the filter is active after the last deferred item is restored.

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
- **AND** submitting the last queued response SHALL replace the submit control with Nothing queued

#### Scenario: Dismiss the phone action sheet

- **WHEN** the reader opens the overflow sheet and taps the backdrop or presses Escape
- **THEN** the sheet SHALL close and focus SHALL return to the overflow button

#### Scenario: Show and hide deferred items with an empty queue

- **WHEN** a phone reader has two deferred items on the selected board and has queued no responses
- **THEN** the footer SHALL show Nothing queued alongside the overflow button and the sheet SHALL offer Show deferred (2)
- **AND** tapping it SHALL show deferred items and close the sheet
- **AND** tapping Hide deferred on reopening the sheet SHALL hide the items and close the sheet
