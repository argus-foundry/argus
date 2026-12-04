## MODIFIED Requirements

### Requirement: Shared terminal board presentation

The task rail and coordinator page SHALL render rounded board panels and cards with matching styles. Their outer border and title SHALL use the shared focused pane style while the board has keyboard focus and the shared unfocused pane style otherwise. When a title count pill is displayed, it SHALL use the same blue styling in either focus state. Tabs SHALL show open-item counts, using gradient badges for positive counts and Nerd Font caps when enabled. A 44-column content area SHALL use Dec, FYI, Act and Todo labels. Visible PR state in the task rail SHALL use a green chip, and available board context usage SHALL use a segmented gradient meter.

#### Scenario: Browse an open decision

- **WHEN** the operator expands a structured decision
- **THEN** each option has a numbered display chip and the recommendation has a tinted row, a pastel Recommended chip and an italic pastel-blue rationale where present

#### Scenario: Browse recent resolutions

- **WHEN** the current board has recently resolved items matching the kind filter
- **THEN** their cards show struck-through subjects and gradient check chips without changing the open counts or the open-item cursor

#### Scenario: Animate a selected card

- **WHEN** the selected card has a visible border on the front page and the terminal has focus
- **THEN** the board draws a one-cell tinted ring and cycles the border through violet, indigo, cyan and pastel blue at about six frames per second
- **AND** timer frames update only the visible selected border

#### Scenario: Pause the selected border

- **WHEN** the selected border is hidden or the terminal loses focus
- **THEN** the animation pauses until the border is visible and the terminal has focus again

#### Scenario: Move keyboard focus between panes

- **WHEN** keyboard focus enters or leaves a board in the Tasks or Hera tab
- **THEN** its outer border and title use the shared pane style for the new focus state
- **AND** a visible title count pill retains its blue styling
