## ADDED Requirements

### Requirement: Filter changed files in the Workspace pane

The TUI task view SHALL provide a rebindable Workspace filter action, defaulting to `/`, while the Workspace pane has focus. While editing, typed and pasted text SHALL narrow the current task's changed files by case-insensitive relative-path substring matches (all whitespace-separated terms must match). The filter SHALL include files inside collapsed directories, use the existing changed-file scope, and SHALL NOT perform Git or filesystem work synchronously on the UI thread. Matching rows SHALL show relative paths and retain normal file navigation and actions. Registered artifacts SHALL remain separate and unfiltered.

#### Scenario: Filter a changed file inside a collapsed directory

- **WHEN** the Workspace pane is focused and the user presses `/` and types a query matching a changed file inside a collapsed directory
- **THEN** the file appears by its relative path without having to expand the directory
- **AND** nonmatching changed files are omitted

#### Scenario: Confirm or clear the filter

- **WHEN** the user presses Enter while editing
- **THEN** the query remains visible and active, and subsequent navigation and file actions act on the filtered list
- **WHEN** the user presses Esc while editing or while a query is active in the focused Workspace pane
- **THEN** the filter clears, the normal tree returns, and the task view stays open

#### Scenario: No files match

- **WHEN** the changed-file inventory has loaded and no files match the query
- **THEN** the Workspace indicates that no changed files match
- **AND** file actions do not target a hidden row

#### Scenario: The filter is scoped to the active task and pane

- **WHEN** the user switches tasks
- **THEN** the next task starts with no Workspace filter and any late search results from the previous task are ignored
- **WHEN** the user types `/` with the agent terminal focused
- **THEN** it keeps its existing terminal behavior
