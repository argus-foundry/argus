## MODIFIED Requirements

### Requirement: Answer hand-off and card progress

When the user selects a complete decision answer or queues an individual FYI dismissal, action completion or todo completion, Decide SHALL mark the chosen control, fold the card into a checked receipt and visibly hand focus to the next open card without a queued response. The arrival tag SHALL identify the item kind and its position in the current tab. The sticky progress control SHALL show each tab's current position, one navigable dot per visible item with its status, and previous and next controls that share J/K behavior. Unanswered cards waiting their turn SHALL be visually subdued and clicking a waiting card SHALL activate it. The page SHALL suppress repeated input during answer motion and preserve the active card across live updates. With reduced motion, the hand-off SHALL use an opacity fade only and retain the cue and progress.

#### Scenario: Answer and advance

- **WHEN** a user answers a question with another question open
- **THEN** the chosen option locks in, its card folds into a receipt, and the next question receives focus, an arrival tag and updated progress

#### Scenario: Complete a card by touch on each tab

- **WHEN** a reader taps Done on an action, Dismiss on an FYI, or Done on a todo at phone width
- **THEN** the selected control locks in and the card folds into a checked receipt with Undo
- **AND** the next open card receives focus, its tab-specific arrival tag and updated progress
- **AND** tapping Undo restores the completed card's response controls and open count

#### Scenario: Navigate to a receipt

- **WHEN** a user selects an answered item using K, the previous button or its dot
- **THEN** its folded row is focused with the arrival cue and Enter can reopen it

#### Scenario: A second input and a live invalidation arrive during the fold

- **WHEN** the user tries to answer again during the transition and a live update arrives
- **THEN** only the first answer is queued and the live changes appear with the active card's focus preserved

#### Scenario: Reduced motion

- **WHEN** a user answers with reduced motion enabled
- **THEN** the cards fade without movement and the tag, counter and dots are visible

#### Scenario: Phone toolbar stays below progress

- **WHEN** a user scrolls or advances to the next item at phone width
- **THEN** the board toolbar remains below the full sticky header, including its progress row

### Requirement: Phone decision touch interaction

On phones, the Decide page SHALL keep the submit controls visible and reserve their space outside the board's scrolling area. A touch on an available response control SHALL queue it and run the hand-off when the response completes the card.

#### Scenario: Select choices with the submit bar visible

- **WHEN** the reader scrolls an option on the first decision into view and taps it
- **THEN** Decide SHALL queue the choice, fold the answered card, and hand focus to the next unanswered decision
- **AND** the reader SHALL be able to scroll to and tap a choice on the next card with the submit bar still visible

#### Scenario: Navigate by touch

- **WHEN** the reader taps a dimmed waiting card's heading, an enabled progress arrow, or a progress dot
- **THEN** Decide SHALL activate the corresponding card
