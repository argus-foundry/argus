## Why

The Settings tab shows only the settings someone remembered to hand-wire, with no defaults and no explanations. Many settings exist only in `config.toml`, so users find them by reading the README. Once `add-settings-catalog` lands, the Settings tab can render every catalogued setting the same way: current value, default, a detailed explanation, and an edit control. The web Settings page can render the same rows from `GET /api/settings/catalog`.

## What Changes

- TUI Settings renders catalog-driven rows in every category, after that category's existing bespoke rows (accounts, tiers, projects, backends, plugins and usage stay as they are).
- Each catalog row shows: label, current value, a dim `default: X` suffix when the value differs from the default, and a `toml` badge when config.toml supplies the value (read-only).
- A details strip at the bottom of the pane shows the focused row's summary, details, allowed values, and "restart required" when it applies.
- Editing follows the value type: bool toggles, enum cycles with Left/Right or opens a picker on Enter, and int, string, path and duration use inline edit with validation errors shown in the details strip. Every write goes through `catalog.Set`.
- New rebindable Settings actions: `settings.reset_default` (key `D`) resets the focused row to its default, and `settings.search` (key `/`) filters rows across all categories with the fuzzy matcher shared with `redo-command-palette`. Both are added to the keymap, help overlay and README Reference.
- The web SPA Settings page gains an "All settings" section rendered generically from the catalog endpoint, with the same value, default, details and edit behavior. Writes go through `PUT /api/settings`, which validates through the catalog.
- If Aaron narrows scope, only entries with editability `settings` are editable; the rest show read-only with their explanation.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `settings-view`: adds catalog rows, details strip, reset to default, cross-category search, and the web "All settings" section.
- `keybindings`: adds the `settings.reset_default` and `settings.search` actions.

## Impact

- `internal/tui/settings*.go`, `internal/tui/keymap`, help test, `internal/api/static` (Settings view; bump `SW_VERSION`), `PUT /api/settings` validation through the catalog.
- Depends on `add-settings-catalog`. The search uses the fuzzy matcher from `redo-command-palette` if it has landed; otherwise it falls back to substring search, and the palette change swaps in the matcher.
- Frontend parity: macOS Settings rendering of the catalog is a named follow-up, `mac-catalog-settings`.
