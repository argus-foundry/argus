## Context

Settings categories today are a fixed rail (System, Sandbox, Projects, Backends, Usage Limits, Schedules, Knowledge Base, Remote API, Appearance, Logs) plus Hera, Board, Bridge, Accounts and plugin sections. Catalog categories map onto these rail categories through a `RailCategory` field on each entry. Only `ui` entries are rendered in their rail category. Every `config_file` entry, and any `ui` entry that fits no rail category, goes to a new `Advanced` category placed before Logs.

## Goals / Non-Goals

**Goals:**

- The UI-tier settings are visible, explained and editable in TUI Settings and web Settings.
- Every config-file setting is visible and explained, read-only, with the config.toml key to edit.
- Existing bespoke rows keep their behavior and tests.

**Non-Goals:**

- Editing config-file settings on screen (Aaron's Settings scope decision). They change in `config.toml`.

- Replacing the bespoke editors (accounts, tiers, projects, backends).
- macOS Settings (`mac-catalog-settings` follow-up).
- Remote-TUI editing of settings the daemon-side catalog marks as host-only. These render read-only remotely, matching the existing local-only edit rule.

## Decisions

- **D1: a bespoke row wins over a duplicate catalog row.** When a category already hand-renders a key, its catalog row is suppressed (a `RenderedBySpecialRow` set) so nothing appears twice. A test asserts no key renders twice.
- **D2: the details strip has a fixed height of 4 lines** with word wrap, so the row list never reflows as the cursor moves.
- **D3: search results are rows from all categories** under a "Search: <query>" pseudo-category. Esc restores the previous category and cursor.
- **D4: `D` and `/` key choice.** `d` is `settings.delete` and `/` is unused in the Settings context. The keymap validation test confirms there is no collision.
- **D5: one Config file category, not per-category collapsible sections.** Keeping config-file rows out of the ordinary categories keeps each category short; the Config file category groups its rows under catalog-category subheadings, and search still reaches them.

## Risks / Trade-offs

- [Long Config file category] → Subheadings and search keep it navigable; it is read-only, so length costs little.
- [Live edits to restart-required keys] → The existing restart-required indicator applies, driven by the catalog flag.
