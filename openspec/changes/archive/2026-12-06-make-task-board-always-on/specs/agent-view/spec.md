## MODIFIED Requirements

### Requirement: Task board in the agent view

When the Tasks board preference is enabled, the TUI task view SHALL always show the current task's board in the right rail for every task that can own a board: an unarchived ordinary task without a team binding, or the owner of a solo or coordinator board. A task with no board yet SHALL show an empty board and SHALL NOT create board storage. Hera workers and freelancers have no task board and SHALL keep the right rail without a board. There SHALL be no per-task toggle and no display preference.

In the split layout the right rail SHALL be divided into equal halves: the task's Git and GitHub area with Workspace in the top half, and the board in the bottom half. The agent checklist, when shown, SHALL sit in the bottom half above the board. In full-screen focus mode the right rail SHALL contain only the board. File browsing and diff access SHALL remain available in the split layout. The persistent left task navigation SHALL continue to obey its own setting. The board SHALL let the user browse the current task's items by kind and open Decide on the board or a selected item. Layout changes SHALL NOT alter board items.

A positive current-task board attention count SHALL remain visible whenever the board is collapsed for lack of room and SHALL follow Decide attention rules. An incoming item SHALL update the board without taking focus. A discoverable, rebindable Decide action SHALL open the current task's board from either layout when a board exists.

#### Scenario: Expanded right rail

- **WHEN** the board is visible in the split layout
- **THEN** the right rail is wider than the layout without a board and shows Git and GitHub with Workspace in its top half and the board in its bottom half

#### Scenario: Keep the board in focus mode

- **WHEN** the user enters full-screen focus mode on a board-capable task
- **THEN** the right rail shows only the board, the Git and GitHub area is collapsed, and the left task navigation follows its own preference

#### Scenario: Task without a board yet

- **WHEN** the user opens a plain task that has never posted a board item
- **THEN** the right rail shows an empty board reading "No open board items", and no board is created

#### Scenario: First item arrives

- **WHEN** a plain task posts its first board item while its agent view is open
- **THEN** the item appears in the already-visible board without moving input focus or changing terminal width

#### Scenario: Board arrival with the board closed

- **WHEN** the selected task posts an item needing attention while the board is collapsed for lack of room
- **THEN** the count refreshes without reopening the rail, changing terminal width, or moving input focus

#### Scenario: Show the board on demand

- **WHEN** the user turns the Tasks board setting off and later back on while a board-capable task is open
- **THEN** the right rail disappears and returns without a zoom change, and the status bar still shows any positive attention count

#### Scenario: Hera worker

- **WHEN** the user opens a Hera worker's agent view
- **THEN** no board appears and the right rail keeps its Git and Workspace layout

#### Scenario: Open a selected item

- **WHEN** the user selects a board item in the right rail and opens Decide
- **THEN** Decide opens on the same task board and focuses that item

#### Scenario: Narrow terminal

- **WHEN** the terminal becomes too narrow to show the board rail alongside a usable terminal pane
- **THEN** the board collapses while retaining the attention count and direct Decide action, and returns when the available width recovers

#### Scenario: Switch tasks

- **WHEN** the user switches from a task with a populated board to another task
- **THEN** the right rail and status bar show only the new task's board state, and nothing carries over from the previous task

### Requirement: Tasks board enable preference

The TUI SHALL expose a persistent Tasks board toggle under Settings → Appearance. It SHALL default to enabled and SHALL be the only control over Tasks board visibility. Disabling it SHALL hide the Tasks board in both agent layouts, including task previews. Re-enabling it SHALL show the board again on every board-capable task. The change SHALL apply without restarting and SHALL preserve Hera board availability. Settings SHALL NOT offer a Tasks board display preference, and a leftover `ui.task_board_display` value or `agent.task_board` keybinding SHALL be ignored.

#### Scenario: Existing settings

- **WHEN** the toggle has never been saved
- **THEN** the Tasks board shows on every board-capable task

#### Scenario: Disable and re-enable

- **WHEN** the user turns the Tasks board off and then back on in Settings
- **THEN** the board is hidden while off and shows again when enabled, within the same running TUI

#### Scenario: Persist selection

- **WHEN** the user saves the Tasks board toggle and reopens Settings or restarts the TUI
- **THEN** the saved state is used

#### Scenario: Leftover display preference

- **WHEN** `config.toml` still sets `ui.task_board_display` or binds `agent.task_board`
- **THEN** the TUI starts normally and the board follows only the Tasks board toggle
