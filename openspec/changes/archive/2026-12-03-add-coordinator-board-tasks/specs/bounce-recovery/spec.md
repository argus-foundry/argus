## MODIFIED Requirements

### Requirement: Resume note delivered as an argus system turn

After a resumed session starts, the daemon SHALL deliver a note beginning with `[argus] ` through the idle-gated reliable-notify path so it is never mistaken for the user's message. The note SHALL state that a supervisor restart killed the session at the recorded time and what it was doing. For `parked_question` it SHALL quote the pending question and options as data and instruct the agent to re-ask it with AskUserQuestion. For a coordinator it SHALL list each killed worker and sub-coordinator with name, kind and state at death, and instruct it to resume them with `hera_revive` in waves of at most 3, busy ones first, and to post any open question to its board. It SHALL include the coordinator's role-scoped open Tasks summary from the current board when composing the note. Task subjects and blocker details, question text and option labels SHALL be rendered as quoted single-line data. The note SHALL be delivered under a stable delivery ID, delivery state SHALL be persisted, an undelivered note SHALL be re-queued under the same ID after a daemon restart, and an entry SHALL count as noted only once delivery succeeded. The note SHALL never claim that none of a coordinator's workers were killed. With no recorded team it SHALL say none were recorded, that the record can be incomplete, and to check its roles.

#### Scenario: Re-ask after resume

- **WHEN** an agent killed on a question is resumed
- **THEN** its first turn carries the quoted question and the re-ask instruction, and the existing needs-input detection surfaces it once asked

#### Scenario: Coordinator note lists team

- **WHEN** a coordinator is resumed and 4 of its workers were killed
- **THEN** the note names each with its state and says to revive them with hera_revive

#### Scenario: Resumed coordinator sees current work

- **WHEN** a coordinator resumes after a supervisor restart with an open Task blocked on a release dependency
- **THEN** the note includes its ID, effective state and quoted blocker detail from the current board without changing item state
