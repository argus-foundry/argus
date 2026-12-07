## ADDED Requirements

### Requirement: Task board focus is exclusive

The task view SHALL draw at most one panel as focused. When focus leaves the task board by any key or click, including to the Tasks rail, the agent terminal, Workspace, the checklist, the Git panel, another task or out of the agent view, the board SHALL use the unfocused border and footer and its item keys SHALL NOT act. The Git panel takes no keyboard focus: clicking it while the board or checklist has focus SHALL return focus to the agent terminal.

#### Scenario: Move from the board to the Tasks rail

- **WHEN** the board has focus and the user moves to the Tasks rail by key or click
- **THEN** only the Tasks rail is drawn focused, the board footer names the focus-right key and `x` clears no board item

#### Scenario: Click the Git panel

- **WHEN** the board has focus and the user clicks the Git panel
- **THEN** the agent terminal has focus and the board is drawn unfocused

#### Scenario: Open another task

- **WHEN** the board has focus and the user switches task, or leaves the agent view and enters it again
- **THEN** the board is drawn unfocused
