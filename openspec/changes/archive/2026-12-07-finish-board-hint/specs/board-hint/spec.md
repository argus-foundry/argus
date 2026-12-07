## ADDED Requirements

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

## MODIFIED Requirements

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
