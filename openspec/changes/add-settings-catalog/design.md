## Context

Config lives in two stores. SQLite holds Settings-edited values under dotted keys such as `kb.enabled`. `~/.argus/config.toml` is an override layer that always wins and is live-reloaded on mtime. The Settings tab already shows config.toml-defined account fields as read-only. The catalog generalizes that marker to every key.

## Goals / Non-Goals

**Goals:**

- One source for the label, description, default, allowed values, config.toml location and tier of every setting.
- A build-time guarantee that a new config field cannot ship uncatalogued.

**Non-Goals:**

- Rendering in the UI (`add-catalog-settings-surfaces`).
- Changing any setting's semantics or storage.
- Per-project settings (`[projects.<name>]`). Each project keeps its dedicated editor and is one entry naming that editor.

## Decisions

- **D1: keep entries in Go, not TOML or YAML.** Validators are Go functions, and the compiler catches renamed key constants. Entries are grouped one file per category (`catalog_ui.go`, `catalog_hera.go`, and so on) to keep diffs small.
- **D2: read defaults by reflection from `DefaultConfig()`.** A `defaultAt(path)` helper walks `toml` tags, and a test asserts it resolves for every catalogued key.
- **D3: a two-sentence description floor.** Summary: at most 80 characters, imperative ("Show elapsed time on task rows"). Details: what changes, when to change it, and any interaction (for example "requires restart; also needs api.enabled"). A test enforces a non-empty summary and details on every entry, because config-file settings are shown read-only with their description.
- **D4: two tiers, `ui` and `config_file` (Aaron's Settings scope decision).** `ui` settings are the ones most users change: they are editable in Settings and stepped through by the setup walkthrough. The tier includes at least the default backend (whose `dynamic` value is the wizard's Automatic agent selection), permission mode, sandbox on/off, board human name, auto-start daemon, Remote API on/off, knowledge base on/off and vault path, spinner style and icons, and the resize re-render switches; the implementation fills it to about 20. `config_file` settings are catalogued, described and documented, and Settings lists them read-only with their current value, default and the config.toml table and key to edit. A test caps `ui` at 25 so the tier stays short.
- **D5: the generated README block sits between `<!-- settings-catalog:begin -->` and `<!-- settings-catalog:end -->`.** The generator is `cmd/gen-settings-docs`, covered by the coverage-floor exclusion like other cmd tools, with its logic in the package.
- **D6: no separate editability enum.** The tier decides on-screen editing: `ui` is editable, `config_file` is read-only with its config.toml location. Map collections carry an `Editor` field naming their dedicated editor instead. Secrets wiring, sandbox raw profiles and anything dangerous to toggle live are `config_file`. The routing strategy (`backend_routing.strategy`, made DB-settable by `add-argus-init`) is `config_file`.
- **D7: the config.toml location is derived from the dotted key** (`ui.spinner_style` → table `[ui]`, key `spinner_style`) by the same `toml`-tag walk as D2, so it cannot drift from the struct.

- **D8: settings split into a UI tier and a config-file tier (Aaron's 2026-12-08 direction).** Not every setting gets a screen. `ui` entries (the former `common` tier) get a Settings row and a walkthrough screen. `config_file` entries live only in config.toml or the profile files, keep good defaults, and are listed but never edited on screen. Typical config-file settings include diligence archetypes and profiles, the model for each archetype, backend routing tiers and thresholds, and similar advanced knobs.
- **D9: profile files are a second location kind.** Diligence-profile settings live in `~/.argus/profiles/<name>.toml` (or the in-repo `.argus/profiles/`), not config.toml. Their entries carry a profile location instead of a config.toml table. Their defaults come from the embedded seed profiles, the same way D2 reads `DefaultConfig()`.
- **D10: groups make the config-file tier listable.** About 100 config-file entries are too many to tick one by one. Each belongs to one optional-configuration group, and the setup wizard's "Optional configurations" step lists groups, not single keys. Each group carries its own explanation and default summary, so the checklist reads as plain language.

## Risks / Trade-offs

- [About 120 descriptions to write] → The implementation node is sized `big_build`. Descriptions are drafted from existing code comments and README text, then reviewed.
- [Reflection over nested maps of structs] → Map collections are excluded from leaf walking by design (D-guard) and catalogued as one entry each.
