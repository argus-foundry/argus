## ADDED Requirements

### Requirement: Catalog-driven setting rows

Each Settings category SHALL render a row for every settings-catalog entry assigned to it, after the category's bespoke rows, except entries the category already renders as a bespoke row. Entries with no matching category SHALL appear under an Advanced category placed before Logs. Each catalog row SHALL show the label and current value, a dim `default: <value>` suffix when the value differs from the default, and a `toml` badge when the value comes from config.toml.

#### Scenario: Non-default value shows its default

- **WHEN** `ui.spinner_style` is set to `dots` and its default is `progress`
- **THEN** its row shows `dots` followed by `default: progress`

#### Scenario: No duplicate rows

- **WHEN** any Settings category is rendered
- **THEN** no configuration key appears in more than one row

#### Scenario: config.toml value is read-only

- **WHEN** the focused row's value comes from config.toml and the user presses Enter
- **THEN** the value is unchanged and the details strip says the value is set in config.toml

### Requirement: Setting details strip

The Settings pane SHALL show a fixed-height details strip for the focused catalog row, containing the entry's summary, details, allowed values, and a restart-required note when applicable.

#### Scenario: Details follow the cursor

- **WHEN** the cursor moves to the `sandbox.enabled` row
- **THEN** the details strip shows that entry's summary and details

### Requirement: Type-aware editing with validation

Editing a catalog row SHALL follow its type: bool rows toggle, enum rows cycle with Left/Right or open a picker on Enter, and other rows edit inline. Every write SHALL go through the catalog's validated write, and a rejected value SHALL leave the stored value unchanged and show the rejection message in the details strip.

#### Scenario: Invalid inline value

- **WHEN** the user enters `abc` for an integer port setting
- **THEN** the stored value is unchanged and the details strip shows the validation message

### Requirement: Reset a setting to its default

The Settings pane SHALL provide a rebindable reset-to-default action that writes the focused catalog row's default value, unless the row is read-only.

#### Scenario: Reset restores default

- **WHEN** the user invokes reset-to-default on a row whose value differs from its default
- **THEN** the row's value becomes the default and the default suffix disappears

### Requirement: Search across all settings

The Settings view SHALL provide a rebindable search action that filters catalog rows from every category by fuzzy match on key, label, summary and keywords, shown under a "Search" pseudo-category. Escape SHALL restore the previously active category and cursor.

#### Scenario: Find a setting by meaning

- **WHEN** the user searches for `phone`
- **THEN** the Remote API enable row is among the results (its keywords include phone and mobile)

### Requirement: Web Settings renders the full catalog

The web Settings page SHALL include an "All settings" section rendered from `GET /api/settings/catalog`, showing each entry's value, default, source and details, and editing editable entries through `PUT /api/settings`. That endpoint SHALL validate through the catalog and reject invalid or config.toml-owned keys.

#### Scenario: Web edit validated

- **WHEN** the web client submits an invalid enum value
- **THEN** `PUT /api/settings` responds 400 with the allowed values and nothing is stored
