## 1. Engine

- [x] 1.1 `internal/onboarding`: `Step`, `UI`, `Deps`, `Run`, key `Binding`s and `Legend`; scripted `FakeUI`
- [x] 1.2 Steps: Welcome, Prerequisites (re-check loop, required failures block Next), Finish (writes `onboarding.completed_version`)

## 2. Renderer and entry point

- [x] 2.1 `internal/tui/wizard`: full-screen tview renderer in the Argus theme; legend generated from the declared bindings; scrolling when a page overflows
- [x] 2.2 `argus init` and `argus init --check` (exit 1 on a required failure); lazy database open
- [x] 2.3 uxlog `[onboarding] step <id> <outcome>`

## 3. Tests

- [x] 3.1 Engine and steps against the fake UI
- [x] 3.2 Legend test: every legend key is handled, every handled key is listed
- [x] 3.3 SimulationScreen smoke: open, next, re-check, blocked, quit, finish
- [x] 3.4 `--check` exit codes; lazy store

## 4. Docs and wrap-up

- [x] 4.1 README Reference row for `argus init`
- [x] 4.2 Gotchas
- [x] 4.3 `make pre-pr` green; archive the change in the same PR
