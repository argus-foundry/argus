## MODIFIED Requirements

### Requirement: Focus navigation between focusable panels

The agent view SHALL allow focus to move between the terminal panel and the active right-column tab. The right column SHALL show Files or, when available, the selected task's Board. Existing traversal at the visible edges SHALL still apply.

#### Scenario: Move right then left

- **WHEN** focus is on the terminal panel and the user moves focus right
- **THEN** focus moves to the visible right-column tab, and moving focus left returns to the terminal panel

#### Scenario: Edges are clamped

- **WHEN** cross-tab arrows are disabled and the user moves focus left from the terminal panel or right from the visible right-column tab
- **THEN** focus stays unchanged

## ADDED Requirements

### Requirement: Task board in the agent view

The expanded TUI task view SHALL place a Board tab beside Files in the right column for an eligible task or an existing solo board owner. Files SHALL be the default. The Board tab SHALL let the user browse open items by kind and open Decide on the selected task board or selected item. A rebindable, discoverable action SHALL open Decide on the current task board from either layout. In full-screen focus mode the side column SHALL be collapsed and a positive task-board attention count SHALL be visible in the status bar. Layout toggles SHALL preserve terminal focus rules and SHALL NOT alter board items.

#### Scenario: Board arrival while using Files

- **WHEN** the selected task posts its first board item while the user is typing or viewing Files
- **THEN** the Board count refreshes without changing terminal width, active tab, or input focus

#### Scenario: Open a selected item

- **WHEN** the user selects a board item in the right column and opens Decide
- **THEN** Decide opens on the same task board and focuses that item

#### Scenario: Full-screen focus mode

- **WHEN** the user enters focus mode on a task with open items needing attention
- **THEN** the terminal uses the full pane width, the status bar shows the task's attention count, and the user can open Decide without expanding the right column

#### Scenario: Switch tasks

- **WHEN** the user switches from a task with a populated board to another task
- **THEN** the right column and status bar use only the new task's board state
