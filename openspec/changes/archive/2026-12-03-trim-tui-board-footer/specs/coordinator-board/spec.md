## ADDED Requirements

### Requirement: TUI board footers fit complete hints

The shared coordinator and task board footer SHALL display the longest leading sequence of complete hints that fits in its interior terminal cell width. Separators SHALL appear only between visible hints. The footer SHALL omit command-palette hints and palette context labels at every width. The app-wide command palette binding and the direct board Decide binding SHALL remain available.

#### Scenario: A trailing hint overflows the focused board

- **WHEN** the board has 44 interior columns and a trailing footer hint does not fit
- **THEN** the footer ends at the last complete hint that fits

#### Scenario: A normal-width board has space for additional hints

- **WHEN** the board is wide enough to fit more of its footer hints
- **THEN** it shows the additional complete hints in their normal order without a palette context label or command-palette shortcut hint
