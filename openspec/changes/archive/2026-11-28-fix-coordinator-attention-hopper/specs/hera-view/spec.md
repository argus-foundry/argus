## MODIFIED Requirements

### Requirement: Board hint and mailbox presentation

The Hera TUI SHALL render the coordinator-board focus-aware muted hint on a reserved bottom interior row, clipping at narrow widths and scrolling items above it, including when empty. Its rebindable labels SHALL track the active keymap. Mailbox markers on orchestrator headers and bridging sub-coordinator rows SHALL keep the envelope glyph and take their color from the most urgent open attention item, graded through the shared attention predicate: red for an open blocking action, orange for an open decision or a ready non-blocking action, blue when only FYIs are open. A coordinator whose open items are only todos and/or trigger-pending actions SHALL show the normal coordinator marker with its existing style. The color SHALL retain selected-row attributes. With coordinator-board attention enabled, the next-needs-input jump hotkey SHALL include every coordinator with a colored attention envelope, using the same shared attention predicate: unread, unresolved, non-deferred decisions, ready actions (blocking or not), and FYIs. Existing worker needs-input and coordinator own blocked/needs-input signals SHALL remain candidates independently of board attention. Jump traversal, attention counts, fold reveal and excursion identity tracking SHALL agree on this eligibility, deduplicating coordinators with multiple signals. A jump SHALL select the exact coordinator header or nested bridge representing its board.

#### Scenario: Board focus changes

- **WHEN** focus moves from the rail or coordinator pane to the board
- **THEN** the hint changes from open-board and plan shortcuts to item actions, plan and the actual Ctrl+Q back shortcut

#### Scenario: Short and narrow board

- **WHEN** a board has little space or many items
- **THEN** its single muted hint clips within the reserved bottom row and items never paint over it

#### Scenario: Selected unread coordinator

- **WHEN** an unread coordinator header or bridging sub-coordinator row is selected
- **THEN** only its mailbox glyph takes the urgency color and its selected-row attributes remain intact

#### Scenario: Blocking action

- **WHEN** a coordinator has an open blocking action, with or without other items
- **THEN** its envelope is red

#### Scenario: Decision or ready action

- **WHEN** the most urgent open item is a decision or a ready non-blocking action
- **THEN** its envelope is orange

#### Scenario: FYI only

- **WHEN** the only open attention items are FYIs
- **THEN** its envelope is blue

#### Scenario: Quiet items only

- **WHEN** a coordinator's open items are only todos and/or trigger-pending actions
- **THEN** it shows no envelope and the normal coordinator marker

#### Scenario: Blocking action makes a jump target

- **WHEN** a coordinator's only attention item is a blocking action
- **THEN** the next-needs-input jump selects that coordinator and opens its board without marking the item read

#### Scenario: FYI makes a jump target

- **WHEN** a coordinator's only attention items are FYIs
- **THEN** the next-needs-input jump selects that coordinator

#### Scenario: Quiet or acknowledged items do not make a jump target

- **WHEN** a coordinator has only read, resolved, deferred, todo or trigger-pending items and no own needs-input signal
- **THEN** board attention contributes no hopper candidate or excursion identity

#### Scenario: Folded nested coordinator cycles alongside workers

- **WHEN** a folded nested coordinator has an attention-worthy board and a worker elsewhere needs input
- **THEN** repeated jumps reach both, expand ancestors and select the nested coordinator's exact bridge without duplicate targets for its own needs-input signal

#### Scenario: Coordinator-board attention disabled

- **WHEN** coordinator-board attention is disabled
- **THEN** board-only candidates are excluded while worker and coordinator own needs-input signals still qualify
