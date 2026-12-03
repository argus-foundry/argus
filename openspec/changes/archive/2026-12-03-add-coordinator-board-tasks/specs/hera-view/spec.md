## ADDED Requirements

### Requirement: Show finished tasks keybinding

The focused TUI Tasks tab SHALL offer the rebindable `hera_board.show_finished` action, default `F`, to toggle Done and Dropped rows. The active binding SHALL appear in the Tasks hint and Help. The command palette SHALL expose the action in the Tasks context, and the README Reference SHALL document the default binding. The action SHALL apply only while Tasks is selected.

#### Scenario: Toggle from the current keymap

- **WHEN** Aaron rebinds Show finished and invokes it on the Tasks tab
- **THEN** the effective key toggles task history, and the hint, Help and palette reflect the active binding
- **AND** the action leaves human-facing tabs and their selection alone

## MODIFIED Requirements

### Requirement: Coordinator board kind tabs

The TUI coordinator board SHALL show a single-row Decisions, FYIs, Actions, Todos, Tasks tab strip, in that order, separated by ` · `. Counts SHALL include open visible items of each kind on that coordinator's board regardless of read state. Human-deferred items are included when deferred visibility is enabled. The Tasks count SHALL include coordinator-deferred tasks. Every label SHALL be followed by one plain space before its count or count box. The selected tab SHALL be a single filled block containing one leading space, label, space, count and one trailing space, using its kind's existing color (decisions blue, FYIs teal, actions orange/brown, todos slate, Tasks a distinct kind color) and contrasting dark text, including when its count is zero. Unselected labels SHALL use normal/dim text followed by one plain unfilled space; nonzero counts SHALL retain a symmetric colored count box with one padding cell on each side, while zero counts SHALL remain dim with no fill or extra trailing padding. Rendering SHALL stay within the panel, abbreviating labels and clipping around the selected tab when necessary; the selected tab SHALL never be clipped entirely out of view at positive widths. Visible strips SHALL NOT begin or end with an orphan separator.

#### Scenario: Mixed board

- **WHEN** a board contains four decisions, three FYIs, two actions, six todos and five open tasks, one of which is coordinator-deferred
- **THEN** the tabs show counts 4, 3, 2, 6 and 5 when all five kinds are visible

#### Scenario: Navigation and selection

- **WHEN** the focused board receives the rebindable previous/next tab action (default Left/Right)
- **THEN** the selected tab moves with clamped endpoints, logs a `[board] tab` change and filters all navigation, expansion, scrolling, reply, clear and copy actions (clear dismisses FYIs/decisions, completes actions/todos as done, and retains resident-call denial) to visible items
- **AND** the selected item is retained if visible, otherwise the first visible item is selected

#### Scenario: Initial and remembered selection

- **WHEN** a coordinator is shown for the first time
- **THEN** Decisions is selected if nonempty, otherwise the first nonempty kind, otherwise Decisions
- **AND** subsequent visits restore the session's chosen tab for that coordinator without persistence

#### Scenario: Pane traversal

- **WHEN** modified arrows are used on the board
- **THEN** the existing pane focus ladder still operates

#### Scenario: Explicit attention jump

- **WHEN** ctrl+g targets a board whose current kind has no attention item
- **THEN** the board selects its first attention item in shared priority order and opens that item's kind tab

#### Scenario: Narrow and empty board

- **WHEN** the panel is narrow or counts are zero
- **THEN** the strip stays inside its rectangle and the selected tab stays represented at every positive width
- **AND** unselected empty counts have no colored fill, while the selected tab retains its filled block

#### Scenario: Selected filled tab in either terminal theme

- **WHEN** any tab is selected on a light or dark terminal background
- **THEN** its padding, label, separating space and count share one kind-colored fill and contrasting dark ink

#### Scenario: Unselected label and count spacing

- **WHEN** an unselected tab is rendered
- **THEN** its normal/dim label is followed by one plain unfilled space and its count or symmetric padded count box
- **AND** a nonzero count retains its kind-colored count box, while a zero count remains dim without a box or extra trailing padding

#### Scenario: Clean truncated boundaries

- **WHEN** the strip cannot fit every abbreviated tab
- **THEN** whole neighboring tabs are omitted around the selected tab without leaving a leading or trailing separator
- **AND** only the selected tab itself is clipped when it cannot fit by itself

### Requirement: Single expanded board item

The TUI board SHALL behave as an accordion. Enter on a collapsed item SHALL expand it, collapse any previously expanded item, and acknowledge the expanded revision as read for human-facing kinds. Enter on the expanded item SHALL collapse it. Cursor movement SHALL NOT change expansion. Refreshes SHALL preserve the expanded item by id while it remains visible. When it leaves the visible list, nothing SHALL remain expanded.

#### Scenario: Expand a different item

- **WHEN** item A is expanded and Aaron presses Enter on collapsed item B
- **THEN** only B is expanded and its displayed revision is marked read

#### Scenario: Collapse the expanded item

- **WHEN** Aaron presses Enter on the expanded item
- **THEN** no item is expanded

#### Scenario: Move without expanding

- **WHEN** Aaron moves the cursor with j/k or arrow keys
- **THEN** the expanded item remains unchanged

#### Scenario: Refresh retains expansion

- **WHEN** the board refreshes and the expanded item still exists
- **THEN** the same item remains expanded by id even if its content or order changes

#### Scenario: Expanded item disappears

- **WHEN** the expanded item leaves the visible list during refresh
- **THEN** no item is expanded, including if that id later returns
