## ADDED Requirements

### Requirement: Every setting has one catalog entry

The system SHALL maintain a settings catalog with one entry per configuration key. Each entry SHALL record the dotted key, its location (the config.toml table and key, or for profile-file settings the profile file and section), category, value type, allowed values or range where applicable, summary, details, restart-required flag, and tier. The tier SHALL be `ui` (the setting has a Settings-tab or wizard screen) or `config_file` (the setting lives only in config.toml or a profile file, has a good default, and has no editing screen). Map-valued collections (backends, projects, accounts, keybindings, project accounts, tier lists) SHALL each be a single entry that names its dedicated editor. The catalog SHALL mark no more than 25 entries `ui`.

#### Scenario: Uncatalogued config field fails the build

- **WHEN** a new `toml`-tagged leaf field is added to the configuration without a catalog entry or an exclusion with a reason
- **THEN** the catalog completeness test fails, naming the field's dotted key

#### Scenario: Every entry is fully described

- **WHEN** the catalog is loaded
- **THEN** every entry, `ui` or `config_file`, has a non-empty summary of at most 80 characters and non-empty details

#### Scenario: UI tier stays small

- **WHEN** a change marks a 26th entry `ui`
- **THEN** the catalog tier test fails, naming the limit

#### Scenario: config.toml location is derived from the key

- **WHEN** the catalog is loaded
- **THEN** the entry for `ui.spinner_style` names table `[ui]` and key `spinner_style`

#### Scenario: Profile-file settings are catalogued as config-file entries

- **WHEN** the catalog is loaded
- **THEN** the per-archetype model settings and the review panel of the diligence profiles each have a `config_file` entry whose location names `~/.argus/profiles/<profile>.toml` and the section that sets them

### Requirement: Optional configuration groups

Every `config_file` entry SHALL belong to exactly one optional-configuration group. Each group SHALL have a title, a one-line explanation of at most 80 characters, and a default summary: one line stating what Argus does when the group is left untouched. Map-collection entries with a dedicated editor SHALL NOT belong to a group.

#### Scenario: Entry without a group fails the build

- **WHEN** a `config_file` entry is added with no group
- **THEN** the catalog group test fails, naming the entry's key

#### Scenario: Group examples

- **WHEN** the groups are listed
- **THEN** they include at least "Diligence profiles", "Model per archetype", and "Backend routing tiers and thresholds", each with its explanation and default summary

### Requirement: Defaults come from the default configuration

Each entry's default value SHALL be read from the built-in default configuration at runtime and SHALL NOT be stored separately in the catalog.

#### Scenario: Default tracks the code

- **WHEN** the built-in default for `ui.spinner_style` changes
- **THEN** the catalog reports the new default with no catalog edit

### Requirement: Effective value and source resolution

The catalog SHALL resolve, for each entry, the effective value, the default, and the source of the effective value: `default`, `settings` (stored by a Settings surface), or `config.toml`.

#### Scenario: config.toml override is reported

- **WHEN** `config.toml` sets `ui.show_icons = false`
- **THEN** the resolved entry for `ui.show_icons` has value false, default true, and source `config.toml`

### Requirement: Validated writes

Writing a setting through the catalog SHALL validate the raw value against the entry's type and allowed values and SHALL reject invalid values with a message naming the allowed values. A write to a key whose effective source is `config.toml` SHALL be refused with a message naming the file. A write to a `config_file` entry, or to an entry with a dedicated editor, SHALL be refused with a message naming the config.toml table and key (or the editor) where it is changed.

#### Scenario: Invalid enum value

- **WHEN** a write sets `ui.spinner_style` to `bogus`
- **THEN** the write is rejected and the message lists the valid spinner styles

#### Scenario: Config-file entry is not writable through the catalog

- **WHEN** a write targets a `config_file` entry
- **THEN** the write is refused, the stored value is unchanged, and the message names the entry's config.toml table and key

#### Scenario: config.toml wins

- **WHEN** a write targets a key that `config.toml` sets
- **THEN** the write is refused and the stored value is unchanged

### Requirement: Generated configuration reference

The README Reference configuration table SHALL be generated from the full catalog, `ui` and `config_file` entries alike, between fixed markers, and a test SHALL fail when the README block differs from freshly generated output.

#### Scenario: Stale README detected

- **WHEN** a catalog entry's summary changes without regenerating the README
- **THEN** the docs staleness test fails

### Requirement: Catalog over REST

The REST API SHALL serve `GET /api/settings/catalog`, returning every entry with its resolved value, default, and source.

#### Scenario: Client reads the catalog

- **WHEN** an authenticated client calls `GET /api/settings/catalog`
- **THEN** the response lists every catalog entry with `key`, `category`, `type`, `summary`, `details`, `default`, `value`, `source`, `tier`, `toml_location` (or the profile file and section), `group` (empty unless a `config_file` entry), `editor` (empty unless the entry has a dedicated editor), and `restart_required`
