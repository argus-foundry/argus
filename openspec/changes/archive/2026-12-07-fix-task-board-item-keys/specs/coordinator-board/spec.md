## MODIFIED Requirements

### Requirement: Focus-aware board hint row

The TUI SHALL reserve the bottom interior rows of every visible board for muted hints, including empty boards, using as many rows as the complete hints need while leaving room for the tabs and at least five content rows (a short board keeps one hint row). Unfocused coordinator boards SHALL show `⌘→ open board · p plan`. Focused boards SHALL include Show finished on every tab and every item control applicable to the tab. Rebindable labels SHALL come from the active keymap. Structural focus, Enter and back labels SHALL reflect the actual fixed keys. The Tasks hint SHALL omit clear, defer and deferred-visibility controls and continue to show tab, movement, expansion and browser controls where available. Items SHALL scroll above the hints. Narrow panes SHALL wrap whole hints onto further rows within the available cells.

#### Scenario: Unfocused and empty board

- **WHEN** the coordinator board is visible without focus, including with no open items
- **THEN** the bottom interior row shows the muted open-board and plan hint

#### Scenario: Focused board with many items

- **WHEN** focus enters a coordinator board whose items exceed its height
- **THEN** the hint rows offer Show finished alongside the existing board actions applicable to the tab while the selected item scrolls above them

#### Scenario: Rebound action

- **WHEN** a board action is rebound in the active keymap
- **THEN** the hint uses the new binding for that action

#### Scenario: Narrow board

- **WHEN** the board is narrower than its hint text
- **THEN** whole hints wrap onto further rows without overwriting the border or item content

### Requirement: TUI board footers fit complete hints

The shared coordinator and task board footer SHALL wrap complete hints onto further rows of its interior terminal cell width and SHALL never split a hint. A hint wider than the interior SHALL be omitted. Separators SHALL appear only between hints on the same row. The footer SHALL omit the command-palette shortcut hint at every width. Settings → Appearance SHALL offer a local, persisted **Board palette context** toggle, off by default, that restores the task board's `Palette: Decide` label. Changes SHALL apply immediately. The label SHALL appear after the regular hints. The app-wide command palette binding and the direct board Decide binding SHALL remain available.

#### Scenario: A trailing hint overflows the focused board

- **WHEN** the board has 44 interior columns and a trailing footer hint does not fit on the current row
- **THEN** that hint appears whole on the next row

#### Scenario: A normal-width board has space for additional hints

- **WHEN** the task board is wide enough and the preference is off
- **THEN** it shows only the regular hints

#### Scenario: Enable the palette context label

- **WHEN** the user enables Board palette context
- **THEN** the task board displays `Palette: Decide` after its regular hints immediately
- **AND** the preference persists when the user restarts the TUI
