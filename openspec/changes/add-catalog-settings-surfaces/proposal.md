## Why

The Settings tab shows only the settings someone remembered to hand-wire, with no defaults and no explanations. Many settings exist only in `config.toml`, so users find them by reading the README. Once `add-settings-catalog` lands, the Settings tab can render the UI-tier settings (about 20) the same way: current value, default, a detailed explanation, and an edit control. Every other setting is listed read-only with its explanation and the config.toml key to edit, so nothing is hidden but the screen stays short. This follows Aaron's Settings scope decision: catalog everything, show only UI-tier settings as editable. The web Settings page renders the same split from `GET /api/settings/catalog`.

## What Changes

- TUI Settings renders editable rows for `ui` catalog entries in every category, after that category's existing bespoke rows (accounts, tiers, projects, backends, plugins and usage stay as they are).
- Each catalog row shows: label, current value, a dim `default: X` suffix when the value differs from the default, and a `toml` badge when config.toml supplies the value (read-only).
- A new Config file category, before Logs, lists every `config_file` entry read-only, grouped by catalog category, with its value and default. Its details strip names the config.toml table and key to edit. Enter and reset do nothing there except repeat that location.
- A details strip at the bottom of the pane shows the focused row's summary, details, allowed values, and "restart required" when it applies.
- Editing follows the value type: bool toggles, enum cycles with Left/Right or opens a picker on Enter, and int, string, path and duration use inline edit with validation errors shown in the details strip. Every write goes through `catalog.Set`.
- New rebindable Settings actions: `settings.reset_default` (key `D`) resets the focused row to its default, and `settings.search` (key `/`) filters rows across all categories and both tiers with the fuzzy matcher shared with `redo-command-palette`. Both are added to the keymap, help overlay and README Reference.
- The web SPA Settings page gains an "Editable settings" section (editable) and a "Config-file settings" section (read-only, with config.toml locations), both rendered from the catalog endpoint. Writes go through `PUT /api/settings`, which validates through the catalog and refuses config-file keys.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `settings-view`: adds editable rows for UI-tier settings, a read-only Config file category, the details strip, reset to default, cross-category search, and the web Editable and Config-file sections.
- `keybindings`: adds the `settings.reset_default` and `settings.search` actions.

## Impact

- `internal/tui/settings*.go`, `internal/tui/keymap`, help test, `internal/api/static` (Settings view; bump `SW_VERSION`), `PUT /api/settings` validation through the catalog.
- Depends on `add-settings-catalog`. The search uses the fuzzy matcher from `redo-command-palette` if it has landed; otherwise it falls back to substring search, and the palette change swaps in the matcher.
- Frontend parity: macOS Settings rendering of the catalog is a named follow-up, `mac-catalog-settings`.
