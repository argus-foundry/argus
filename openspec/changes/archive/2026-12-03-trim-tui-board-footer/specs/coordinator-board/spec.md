## ADDED Requirements

### Requirement: TUI board footers fit complete hints

The shared coordinator and task board footer SHALL display the longest leading sequence of complete hints that fits in its interior terminal cell width. Separators SHALL appear only between visible hints. The footer SHALL omit the command-palette shortcut hint at every width. Settings → Appearance SHALL offer a local, persisted **Board palette context** toggle, off by default, that restores the task board's `Palette: Decide` label. Changes SHALL apply immediately. The label SHALL appear only after all regular hints fit and only if it fits in full. The app-wide command palette binding and the direct board Decide binding SHALL remain available.

#### Scenario: A trailing hint overflows the focused board

- **WHEN** the board has 44 interior columns and a trailing footer hint does not fit
- **THEN** the footer ends at the last complete hint that fits

#### Scenario: A normal-width board has space for additional hints

- **WHEN** the task board is wide enough and the preference is off
- **THEN** it shows only the regular hints

#### Scenario: Enable the palette context label

- **WHEN** the user enables Board palette context
- **THEN** a task board wide enough for the complete label displays `Palette: Decide` after its regular hints immediately
- **AND** a 44-column task board omits the label while retaining the same regular hints
- **AND** the preference persists when the user restarts the TUI
