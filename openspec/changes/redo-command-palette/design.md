## Context

Palette rows are built by `rowsForContext(km, ctx, registry)`, which closes over per-context action registries such as `heraRailActionRegistry` and the CtxTaskList and CtxSettings synthetic-event replays. That registry pattern already gives "invoke the same code the key calls". The redo adds navigation in front of it and widens what goes in.

## Goals / Non-Goals

**Goals:**

- Any action can be found by a reasonable word for it, from anywhere.
- No hand-maintained second action list: the completeness test enforces metadata.
- Invocation semantics are unchanged: the same code as the key, with the same guards.

**Non-Goals:**

- Changing any default key binding.
- macOS and web palettes (named follow-ups).
- Fuzzy search inside other pickers (the link picker and switcher keep their matchers). Only Settings search adopts `internal/fuzzy`.

## Decisions

- **D1: navigators are declared per context, not per action.** `CtxSettings` uses switchTab(Settings). `CtxTaskList` uses switchTab(Tasks) and keeps the selection. `CtxHeraRail` uses switchTab(Projects). `CtxAgent` opens the agent view of the currently selected task and is disabled with "select a task first" when there is none. `CtxFilePnl` and `CtxDiff` are disabled with "open a task's file panel first", because there is no single obvious target. `CtxHeraBoard` focuses the selected coordinator's board when one exists. Per-action overrides are allowed in `actionMeta`.
- **D2: matcher scoring.**
  - Each query word must match one field. A word matching a word prefix scores 3, a contiguous substring 2, a subsequence 1, and a match within one Damerau-Levenshtein edit (words of 4 or more characters) 1.
  - Matches on the label and keywords get 1.5× weight.
  - Rows from the current context get +1, and Recent rows get +2.
  - Ties sort by category order, then label.
  - The matcher is pure and table-tested with the synonym fixtures from this proposal.
- **D3: layout breakpoints.** Three columns at width ≥ 100 and height ≥ 20; otherwise one column. The details pane wraps text and never scrolls the action list.
- **D4: key-less command registry.** `paletteCommands` holds `{ID, Label, Category, Keywords, Description, Run, Available func() (bool, reason)}`. The first entries are Add project, Run setup, Start tutorial (registered by later changes; absent until then), Run doctor (shows the prereq result modal), and Open Settings category….
- **D5: Recent is persisted in DB config (`palette.recent`) locally.** In remote TUI mode it is kept in memory only, following the local-only write pattern.

## Risks / Trade-offs

- [About 150 rows may feel noisy] → Category browsing, current-context-first ranking, and Recent.
- [Navigating before invoking could surprise users] → The details pane says "switches to Settings" before Enter, and the row shows a → marker.
- [Keyword maintenance] → The completeness test requires at least one keyword per action, and review owns the quality.
