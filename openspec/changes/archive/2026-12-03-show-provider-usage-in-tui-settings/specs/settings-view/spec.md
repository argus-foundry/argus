## ADDED Requirements

### Requirement: TUI Settings displays provider usage limits

The TUI SHALL provide a read-only **Usage Limits** category in Settings. It SHALL show the available Claude Code five-hour and weekly windows for each configured Claude account and the default Codex account's weekly window. A valid reading SHALL show its percent used and reset in local date and time when known. A valid reading with no known reset SHALL still show its percent used and identify the reset as unavailable. Missing or expired windows SHALL be identified as unavailable.

#### Scenario: Both Claude windows are available

- **WHEN** the daemon has valid five-hour and weekly readings for a Claude account
- **THEN** Usage Limits shows both windows and their reset times under that account, separately from other accounts

#### Scenario: Codex is depleted without a reset timestamp

- **WHEN** the daemon has a valid Codex weekly reading of 100% used and no known reset
- **THEN** Usage Limits shows 100% used and indicates that the reset time is unavailable

#### Scenario: A window resets while visible

- **WHEN** a displayed window's known reset time passes without a new reading
- **THEN** Usage Limits no longer presents the pre-reset percentage as current, even if another window is still valid

### Requirement: TUI Usage Limits reads daemon caches only

The TUI SHALL fetch the daemon's cached provider readings asynchronously when the category becomes visible and periodically while it remains visible. Local daemon mode SHALL work independently of the HTTP API setting, and remote TUI SHALL use the existing authenticated usage endpoint. Reads SHALL NOT trigger provider probes, sign-in lookups, or task creation.

#### Scenario: Daemon cache cannot be read

- **WHEN** the TUI is running without a daemon, connected to a daemon without the usage read method, or cannot fetch the snapshot
- **THEN** Usage Limits indicates that usage is unavailable and the rest of Settings remains navigable

#### Scenario: The daemon cache changes while the category is visible

- **WHEN** a new reading is cached by the daemon while Usage Limits remains visible
- **THEN** the category refreshes to reflect the reading without starting any provider probes

## MODIFIED Requirements
### Requirement: Category rail navigation

The view SHALL present a fixed set of built-in categories (System, Sandbox, Projects, Backends, Usage Limits, Schedules, Knowledge Base, Remote API, Appearance, Logs) in a left rail and let the user move focus between the rail and the right pane. Selecting a category SHALL load that category's rows into the pane and reset the row cursor to the top.

#### Scenario: Default focus and category on open

- **WHEN** the Settings View is created
- **THEN** the active category is System and input focus is on the right pane

#### Scenario: Moving focus to the rail and back

- **WHEN** focus is on the pane and the user presses Left (or `h`)
- **THEN** focus moves to the rail
- **WHEN** focus is on the rail and the user presses Right (or `l`) or Enter
- **THEN** focus moves back to the pane

#### Scenario: Selecting a different category

- **WHEN** focus is on the rail and the user moves the rail cursor to another category
- **THEN** the active category changes, the pane renders that category's rows, and the row cursor resets to the first row

#### Scenario: Vim aliases for navigation

- **WHEN** the user presses `j` or `k`
- **THEN** the cursor moves down or up respectively, in either the rail (when rail-focused) or the row list (when pane-focused)

