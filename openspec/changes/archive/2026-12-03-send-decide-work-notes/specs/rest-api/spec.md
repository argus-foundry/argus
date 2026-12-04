## ADDED Requirements

### Requirement: Board work comment responses

The retry-safe FYI actions endpoint SHALL accept `comment` with a non-whitespace note and no choice or annotations for open board actions and todos, including started todos. It SHALL return `commented` and commit the receipt and board owner's notice atomically. A comment SHALL leave the item revision, start state and resolution unchanged. Existing ownership, visibility, revision, and receipt replay checks SHALL apply.

#### Scenario: Retry a work comment after closure

- **WHEN** a work comment is accepted and its identical action ID and payload are retried after closure
- **THEN** the original commented receipt is returned and exactly one coordinator notice exists for that response.

#### Scenario: Submit new feedback after closure

- **WHEN** a new work comment targets an already-resolved action or todo
- **THEN** the response is invalid with the resolved item and no new feedback delivery.
