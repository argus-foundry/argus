## 1. Engine

- [ ] 1.1 `internal/onboarding`: `Step`, `UI`, `Deps`, `Run(ctx, steps, ui, deps)`; scripted fake UI for tests
- [ ] 1.2 State keys `onboarding.completed_version` and `onboarding.backends`; read and write helpers; tests

## 2. Steps (each test-first with the fake UI)

- [ ] 2.1 `platform` and `backends.choose` (multi-select, Claude pre-selected, guidance text, sets `defaults.backend`, asking which to use when several are chosen)
- [ ] 2.2 `backends.check` with re-check loop and fix display; CLI renderer offers to run the sign-in command in the same terminal
- [ ] 2.3 `agents.connect`: Stop-hook registrar (parse/merge/backup/idempotent; abort on bad JSON); per-backend "delivered per launch" report; optional global injection pre-run
- [ ] 2.4 `identity` (prefilled from the derived name) and `safety` (permission mode and sandbox through `catalog.Set`)
- [ ] 2.5 `daemon.autostart` (install the LaunchAgent with the computed PATH, then run the `launchd.path.*` checks)
- [ ] 2.6 `project.first` (playground / scan a directory with the existing quick-add scanner / skip)
- [ ] 2.7 `settings.walkthrough` over `common` catalog entries only, ending with where advanced settings live
- [ ] 2.8 `finish` (summary of warnings and fixes; write the completed version; offer the tutorial)

## 3. Renderers and entry points

- [ ] 3.1 CLI renderer and `argus init` with `--check`, `--yes` and `--step`; tests drive it with stdin and stdout pipes
- [ ] 3.2 TUI renderer as a modal; Welcome modal and first-launch trigger rule; SimulationScreen smoke tests for open, skip and don't-ask-again
- [ ] 3.3 Palette entry "Run setup" and Settings → System "Run setup again" row

## 4. Empty state

- [ ] 4.1 Banner variants for no projects and no tasks; render tests
- [ ] 4.2 `tasklist.add_project` (`p`) and `tasklist.tour` (`t`) in `defaultSpecs`, `actionLabels` and `Resolve`; `help_test.go`; README keybinding table
- [ ] 4.3 Add-project dialog reachable from the task list (reuse the Settings quick-add and manual forms)

## 5. Docs and wrap-up

- [ ] 5.1 README: Quick start under the hero; Getting Started points at `argus init`; Reference rows for `argus init`
- [ ] 5.2 uxlog `[onboarding] step <id> <outcome>` for every step
- [ ] 5.3 Gotchas: strict first-launch trigger; Stop-hook merge rules; TUI cannot host interactive sign-in
- [ ] 5.4 `make pre-pr` green; archive the change in the same PR
