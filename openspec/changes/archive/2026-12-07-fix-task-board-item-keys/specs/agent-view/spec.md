## ADDED Requirements

### Requirement: Task board item controls

A focused task board SHALL honor every item control of the coordinator board through the same active `hera_board` bindings: tab and item movement, Enter expansion marking a human-facing item read, reply, clear, defer, deferred visibility, finished visibility, copy, Start it, numbered decision answers and Decide. Reply SHALL paste the item subject and id followed by two newlines into the task agent's composer with user input origin, focus the terminal and submit nothing. While the task board has focus, none of these keys SHALL reach the agent terminal, and Escape SHALL return focus to the terminal.

The status bar SHALL list the board's keys while the task board has focus. An unfocused task board SHALL show how to focus it.

#### Scenario: Dismiss an FYI

- **WHEN** the user presses `x` on an open FYI in the focused task board
- **THEN** the FYI is resolved by the human, it leaves the panel and the agent terminal receives no input

#### Scenario: Reply from the task board

- **WHEN** the user presses `r` on an item in the focused task board of a live session
- **THEN** the task agent's composer holds the reply prefix, the terminal has focus and nothing is submitted

#### Scenario: Unfocused task board

- **WHEN** the task board is visible while the agent terminal has focus
- **THEN** its footer names the focus-right key
