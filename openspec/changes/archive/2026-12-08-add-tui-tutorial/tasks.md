## 1. Engine

- [x] 1.1 `internal/tutorial`: Lesson, Step, closed Goal kinds, Event, Session (Observe, Skip, View, Progress, Resume); table tests
- [x] 1.2 `{key:action}` and `{lit:key}` rendering through a live resolver; test with a rebound key
- [x] 1.3 Lesson 1 content and a content-validation test against the real keymap

## 2. TUI integration

- [x] 2.1 `global.coach` keymap action (default `ctrl+t`), help row, README row, conflict-audit test
- [x] 2.2 Docked `CoachPanel` widget, root-flex item sized 0 or 10 rows, click-swallowing `MouseHandler`
- [x] 2.3 Event taps: tab switched, help opened and closed, palette opened and closed
- [x] 2.4 Palette rows: Start or Restart tutorial; Hide or Show coach, Skip step, Quit tutorial while running
- [x] 2.5 Progress persistence and resume
- [x] 2.6 SimulationScreen smoke tests: shown and hidden layout, keys reach the real UI, each goal advances, click keeps focus, restart resume

## 3. Wrap-up

- [x] 3.1 uxlog `[tutorial]` lines
- [x] 3.2 README Reference rows; gotchas
- [x] 3.3 `make pre-pr` green; archive the change in the same PR
