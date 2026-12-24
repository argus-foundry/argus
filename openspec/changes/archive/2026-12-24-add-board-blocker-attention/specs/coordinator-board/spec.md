## ADDED Requirements

### Requirement: One blocker rule

A board item SHALL be a blocker when its `blocking` field is true and it is not resolved, not deferred, not sent back, not a todo, not a Task and not of a kind defined as quiet. Read state and a pending trigger SHALL NOT change this. The daemon SHALL apply the rule once and every client SHALL use its result.

#### Scenario: Read but not dealt with

- **WHEN** a blocking action has been read and is still open
- **THEN** it is a blocker

#### Scenario: Not waiting on the person

- **WHEN** a blocking item is deferred, sent back or resolved
- **THEN** it is not a blocker

#### Scenario: Custom kinds

- **WHEN** items of a normal and a quiet custom kind both have `blocking` true
- **THEN** only the normal one is a blocker
