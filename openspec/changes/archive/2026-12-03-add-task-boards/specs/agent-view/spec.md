## MODIFIED Requirements

### Requirement: Focus navigation between focusable panels

The agent view SHALL allow focus to move between the terminal and the visible interactive panes in the right column, including Files and Board when present. Existing traversal at the visible edges SHALL still apply.

#### Scenario: Move right then left

- **WHEN** focus is on the terminal panel and the user moves focus right
- **THEN** focus moves into the visible right column, and moving focus left returns to the terminal panel

#### Scenario: Edges are clamped

- **WHEN** cross-tab arrows are disabled and the user moves focus left from the terminal panel or right from the right column
- **THEN** focus stays unchanged

## ADDED Requirements

### Requirement: Task board in the agent view

The expanded TUI task view SHALL widen the right column when the board is open and show a vertical split with the task's Git and GitHub area above the board. File browsing and diff access SHALL remain available. In full-screen focus mode the right column SHALL contain only the board when open. The persistent left task navigation SHALL continue to obey its own setting. The board SHALL let the user browse the current task's open items by kind and open Decide on the board or a selected item.

The TUI SHALL persist a display preference with the choices On demand, Expanded view, and Expanded and focus views. Expanded view SHALL be the default. The preference SHALL control initial visibility for tasks with a board. A discoverable, rebindable action SHALL toggle the current task's board in either layout. The override SHALL remain scoped to that task for the TUI session and apply across zoom changes. Toggling or previewing an empty board SHALL NOT create board storage. Hiding a focused board SHALL return focus to the terminal. Layout changes SHALL NOT alter board items.

A positive current-task board attention count SHALL remain visible in the status bar whether the board is open or closed and SHALL follow Decide attention rules. An incoming item SHALL update the count without reopening a hidden rail or taking focus. A discoverable, rebindable Decide action SHALL open the current task's board from either layout when a board exists.

#### Scenario: Expanded right rail

- **WHEN** the board is visible in the expanded layout
- **THEN** the right rail is wider than the closed layout and shows the Git and GitHub area above the board

#### Scenario: Board arrival with the board closed

- **WHEN** the selected task posts an item needing attention while the board is closed
- **THEN** the count refreshes without opening the rail, changing terminal width, or moving input focus

#### Scenario: Open a selected item

- **WHEN** the user selects a board item in the right column and opens Decide
- **THEN** Decide opens on the same task board and focuses that item

#### Scenario: Keep the board in focus mode

- **WHEN** Expanded and focus views is enabled and the user enters focus mode on a task with a visible board
- **THEN** the board remains in the right rail, the upper Git and GitHub area is collapsed, and the left task navigation follows its own preference

#### Scenario: Show the board on demand

- **WHEN** the user toggles a closed board open in focus mode and later toggles it closed
- **THEN** the right rail appears and collapses without a zoom change, and the status bar still shows any positive attention count

#### Scenario: Narrow terminal

- **WHEN** the terminal becomes too narrow to show the requested board rail alongside a usable terminal pane
- **THEN** the rail collapses while retaining the attention count and direct Decide action, and returns when the available width recovers

#### Scenario: Switch tasks

- **WHEN** the user switches from a task with a populated board to another task
- **THEN** the right column and status bar use only the new task's board state and the previous task's toggle does not carry over
