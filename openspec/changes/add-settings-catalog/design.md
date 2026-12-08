## Context

Config lives in two stores. SQLite holds Settings-edited values under dotted keys such as `kb.enabled`. `~/.argus/config.toml` is an override layer that always wins and is live-reloaded on mtime. The Settings tab already shows config.toml-defined account fields as read-only. The catalog generalizes that marker to every key.

## Goals / Non-Goals

**Goals:**

- One source for the label, description, default, allowed values and editability of every setting.
- A build-time guarantee that a new config field cannot ship uncatalogued.

**Non-Goals:**

- Rendering in the UI (`add-catalog-settings-surfaces`).
- Changing any setting's semantics or storage.
- Per-project settings (`[projects.<name>]`). Each project keeps its dedicated editor and is one `custom_editor` entry.

## Decisions

- **D1: keep entries in Go, not TOML or YAML.** Validators are Go functions, and the compiler catches renamed key constants. Entries are grouped one file per category (`catalog_ui.go`, `catalog_hera.go`, and so on) to keep diffs small.
- **D2: read defaults by reflection from `DefaultConfig()`.** A `defaultAt(path)` helper walks `toml` tags, and a test asserts it resolves for every catalogued key.
- **D3: a two-sentence description floor.** Summary: at most 80 characters, imperative ("Show elapsed time on task rows"). Details: what changes, when to change it, and any interaction (for example "requires restart; also needs api.enabled"). A test enforces a non-empty summary and details on `essential` and `recommended` entries.
- **D4: walkthrough tiers.** `essential` settings are asked in the wizard's short path: default backend, permission mode, sandbox on/off, board human name, auto-start daemon, Remote API on/off. `recommended` settings appear in "show more". `advanced` settings appear only in the full walkthrough and Settings.
- **D5: the generated README block sits between `<!-- settings-catalog:begin -->` and `<!-- settings-catalog:end -->`.** The generator is `cmd/gen-settings-docs`, covered by the coverage-floor exclusion like other cmd tools, with its logic in the package.
- **D6: editability values.** `settings` means editable in every Settings UI. `toml_only` means visible with a "set in config.toml" note, for secrets wiring, sandbox raw profiles and anything dangerous to toggle live. `custom_editor` means a link to a dedicated editor. This enum is how Aaron's open question narrows scope: the answer only reassigns values.

## Risks / Trade-offs

- [About 120 descriptions to write] → The implementation node is sized `big_build`. Descriptions are drafted from existing code comments and README text, then reviewed.
- [Reflection over nested maps of structs] → Map collections are excluded from leaf walking by design (D-guard) and catalogued as one entry each.
