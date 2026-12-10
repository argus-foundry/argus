> **Status: parked (Aaron, 2026-12-08).** The tutorial coach is deferred; do not build it until Aaron reopens it. The setup wizard (`add-argus-init`) no longer depends on it: its finish step shows no tutorial offer, and the `t` task-list key opens setup while the tutorial is parked. Kept as a scope record, not deleted.

## Why

Argus is keyboard-driven, and its power (tasks, boards, coordinators that spawn workers, cleanup) is invisible until someone shows you the keys. The help overlay lists about 100 bindings with no order or purpose. People learn tools like this fastest by doing real work with a coach watching. Aaron's brief asks for hotkey-oriented lessons using REAL jobs, run somewhere that cannot harm the user's code.

## What Changes

- New `internal/tutorial` package: a pure lesson engine. A lesson is an ordered list of steps. Each step has an instruction whose key references (written as `{key:tasklist.new}`) resolve through the live keymap, a goal predicate over observed events, a hint shown after 45s without progress, and a skip option.
- A coach strip is docked at the bottom of the TUI while a tutorial is active. It never takes keyboard focus; every key goes to the real UI, and the coach only watches. Coach controls (next hint, skip step, pause, quit tutorial) are command palette rows that appear while a tutorial is active.
- Goals are detected from real state changes: task created, status changed, agent view entered or left, board item answered, task archived or pruned, coordinator created, worker roles bound, tab switched, palette or switcher opened.
- Lessons, all run in the playground project:
  1. **Getting around**: switch tabs, open help, open the command palette.
  2. **Your first task**: create a task in the playground with a prefilled prompt ("make `go test ./...` pass"), watch the agent, step out with ctrl+q.
  3. **The board**: the lesson's task prompt tells the agent to post one decision to its board; the user opens the board and answers with a number key.
  4. **Finish and clean up**: review the diff in the file panel, advance status to complete, archive, then prune completed tasks.
  5. **Projects and coordinators**: in the Projects tab, start a coordinator on the playground with a prefilled prompt that splits two `TOUR.md` jobs across two workers. Watch the workers appear in the rail, answer the coordinator's board, then use Cleanup.
  6. **Jumping around**: the jump switcher and jump-to-next-needs-input.
  7. **Settings and help**: search settings, reset one to its default, and find any action in the palette.
- Tutorial jobs run only in the playground project. Starting the tutorial without a playground offers to create one. Every task the tutorial creates is tagged (`task_meta` `tutorial=1`), and the final step offers to clean all of them up.
- Tutorial jobs run on the user's configured default backend and model, so the practice matches real use (Aaron's tutorial model decision). There is no cheap-model override and no model toggle. Before the coordinator lesson, which runs three agents, a short cost notice lets the user continue or skip.
- Progress is stored (`tutorial.progress`), so the tutorial resumes after a restart. It can be started from the task-list tour action (`t`), the palette ("Start tutorial"), and the setup wizard's finish step.

## Capabilities

### New Capabilities

- `tui-tutorial`: the lesson engine, coach strip, goal detection, lesson content contract, playground-only rule, tagging and cleanup, default-model jobs with the coordinator cost notice, and persistence.

### Modified Capabilities

None. The `tasklist.tour` action and the wizard's tutorial offer are defined by `add-argus-init`; this change makes them start the tutorial.

## Impact

- New `internal/tutorial`, an App-level coach strip and event taps, palette row provider, and embedded lesson content.
- Depends on `add-playground-project` and `add-argus-init`. Lesson 7 is written against `add-catalog-settings-surfaces` (settings search and reset) and `redo-command-palette` (category browsing). If either has not landed, the lesson's affected steps are marked unavailable and skipped, never broken.
- Frontend parity: the tutorial is TUI-only. Named follow-ups: `web-tutorial` and `mac-tutorial`.
