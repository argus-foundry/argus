## Why

Argus has about 120 configuration keys across 20 `config.toml` sections. They are described in three places that drift apart: the Settings tab (hand-written rows for a subset), the README Reference (a hand-maintained example `config.toml`), and code comments. A new user cannot see what a setting does, what its default is, or whether it can be changed in the UI. The onboarding walkthrough (`add-argus-init`) needs that information for every setting. Writing it a fourth time would make the drift worse. One catalog that every surface reads from fixes this.

## What Changes

- New `internal/settingscatalog` package: one entry per setting, giving the dotted key (also the DB config key), category, value type, allowed values or range, description (a one-line summary plus a longer explanation), restart-required flag, its config.toml location (table and key), and a tier: `ui` (shown and editable in Settings and the setup walkthrough) or `config_file` (catalogued and documented, read-only on screen, changed in `config.toml`). About 20 entries are `ui`; a test caps the tier at 25.
- Tiers follow Aaron's 2026-12-08 direction. The `ui` tier is settings that get a screen. The `config_file` tier is settings that live only in config.toml or the diligence profile files (archetypes, model per archetype, routing tiers and thresholds), with good defaults and no screen. Profile-file settings are catalogued with a profile location. Every config-file entry belongs to one optional-configuration group (a title, a one-line explanation and a default summary), which the setup wizard lists.
- Defaults are not written into the catalog. They are read from `config.DefaultConfig()` by key path at runtime, so they cannot drift.
- A completeness test walks the `config.Config` struct by its `toml` tags and fails when any leaf key is neither catalogued nor on an explicit exclusion list with a reason (for example `toml:"-"` runtime fields). Map collections (`backends`, `projects`, `accounts`, `keybindings`, `project_accounts`) are catalogued as one entry each, naming their dedicated editors.
- `catalog.Resolve(cfg, sources)` returns, for each entry, the effective value, the default, and its source (`default`, `settings`, or `config.toml`).
- `catalog.Set(store, key, raw)` validates and writes a value. It refuses keys whose effective value comes from `config.toml`, because that file always wins, and it refuses `config_file` entries. The error names the config.toml table and key to edit instead.
- The README Reference configuration table is generated from the full catalog, both tiers (`go generate ./internal/settingscatalog`), and a test fails when the README is stale.
- `GET /api/settings/catalog` serves entries with their resolved values, so the web and macOS clients can render the same data.

## Capabilities

### New Capabilities

- `settings-catalog`: the registry, completeness guard, resolution and validated write, generated docs, and REST endpoint.

### Modified Capabilities

None. Rendering the catalog in Settings is `add-catalog-settings-surfaces`; using it in the walkthrough is `add-argus-init`.

## Impact

- New package and generator; README Reference gains a generated block between markers; one GET route.
- No behavior change for existing settings rows.
- Scope follows Aaron's decision on the Settings scope question: catalog every setting, show only the UI-tier ones as editable on screen. Moving a setting between tiers is a one-line change to its entry.
