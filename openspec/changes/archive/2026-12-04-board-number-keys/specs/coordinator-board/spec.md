## ADDED Requirements

### Requirement: Numbered decision answers on focused TUI boards

The local TUI SHALL support configurable board shortcuts defaulting to `1`–`9` for selecting the corresponding structured option on an open decision. The shortcuts SHALL operate on the selected item in the focused coordinator or task Board. The TUI SHALL use the existing decision answer transaction with the option ID and displayed item revision.

#### Scenario: Answer a selected decision

- **WHEN** a focused local board has an open structured decision selected and the operator presses the binding for an available option
- **THEN** the TUI submits that option whether the decision is expanded or collapsed and briefly confirms a successful answer in the status bar

#### Scenario: Ineligible shortcut

- **WHEN** the bound option position is out of range, the selection is missing, resolved, lacks structured options, or is a different kind of item
- **THEN** the TUI logs the skipped action without changing the board

#### Scenario: Remote board

- **WHEN** the remote TUI handles a decision option shortcut
- **THEN** the shortcut remains inert like the Decide launcher

#### Scenario: Shortcut discovery

- **WHEN** a focused local board has an open decision with structured options selected
- **THEN** the footer shows the pick hint when the full hint fits, and the help overlay lists the configured bindings

### Requirement: Resolved items on terminal board tabs

On terminal Decisions, FYIs, Actions and Todos tabs, the Show finished binding SHALL toggle the selected kind's resolved history below open items. History SHALL be hidden by default and SHALL remain visible in compact layouts when enabled. Toggling history SHALL preserve open counts and open selection.

#### Scenario: Reveal and hide a resolved item

- **WHEN** the operator toggles Show finished on a terminal board tab
- **THEN** eligible resolved rows appear below open rows, and toggling again hides them

## MODIFIED Requirements

### Requirement: Focus-aware board hint row

The TUI SHALL reserve the bottom interior row of every visible board for a single muted hint, including empty boards. Unfocused coordinator boards SHALL show `⌘→ open board · p plan`. Focused boards SHALL include Show finished on every tab. Rebindable labels SHALL come from the active keymap. Structural focus, Enter and back labels SHALL reflect the actual fixed keys. The Tasks hint SHALL omit clear, defer and deferred-visibility controls and continue to show tab, movement, expansion and browser controls where available. Items SHALL scroll above the hint. Narrow panes SHALL display complete hints within the available cells.

#### Scenario: Unfocused and empty board

- **WHEN** the coordinator board is visible without focus, including with no open items
- **THEN** the bottom interior row shows the muted open-board and plan hint

#### Scenario: Focused board with many items

- **WHEN** focus enters a coordinator board whose items exceed its height
- **THEN** the hint row offers Show finished alongside the existing board actions applicable to the tab while the selected item scrolls above it

#### Scenario: Rebound action

- **WHEN** a board action is rebound in the active keymap
- **THEN** the hint uses the new binding for that action

#### Scenario: Narrow board

- **WHEN** the board is narrower than its hint text
- **THEN** complete hints fit on the reserved row without overwriting the border or item content

### Requirement: Shared terminal board presentation

The TUI SHALL render task and coordinator boards through the same terminal component. An expanded coordinator board SHALL share the right rail below coordinator details. An open board SHALL remain beside the coordinator terminal in focus mode when the expanded and focus display preference is enabled and the terminal has room. The component SHALL use cell-rendered rounded borders and an animated border and tinted ring for the selected card. Tab count pills and the title count pill SHALL use the same solid theme blue with plain-cell fallback for pill caps. Each tab label and count SHALL be separated by at least one cell when shown together. The title count SHALL include unresolved, nondeferred decisions, FYIs and ready actions, regardless of whether they have been read. A zero attention count SHALL omit the title pill. The terminal board SHALL omit the context meter and the status bar SHALL omit the board chip. Existing coordinator controls and Decide response handling SHALL remain available.

#### Scenario: Open either board in the TUI

- **WHEN** Aaron opens a task or coordinator board in the expanded layout
- **THEN** the same board component appears below the corresponding details in the right rail, with colors and borders rendered in terminal cells

#### Scenario: Read a decision without resolving it

- **WHEN** an open attention item is marked read
- **THEN** the board title still includes the item in its count until the item is resolved or deferred

#### Scenario: Switch to an empty Plan in a narrow pane

- **WHEN** the Plan pane is shown in place of a board and the authoring hint cannot fit
- **THEN** the pane is titled Plan and the authoring hint is omitted
