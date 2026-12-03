## ADDED Requirements

### Requirement: Note-only feedback on work items

A non-whitespace note typed on an open action or todo SHALL queue a comment when no work action is selected. It SHALL appear in review and copy, count as one queued response, and leave the open count unchanged. The page SHALL submit comment-only feedback through the owning role's receipt-backed endpoint. Explicit Done, Dropped and Start it selections SHALL carry their notes under the existing work action semantics. Revisions SHALL preserve the note and require reconfirmation before sending.

#### Scenario: Submit a note by itself

- **WHEN** Aaron types instructions on an action or todo without selecting a work action
- **THEN** Submit enables, Copy responses includes the instructions, and the board owner receives them while the item stays open.

#### Scenario: Recover a note after closure

- **WHEN** the coordinator closes an item with an undelivered work note
- **THEN** the note survives refresh and reload in the collapsed recovery row, where Aaron can copy or discard it without blocking other responses.
