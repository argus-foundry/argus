## Context

The App already routes every key through `keymap.Resolve` and owns the open and close of help and the palette plus `switchTab`. The tutorial adds observers, not new behavior. No key handler changes because of the tutorial except one new global action.

## Goals / Non-Goals

**Goals:**

- Teach the real TUI by doing, with a coach that watches.
- Rebinds are reflected in every instruction.
- The tutorial can be hidden, skipped, quit and resumed.

**Non-Goals:** see the proposal.

## Decisions

- **D1: an observer docked in the root flex.** The coach is a non-focusable box between the pages and the status bar, sized 0 rows when off and 10 rows when shown (`root.ResizeItem`). It never takes focus; its `MouseHandler` swallows clicks without calling `setFocus`. This supersedes the earlier "coach strip" sketch: Aaron's direction is a bottom-docked panel of about 10 rows with a hide/show key.
- **D2: goals are predicates over a small event struct** published by the App from existing hooks: `{Kind, Tab}`. The engine is pure and table-tested; the App adapter has SimulationScreen smoke tests. Goal kinds are a closed Go enum, so content cannot ask for a goal the engine cannot detect.
- **D3: lesson content is Go data** validated by a content test (goal kinds, every `{key:...}` reference against the real default keymap, only the closing step is goal-less). TOML waits for more lessons.
- **D4: hide/show is a rebindable global action `global.coach`, default `T`.** Conflict audit: `T` is unused in every context's defaults (task list, agent, file panel, diff, settings, Projects rail, board); lowercase `t` is bound in the file panel, diff and settings, uppercase is not. A plain rune is chosen over a ctrl chord because ctrl-letters are all argus- or Claude-composer-owned in the agent view, and the coach is not needed there. Like the tab keys it is skipped while a text field or live pane holds the keyboard (`suppressRune`), it is gated to the plain task-list mode, and it falls through untouched when no tutorial is running. A test pins that no other binding uses `T`.
- **D5: skip and quit are palette rows, not keys.** The coach claims exactly one key. The legend shows the hide/show key and points to the palette for Skip tutorial step and Quit tutorial. The palette also hosts "Start tutorial" (and "Restart tutorial" after completion).
- **D6: the step flash and the hint are time-derived views.** The session stores timestamps; `View(now)` decides what shows. The App's existing 1s tick re-syncs the panel, so no timers or goroutines are added.
- **D7: persistence is one JSON config value** (`tutorial.progress`: lesson, step, completed, active, hidden), written on every change through `SetConfigValue` and read through the local DB. Quitting keeps the step, so Start resumes; completing makes Start restart from the top.

## Risks / Trade-offs

- [The panel takes 10 rows on short terminals] → It can be hidden with the coach key; a one-line collapse for very short terminals is a follow-up.
- [Resizing the pages resizes the agent PTY's height when the coach appears in the agent view] → Width is unchanged, so no size-drift kick fires; the agent view is not part of lesson 1 anyway.
- [`T` stolen from a future binding] → The audit test fails the build if another default binds `T`.
