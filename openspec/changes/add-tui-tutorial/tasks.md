## 1. Engine

- [ ] 1.1 `internal/tutorial`: Lesson, Step, Goal kinds, event struct, `Advance(state, event)`; table tests
- [ ] 1.2 `{key:action}` resolution through the keymap's BindingFor; test with a rebound key
- [ ] 1.3 Progress persistence (`tutorial.progress`), resume, skip step, skip lesson, quit; tests

## 2. Content

- [ ] 2.1 Embedded lesson TOML for lessons 1 to 7; content validation test (goal kinds, key references, prompts)
- [ ] 2.2 Mark steps unavailable when their prerequisite feature is absent (settings search, palette categories)

## 3. TUI integration

- [ ] 3.1 App event taps publishing tutorial events from existing hooks (no key-handler changes)
- [ ] 3.2 Coach strip drawing (full and one-line modes); render tests; SimulationScreen smoke test proving keys still reach the real handlers
- [ ] 3.3 Palette row provider for coach controls while active
- [ ] 3.4 Entry points: `tasklist.tour`, palette "Start tutorial", wizard finish offer; playground requirement with an offer to create
- [ ] 3.5 Prefilled new-task and new-coordinator forms from lesson steps

## 4. Jobs

- [ ] 4.1 `tutorial=1` tagging at creation; final cleanup through the normal delete path
- [ ] 4.2 Tutorial creation passes no model override (test: default backend and model are used); coordinator-lesson cost notice step with continue and skip
- [ ] 4.3 Fallback "post a sample decision" through the daemon task-board path

## 5. Wrap-up

- [ ] 5.1 uxlog `[tutorial] lesson/step start|done|skip|hint`
- [ ] 5.2 README: a short "Take the tour" line in Getting Started; Reference row
- [ ] 5.3 Gotchas: observer-only rule; goal kinds are a closed enum
- [ ] 5.4 `make pre-pr` green; archive the change in the same PR
