## ADDED Requirements

### Requirement: Discover artifacts in the terminal agent Workspace pane

The TUI's right-hand agent pane SHALL be titled Workspace and SHALL retain its changed-file and diff behavior. It SHALL also show an expandable virtual Artifacts folder with a distinct glyph and theme color whenever the active task has registered artifacts. The folder and its entries SHALL be visually and behaviorally distinct from actual worktree paths. Local and remote TUI modes SHALL use the existing task manifest and artifact viewer.

#### Scenario: Artifacts without git changes
- **WHEN** the active task has registered artifacts but no changed files or no git worktree
- **THEN** the Workspace pane lists the Artifacts folder and its entries can be expanded and selected without requiring git results

#### Scenario: Open an artifact or a changed file
- **WHEN** the user activates a registered entry from the Workspace list
- **THEN** the existing artifact viewer handles the selected entry
- **AND** activating a changed file still opens its diff; diff navigation does not treat virtual rows as git paths

#### Scenario: Empty manifest or task switch
- **WHEN** the current task's manifest is empty, or the user switches tasks before a manifest read finishes
- **THEN** an empty manifest yields no Artifacts folder and no late result from the previous view may populate the current task's pane

#### Scenario: New artifact arrives
- **WHEN** the agent registers an artifact while its Workspace pane is open
- **THEN** the folder updates on a bounded background refresh without blocking input or resetting an unchanged selection
