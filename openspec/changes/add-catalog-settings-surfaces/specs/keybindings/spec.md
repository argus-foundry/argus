## ADDED Requirements

### Requirement: Settings reset and search actions

The keymap SHALL define two rebindable Settings-context actions: `settings.reset_default`, bound to `D` by default, and `settings.search`, bound to `/` by default. Both SHALL appear in the generated help overlay and the command palette.

#### Scenario: Default bindings resolve

- **WHEN** the Settings pane has focus and the user presses `D`
- **THEN** the keymap resolves `settings.reset_default`

#### Scenario: Help lists the actions

- **WHEN** the help overlay is opened from Settings
- **THEN** it lists reset-to-default and search with their bound keys
