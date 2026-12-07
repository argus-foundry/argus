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

`[board.hint]` in config.toml SHALL provide `enabled` (default true), `turns` (default 3, at least 1) and `away_minutes` (default 5, at least 0); an out-of-range value SHALL fall back to its default. The mod SHALL load only into Claude-family sessions while the bridge, the board and the hint are all enabled; those sessions apply changes when new. Codex deliveries SHALL honor the board and hint settings at delivery time.

#### Scenario: Hint turned off

- **WHEN** `[board.hint] enabled = false`
- **THEN** a new Claude session loads argus-bridge and not argus-hint, and Codex deliveries are unchanged

### Requirement: Logged without message text

Each attached hint SHALL be logged by the daemon with its task, trigger, turn count and minutes away, plus the session and prompt origin for Claude or the backend for Codex. The log SHALL carry no message text, and a failed report SHALL NOT delay or change the turn. A Codex hint SHALL be logged once its delivery is acknowledged.

#### Scenario: A hint fires

- **WHEN** a hint is attached
- **THEN** the daemon logs one line naming the trigger

#### Scenario: A report carrying free text

- **WHEN** a report's trigger is unknown or its session or origin is not a short identifier
- **THEN** the daemon rejects it and logs nothing from it

### Requirement: Argus marks the text it originates

Text Argus sends into a session on its own or an agent's behalf SHALL start with `[argus] ` or `[hera from `: REST `/notify` deliveries, the coordinator context-budget nudge, the TUI bounce instruction, the cross-CLI handoff seed, `task_send_input` from an Argus agent, and the launch prompt of a task created by a tagged agent (`task_create`, `task_start`), by `hera_spawn_worker`, by the plan-DAG or by a schedule. A task name derived from the prompt SHALL NOT carry the marker. A slash or `!` command SHALL be sent unchanged. Raw input from the person's clients SHALL NOT be changed.

#### Scenario: A plugin delivery without a marker

- **WHEN** a `/notify` delivery's text is "CI finished"
- **THEN** the session receives "[argus] CI finished"

#### Scenario: A worker is spawned by an agent

- **WHEN** `hera_spawn_worker` starts a task
- **THEN** its launch prompt starts with `[argus] `

#### Scenario: A person types in a client

- **WHEN** input arrives from the TUI, web or macOS client
- **THEN** the bytes reach the session unchanged

### Requirement: Agent input is told apart from the person's

Claude and Codex launches SHALL tag their Argus MCP connection with their task ID. `task_send_input` over a tagged connection SHALL write with system origin and prefix the text with `[argus] from task <name>: `. Over an untagged connection the text SHALL be written unchanged with user origin.

#### Scenario: A coordinator nudges a worker

- **WHEN** an Argus agent calls `task_send_input`
- **THEN** the worker receives marked text and its last user input time does not change

#### Scenario: A voice assistant relays the person

- **WHEN** an untagged local caller calls `task_send_input`
- **THEN** the text is typed unchanged as the person's

### Requirement: Codex deliveries carry the hint

When Argus delivers marked text (a reliable-notify delivery or an agent's `task_send_input`) to a Codex session with no turn running, and a trigger applies to the history in the session's rollout, Argus SHALL append the hint and its reason to the same line, after the text. Triggers, the board-post skip, the once-per-streak limit and the thresholds SHALL match those for Claude. An unreadable or missing rollout SHALL mean no hint, and the delivery SHALL proceed unchanged. Other non-Claude backends SHALL receive their text unchanged.

#### Scenario: An unanswered question

- **WHEN** a Codex agent's last reply asked a question and a Hera doorbell is delivered
- **THEN** the typed line is the doorbell followed by the hint

#### Scenario: The person is present

- **WHEN** the person's last message is 1 minute old and no question is pending
- **THEN** the doorbell is typed unchanged

#### Scenario: A turn is running

- **WHEN** a delivery arrives while the Codex turn has not completed
- **THEN** no hint is appended

