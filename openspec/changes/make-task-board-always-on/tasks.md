## 1. Keep board owners in the Tasks list

- [ ] 1.1 Add a failing `internal/db` test: a plain task's first `hera_board_post` leaves it out of `ManagedTaskIDs`; a promoted coordinator and a team worker are still included
- [ ] 1.2 Exclude solo task-board orchestrators from `ManagedTaskIDs`, matching the sibling queries' `NOT EXISTS (... solo_task_id IS NOT NULL)` filter
- [ ] 1.3 Audit `internal/tui` callers that infer "managed" from coordinator bindings or `hera.role` meta (Tasks filter, jump switcher, remote fallback) and add a TUI test that the task stays listed with hide-Hera-managed on

## 2. Always-present board

- [ ] 2.1 Replace `wantsRail` with `enabled && eligible`, and remove `override`, `defaultOpen`, `entered` and display-mode state from `taskBoardState`
- [ ] 2.2 Remove the `agent.task_board` action, its palette row and help entry, the `ui.task_board_display` config field, and the Settings "Task board display" row; update the README keybinding and settings tables
- [ ] 2.3 Test: an empty board shows "No open board items" on a plain task without creating storage; no board on a Hera worker; a leftover config value and keybinding are ignored

## 3. Layout

- [ ] 3.1 Split view: right rail with equal halves (Git 1 : Workspace 2 in the top half, checklist then board in the bottom half); zoomed view: board-only right column
- [ ] 3.2 Persistent Tasks layout: right rail `max(38, w*25/100)` when the board is visible, Git-only width otherwise
- [ ] 3.3 SimulationScreen tests for zoomed, split, rail-layout widths, and narrow-terminal collapse; first-item arrival keeps focus and terminal width

## 4. Close out

- [ ] 4.1 Add gotchas to `context/knowledge/gotchas/tasklist-ui.md` and `hera-view.md`, and uxlog lines for board visibility and width
- [ ] 4.2 `make pre-pr` clean, `openspec validate --all --strict`, archive the change in the PR
