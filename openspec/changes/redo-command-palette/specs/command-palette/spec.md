## MODIFIED Requirements

### Requirement: Palette lists actions applicable to the current context

The palette SHALL list every rebindable keymap action from every context, the enumerated Hera pane literal rows, and every available key-less command. Rows for actions applicable to the current context (the focused element's actions, the current tab's own rail or list actions, and the global set) SHALL rank ahead of rows from other contexts. A row from another context SHALL either be invocable through that context's navigator, marked as navigating first, or be shown disabled with a one-line reason. Each row SHALL show the action's label, its category, and its currently resolved key, or no key for a key-less command. In the classic fullscreen agent view, global actions other than the jump switcher SHALL be shown disabled with the reason "leave the agent view first", preserving that view's existing gating.

#### Scenario: Every action is listed

- **WHEN** the palette is opened from any context with an empty query
- **THEN** the "All" category contains a row for every keymap action, and every key-less command whose availability check passes

#### Scenario: Current context ranks first

- **WHEN** the palette is opened from the task list
- **THEN** task-list and global action rows rank ahead of Settings and Hera rail rows for an empty query in the All category

#### Scenario: Agent view keeps its gating

- **WHEN** the palette is opened from the classic agent view
- **THEN** the jump switcher row is enabled and other global action rows are shown disabled with the reason "leave the agent view first"

#### Scenario: Each row shows the action's bound key

- **WHEN** the palette is open
- **THEN** every row displays the action's label, its category, and the key chord currently bound to it

### Requirement: Type-to-filter narrows the row list

The system SHALL narrow and rank the visible rows with a fuzzy matcher as the user types, matching each query word against the row's label, keywords, category, action ID, and bound key. A word SHALL match by word prefix, contiguous substring, subsequence, or (for words of four or more characters) within one edit. Rows SHALL be ranked by match quality, current context, and recent use. The arrow keys SHALL move the cursor among the currently visible rows.

#### Scenario: Synonym finds an action

- **WHEN** the user types `kill`
- **THEN** the destroy-task row is visible

#### Scenario: Typo tolerated

- **WHEN** the user types `archve`
- **THEN** the archive rows are visible

#### Scenario: Search by key

- **WHEN** the user types `ctrl+g`
- **THEN** the jump-to-next-needs-input row is visible

#### Scenario: Arrow keys navigate the filtered list

- **WHEN** the user presses Down/Up while rows are filtered
- **THEN** the cursor moves among the currently visible filtered rows only

### Requirement: Keymap metadata is the primary data source, with a narrow enumerated exception for two Hera pane literal actions

The palette SHALL source its action rows from the `keymap` package's own action metadata (`defaultSpecs`/`actionLabels`/`contextOrder`, plus the action metadata table carrying each action's category, description, keywords, and navigation or disabled rule), the same metadata that generates the `?` help overlay, so a config-driven rebind is reflected in the palette automatically with no separate list to maintain. A test SHALL fail when any keymap action lacks a category, a description, or at least one keyword. A narrow, explicitly enumerated exception exists for exactly two Hera pane-focus actions that are NOT part of the rebindable keymap system (the Ctrl+Z fullscreen toggle and the Ctrl+Y clipboard copy, both hardcoded literal `tcell.Key` cases in the Hera page): these two SHALL appear as fixed rows (their own hardcoded label and literal key, in the Projects & coordinators category) whenever a Hera terminal pane is the focused element. Key-less commands SHALL come from a single command registry. The palette SHALL NOT list any other non-keymap key action beyond this pair (for example, the Cmd/Ctrl+Alt+arrow focus-ladder navigation stays out of scope as pure navigation).

#### Scenario: A rebind is reflected without code changes

- **WHEN** a `[keybindings.<context>]` override changes an action's bound key
- **THEN** the palette's row for that action shows the new key, matching the `?` help overlay

#### Scenario: Fullscreen and copy appear as fixed rows when a Hera pane is focused

- **WHEN** the palette is opened while a Hera coordinator or worker terminal pane holds focus
- **THEN** it lists a "toggle fullscreen" row and a "copy staged clipboard" row (each with their hardcoded key, `ctrl+z` and `ctrl+y`) alongside the keymap-sourced rows

#### Scenario: Missing metadata fails the build

- **WHEN** a new keymap action is added without a category, description, or keyword
- **THEN** the metadata completeness test fails, naming the action

## ADDED Requirements

### Requirement: Browse by category

The palette SHALL group rows into the categories All, Recent, Tasks, Agent view, Projects & coordinators, Board, Files & diff, Settings, Navigation, and Setup & help. At a terminal width of at least 100 columns and a height of at least 20 rows, it SHALL show three columns (category list, rows, details of the selected row: key, description, context, and any disabled reason or navigation note). Otherwise it SHALL show one list with category headers. Tab SHALL move focus between columns, and typed characters SHALL always go to the search field.

#### Scenario: Wide layout

- **WHEN** the palette opens in a 140x40 terminal
- **THEN** the category, row, and details columns are all visible

#### Scenario: Narrow layout

- **WHEN** the palette opens in an 80x24 terminal
- **THEN** a single list with category headers is shown

#### Scenario: Selecting a category

- **WHEN** focus is on the category column and the user selects Board
- **THEN** only Board rows are listed

### Requirement: Cross-context invocation navigates first

Invoking a row from another context that has a navigator SHALL first perform the navigation (switching tab, selecting or opening the target), then invoke the action through the same implementation its key calls. The details pane SHALL state the navigation before invocation. Invoking a disabled row SHALL do nothing except keep the palette open with its reason visible.

#### Scenario: Settings action from the task list

- **WHEN** the user, on the task list, invokes the Settings quick-add action from the palette
- **THEN** the Settings tab becomes active and the quick-add dialog opens

#### Scenario: Disabled row

- **WHEN** the user presses Enter on a diff action with no diff open
- **THEN** nothing is invoked and the reason "open a task's file panel first" is shown

### Requirement: Recently used rows

The palette SHALL remember the last 10 invoked rows, show them under Recent, and rank them first for an empty query. In remote mode the list SHALL be kept only in memory.

#### Scenario: Recent ranks first

- **WHEN** the user invoked the archive action and reopens the palette with an empty query
- **THEN** the archive row is the first row
