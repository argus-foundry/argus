## MODIFIED Requirements

### Requirement: Fold complete queued responses

The page SHALL fold a complete queued response to a row showing the item number, readable subject and queued response, including at phone width. Clicking the row or pressing Enter on the focused or active row SHALL reopen it. Moving to another item, tab or coordinator SHALL fold it again. Undo and the X shortcut SHALL clear the queued response. An invalid, stale, unconfirmed or failed response SHALL remain expanded for editing or retry.

#### Scenario: Queue and reopen a complete option

- **WHEN** the user moves to a decision with J and picks an option with its number key
- **THEN** the card folds to a receipt, and Enter on that row reopens it for editing after the transition

#### Scenario: Move away and undo

- **WHEN** the user moves away from a reopened response and later undoes it
- **THEN** the row folds on departure, then expands and is removed from the queue on undo

## ADDED Requirements

### Requirement: Answer hand-off and card progress

When the user selects a complete decision answer, Decide SHALL mark the chosen option, fold the card into a checked receipt and visibly hand focus to the next unanswered card. The sticky progress control SHALL show each tab's current position, one navigable dot per visible item with its status, and previous and next controls that share J/K behavior. Unanswered cards waiting their turn SHALL be visually subdued and clicking a waiting card SHALL activate it. The page SHALL suppress repeated input during answer motion and preserve the active card across live updates. With reduced motion, the hand-off SHALL use an opacity fade only and retain the cue and progress.

#### Scenario: Answer and advance

- **WHEN** a user answers a question with another question open
- **THEN** the chosen option locks in, its card folds into a receipt, and the next question receives focus, an arrival tag and updated progress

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
