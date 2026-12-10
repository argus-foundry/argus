## ADDED Requirements

### Requirement: Catalog-driven setting rows

Each Settings category SHALL render an editable row for every `ui` settings-catalog entry assigned to it, after the category's bespoke rows, except entries the category already renders as a bespoke row. `ui` entries with no matching category SHALL appear at the top of the Config file category. Each catalog row SHALL show the label and current value, a dim `default: <value>` suffix when the value differs from the default, and a `toml` badge when the value comes from config.toml.

#### Scenario: Non-default value shows its default

- **WHEN** `ui.spinner_style` is set to `dots` and its default is `progress`
- **THEN** its row shows `dots` followed by `default: progress`

#### Scenario: Config-file entries are not rendered in their categories

- **WHEN** the Appearance category is rendered
- **THEN** it shows rows only for `ui` catalog entries and its bespoke rows, and no `config_file` entry

#### Scenario: No duplicate rows

- **WHEN** any Settings category is rendered
- **THEN** no configuration key appears in more than one row

#### Scenario: config.toml value is read-only

- **WHEN** the focused row's value comes from config.toml and the user presses Enter
- **THEN** the value is unchanged and the details strip says the value is set in config.toml

### Requirement: Config-file settings are listed read-only

The Settings view SHALL include a Config file category, placed before Logs, that lists every `config_file` catalog entry grouped by catalog category. Each row SHALL show the label, current value and default, and SHALL NOT be editable on screen. For a focused config-file row, the details strip SHALL show the entry's summary, details, allowed values, and where it is changed: the config.toml table and key, or for a profile-file entry the profile file and section. No Settings surface SHALL require every catalogued setting to be editable on screen.

#### Scenario: Config-file row shows where to change it

- **WHEN** the cursor is on the config-file row for `ui.spinner_style` 
- **THEN** the details strip names table `[ui]`, key `spinner_style`, in `~/.argus/config.toml`

#### Scenario: Enter on a config-file row changes nothing

- **WHEN** the user presses Enter or the reset-to-default key on a config-file row
- **THEN** the stored value is unchanged and the details strip repeats the config.toml location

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

The Settings pane SHALL provide a rebindable reset-to-default action that writes the focused `ui` catalog row's default value, unless the row is read-only (a config-file row or a config.toml-owned value).

#### Scenario: Reset restores default

- **WHEN** the user invokes reset-to-default on a row whose value differs from its default
- **THEN** the row's value becomes the default and the default suffix disappears

### Requirement: Search across all settings

The Settings view SHALL provide a rebindable search action that filters catalog rows from every category, `ui` and `config_file` alike, by fuzzy match on key, label, summary and keywords, shown under a "Search" pseudo-category. Escape SHALL restore the previously active category and cursor.

#### Scenario: Find a setting by meaning

- **WHEN** the user searches for `phone`
- **THEN** the Remote API enable row is among the results (its keywords include phone and mobile)

### Requirement: Web Settings renders the catalog by tier

The web Settings page SHALL include an "Editable settings" section rendered from `GET /api/settings/catalog` that shows each `ui` entry's value, default, source and details and edits it through `PUT /api/settings`, and a "Config-file settings" section that lists each `config_file` entry read-only with its description, value, default and config.toml location. `PUT /api/settings` SHALL validate through the catalog and reject invalid values, config.toml-owned keys and `config_file` keys.

#### Scenario: Web edit validated

- **WHEN** the web client submits an invalid enum value
- **THEN** `PUT /api/settings` responds 400 with the allowed values and nothing is stored

#### Scenario: Web write to a config-file key refused

- **WHEN** the web client submits a value for a `config_file` key
- **THEN** `PUT /api/settings` responds 400 naming the config.toml table and key, and nothing is stored
