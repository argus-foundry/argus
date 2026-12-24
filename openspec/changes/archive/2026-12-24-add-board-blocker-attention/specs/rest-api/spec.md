## ADDED Requirements

### Requirement: Blocker counts

`GET /api/hera` SHALL carry `board_blockers` on a coordinator role with at least one blocker while `ui.coordinator_board` is on, and omit it otherwise. `GET /api/hera/board/decision-counts` SHALL carry `blocking` on each board that has blockers and as a total. Board item projections SHALL carry `blocker: true` on blockers. Existing counts SHALL be unchanged. Roster and badge reads SHALL use the daemon's cached attention and add no database work.

#### Scenario: Read blocker

- **WHEN** a coordinator's only blocking action has been read
- **THEN** the roster reports `board_unread` 0 and `board_blockers` 1

#### Scenario: No blockers

- **WHEN** a board has no blockers
- **THEN** no `board_blockers` or `blocking` field is sent for it
