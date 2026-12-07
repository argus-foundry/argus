## ADDED Requirements

### Requirement: Right rail width with the task board

With the persistent Tasks layout enabled and the current task's board visible, the right rail SHALL take about 25% of the window width, never less than 38 columns, and the terminal SHALL use the remaining content width. When no board is visible, the right rail SHALL keep its Git-only width. The terminal's PTY geometry SHALL follow its actual inner rectangle under the existing minimum-size rules.

#### Scenario: Board visible

- **WHEN** a board-capable task is selected in the persistent Tasks layout on a 240-column window
- **THEN** the right rail is about 60 columns wide and holds the board

#### Scenario: No board

- **WHEN** a Hera worker is selected, or the Tasks board setting is off
- **THEN** the right rail keeps its narrower Git-only width
