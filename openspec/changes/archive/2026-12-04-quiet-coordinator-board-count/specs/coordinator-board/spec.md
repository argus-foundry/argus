## MODIFIED Requirements

### Requirement: Shared terminal board presentation

The TUI SHALL render task and coordinator boards through the same terminal component. An expanded coordinator board SHALL share the right rail below coordinator details. An open board SHALL remain beside the coordinator terminal in focus mode when the expanded and focus display preference is enabled and the terminal has room. The component SHALL use cell-rendered rounded borders and an animated border and tinted ring for the selected card. Tab count pills, the standalone task board title count pill, and the Plan title count pill SHALL use solid theme blue with plain-cell fallback for pill caps. When the coordinator Board is visible, its title SHALL show a positive attention count as plain text in the normal title style with a space after the Board label. Each tab label and count SHALL be separated by at least one cell when shown together. The title count SHALL include unresolved, nondeferred decisions, FYIs and ready actions, regardless of whether they have been read. A zero attention count SHALL omit the title count. The terminal board SHALL omit the context meter and the status bar SHALL omit the board chip. Existing coordinator controls and Decide response handling SHALL remain available.

#### Scenario: Open either board in the TUI

- **WHEN** Aaron opens a task or coordinator board in the expanded layout
- **THEN** the same board component appears below the corresponding details in the right rail, with colors and borders rendered in terminal cells

#### Scenario: Read a decision without resolving it

- **WHEN** an open attention item is marked read
- **THEN** the board title still includes the item in its count until the item is resolved or deferred

#### Scenario: Toggle the coordinator Plan and Board

- **WHEN** the operator switches between Plan and Board with open attention items
- **THEN** the Plan title shows the attention count in a blue pill and the Board title shows the same count in the normal title style

#### Scenario: Switch to an empty Plan in a narrow pane

- **WHEN** the Plan pane is shown in place of a board and the authoring hint cannot fit
- **THEN** the pane is titled Plan and the authoring hint is omitted
