## Context

`applyTaskBoardLayout` in `internal/tui/task_board.go` opens the board only when `wantsRail` is true. That requires the task to have had a board when you entered it (`defaultOpen`), or a per-task override from the palette toggle, together with a display mode that allows the current zoom state. The default mode ("Expanded view") hides it in zoomed view, and Aaron's default agent view is zoomed. When the rail is open in split view, it is `min(60, max(38, w/2))` columns wide, with Git:Workspace:board proportions of 1:2:5.

Posting to a plain task creates a solo orchestrator (`hera_orchestrators.solo_task_id`) with a live coordinator-kind binding. `db.ManagedTaskIDs` counts every live coordinator or worker binding, so the task is treated as Hera-managed and hidden from the Tasks list. Most other Hera queries already exclude solo orchestrators with `NOT EXISTS (... solo_task_id IS NOT NULL)`.

## Goals / Non-Goals

**Goals:**

- With the Tasks board setting on, a board-capable task always shows its board in the right rail, in both zoomed and split views.
- Fixed geometry: in split view, the board is the bottom half of the right rail. In the persistent task rail layout, the right rail is about 25% of the window when the board shows.
- Plain tasks never disappear because they own a board.

**Non-Goals:**

- Web and macOS layout changes. Neither has this agent-view rail; they keep reaching task boards through Decide and the macOS board routes.
- Changing the Hera coordinator page's board placement.
- A remote-TUI board. That is already a named follow-up.

## Decisions

- **Visibility is `enabled && eligible && fits`.** Remove `override`, `defaultOpen`, `entered` and the display mode from `taskBoardState`. Eligibility stays as today: an ordinary, unarchived task without a team binding, or the owner of a solo or coordinator board. Hera workers and freelancers have no board, so their rail keeps its current Git/Workspace layout. The empty state shows "No open board items" and never creates storage.
- **Remove the controls rather than leave them inert.** Delete the `agent.task_board` action, its palette row and help entry, the `ui.task_board_display` config field, and the Settings row. Under the breaking-changes policy there is no migration. A stale `task_board_display` key in `config.toml` is ignored like any unknown key, and a stale `agent.task_board` keybinding is dropped by the existing unknown-action handling.
- **Split view uses equal halves.** The right rail stacks Git and Workspace (top) over the board (bottom), with Git:Workspace keeping their current 1:2 ratio inside the top half. The agent checklist, when shown, sits at the top of the bottom half above the board, so the board never takes space from Git or Workspace.
- **Zoomed view keeps today's board-only right column**, now on by default. The width stays `min(48, …)`, so zoomed view stays mostly terminal.
- **Width in the persistent task rail layout** is `max(38, w*25/100)` columns when the board shows, where `w` is the full window width. The Git-only rail keeps its current width. The non-rail agent view keeps its current width rule.
- **The narrow-terminal collapse stays**: the board hides while the terminal pane would fall below its minimum and returns when the width recovers.
- **Vanish fix in the store.** `ManagedTaskIDs` gains the same solo-orchestrator exclusion as its sibling queries. The jump switcher and the Tasks filter both read this set, so one change covers both. A regression test posts a first board item on a plain task and asserts the task is not managed.

## Risks / Trade-offs

- Always-on boards take right-rail space on tasks that will never use them. Aaron accepts this, and the Settings switch turns boards off globally.
- Removing the per-task toggle removes the only way to hide one task's board. That is intended.
- Other code paths that infer "managed" from a coordinator binding without the solo filter could hide tasks elsewhere. Implementation audits every caller of `ManagedTaskIDs` and of coordinator-binding membership in `internal/tui`.
