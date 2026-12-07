# board-hint Specification

## Purpose
Remind an unattended Argus agent of the board on turns the person did not start, so a question or report does not go unseen in chat.
## Requirements
### Requirement: Hint on unattended turns

When a Claude-family Argus session starts a turn the person did not start and a trigger applies, Argus SHALL attach context reading "Consider using the Argus board if it makes sense to do so." followed by a short reason, recorded in the transcript as additional context. The hint SHALL NOT block, drop or rewrite the prompt. Nothing SHALL be attached to a prompt the person sent, to a delivery into a running turn, outside an Argus task, or when the transcript cannot be read.

#### Scenario: A bridge-delivered doorbell

- **WHEN** the argus-bridge mod submits a doorbell to an idle session and a trigger applies
- **THEN** the prompt enters unchanged with the hint as added context

#### Scenario: The person sends the prompt

- **WHEN** the person submits their own prompt
- **THEN** no hint is attached

### Requirement: Argus's own typed notices are automated

A prompt or transcript row SHALL count as automated, even when recorded as typed by a human, when its text starts with `[argus]` or `[hera from `, carries an `[argus-delivery:…]` marker on a line of its own, or carries the notifier's unsent-text annotation. Other messages the person typed or queued, local commands, shell input, interrupts, rejected tool calls and answered questions SHALL count as the person speaking.

#### Scenario: A typed Hera doorbell is not the person

- **WHEN** the agent asked a question and a `[hera from …]` doorbell is then typed into the session
- **THEN** the question still counts as unanswered and the hint is attached

#### Scenario: Prose that mentions the marker

- **WHEN** the person types a message that mentions `[argus-delivery:` within a sentence
- **THEN** it counts as the person speaking

### Requirement: Triggers

The hint SHALL fire when the agent's last reply asked the person something (an AskUserQuestion call, or final text ending in a question mark) and the person has said nothing since. Otherwise it SHALL fire when the starting turn is at least the Nth consecutive turn without a message from the person and their last message is more than M minutes old, at most once until the person speaks again. Neither SHALL fire when the agent has successfully posted or updated a board item since the person's last message.

#### Scenario: The person answered

- **WHEN** the person replied after the agent's question and an automated turn starts
- **THEN** no hint is attached

#### Scenario: Rapid doorbells while the person was active

- **WHEN** many automated turns start 1 minute after the person's last message
- **THEN** no away hint is attached

#### Scenario: The person is away

- **WHEN** the third automated turn in a row starts 10 minutes after the person's last message
- **THEN** the hint is attached, and the fourth turn gets no away hint

#### Scenario: Already on the board

- **WHEN** the agent called `hera_board_post` since the person's last message
- **THEN** no hint is attached

### Requirement: Configurable

`[board.hint]` in config.toml SHALL provide `enabled` (default true), `turns` (default 3, at least 1) and `away_minutes` (default 5, at least 0); an out-of-range value SHALL fall back to its default. The mod SHALL load only into Claude-family sessions while the bridge, the board and the hint are all enabled. Changes apply to new sessions.

#### Scenario: Hint turned off

- **WHEN** `[board.hint] enabled = false`
- **THEN** a new session loads argus-bridge and not argus-hint

### Requirement: Logged without message text

Each attached hint SHALL be reported to the daemon and logged with its task, session, trigger, prompt origin, turn count and minutes away. The report SHALL carry no message text, and a failed report SHALL NOT delay or change the turn.

#### Scenario: A hint fires

- **WHEN** a hint is attached
- **THEN** the daemon logs one line naming the trigger and session

#### Scenario: A report carrying free text

- **WHEN** a report's trigger is unknown or its session or origin is not a short identifier
- **THEN** the daemon rejects it and logs nothing from it

