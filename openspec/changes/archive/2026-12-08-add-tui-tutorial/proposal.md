## Why

Argus is keyboard-driven, and its power is invisible until someone shows you the keys. The help overlay lists about 100 bindings with no order or purpose. People learn fastest by doing real work with a coach watching. The tutorial teaches the REAL TUI: there is no mock or second version of any screen.

This change is slice 2 of the onboarding work: the coach panel plus one lesson, small enough to try in the real TUI. Later slices add the playground, setup wizard and the remaining lessons.

## What Changes

- New `internal/tutorial` package: a pure lesson engine. A lesson is an ordered list of steps. Each step has an instruction whose key references (`{key:global.palette}`) resolve through the live keymap, a goal predicate over observed events, a hint after 45 seconds without progress, and skip.
- A coach panel docked at the bottom of the TUI, about 10 rows. The rest of the TUI shrinks to fit. It never takes keyboard focus and never consumes a key: every key goes to the real UI and the coach only watches. It shows the lesson title, step N of M, the current instruction with real keys highlighted, a one-line key legend, and a brief "done" confirmation as each step completes.
- A new rebindable keymap action `global.coach` (default `ctrl+t`) hides or shows the coach. Skip step and Quit tutorial are command palette rows that exist while a tutorial runs; the palette also gains a "Start tutorial" row.
- Event taps for this lesson: tab switched, help overlay opened and closed, command palette opened and closed.
- Lesson 1, "Getting around": switch to Projects, switch back to Tasks, open help and close it, open the palette and close it, then a closing step that says the lesson is done and what comes next.
- Progress (lesson, step, active, hidden) is stored under the `tutorial.progress` config key and resumes after a TUI restart.

## Capabilities

### New Capabilities

- `tui-tutorial`: the lesson engine, docked coach panel, goal detection from observed events, lesson 1, palette entry and controls, the hide/show key, and progress persistence.

### Modified Capabilities

None.

## Non-Goals

Deliberately left to named follow-ups, not oversights:

- `tutorial-playground`: the playground project, tutorial-tagged tasks, cleanup, and the default-model cost notice.
- `tutorial-wizard-entry`: the setup wizard finish step and the task-list tour key `t` entry points.
- `tutorial-lessons-2-7`: Your first task, The board, Finish and clean up, Projects and coordinators, Jumping around, Settings and help (including the prefilled new-task and coordinator forms, the board fallback, and goal kinds for task, board and coordinator events).
- Lesson content as embedded TOML. This slice keeps content as Go data guarded by a content test; TOML moves in when lessons multiply.
- `web-tutorial` and `mac-tutorial`: the tutorial is TUI-only. Local-only persistence: the remote TUI has no config reader, so it does not resume.

## Impact

- New `internal/tutorial`, `internal/tui/widget/coach.go`, `internal/tui/tutorial.go`, a root-flex item, event taps in `switchTab`, `openHelp`/`closeHelp` and the palette open/close, and one keymap action.
- Frontend parity: TUI-only (see Non-Goals). No REST surface changes.
