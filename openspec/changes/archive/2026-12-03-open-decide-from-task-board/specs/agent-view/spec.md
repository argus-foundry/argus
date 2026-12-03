## ADDED Requirements

### Requirement: Tasks board enable preference

The TUI SHALL expose a persistent Tasks board toggle under Settings → Appearance. It SHALL default to enabled. Disabling it SHALL hide the Tasks board panel in both agent layouts, including task previews, and prevent per-task display overrides from showing it. Re-enabling it SHALL restore the existing Tasks board display policy. The change SHALL apply without restarting and SHALL preserve Hera board availability.

#### Scenario: Existing settings

- **WHEN** the toggle has never been saved
- **THEN** the Tasks board uses the existing display preference and per-task overrides

#### Scenario: Disable and re-enable

- **WHEN** the user turns the Tasks board off and then back on in Settings
- **THEN** the panel is hidden while off and follows the prior display policy when enabled again, within the same running TUI

#### Scenario: Persist selection

- **WHEN** the user saves the Tasks board toggle and reopens Settings or restarts the TUI
- **THEN** the saved state is used

### Requirement: Focused Tasks board opens Decide

With a Tasks board focused, the TUI SHALL resolve the `hera_board.decide` binding, default `o`, and use the existing Tasks palette action to open that board in Decide. The footer and help SHALL show the binding. The shortcut SHALL leave terminal and text input keystrokes available to the focused input.

#### Scenario: Open Decide with the selected item

- **WHEN** the user presses the board's Decide binding while focused on a Tasks board with a selected item
- **THEN** Decide opens on that task's board and selected item using the existing browser launch path

#### Scenario: Type in the terminal or a text input

- **WHEN** the user presses the board's Decide binding while the agent terminal or a text input owns the keyboard
- **THEN** the key goes to the focused input
