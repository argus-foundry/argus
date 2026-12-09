## Why

Getting started with Argus today means reading the README, installing a CLI with no check that it works, and launching an empty task list. There is no guided path. This change delivers the first slice of a guided setup: the `argus init` wizard shell plus its prerequisite-checks step, so a new user can see what their Mac is missing and the exact command that fixes each item.

The wizard is built in six small slices so each can be tried on its own. This change is slice W1.

## What Changes

- New step engine, `internal/onboarding`: an ordered list of `Step`s run against a small `UI` interface. Each step declares its own key bindings; a scripted fake UI drives every step in tests.
- New full-screen tview renderer, `internal/tui/wizard`, drawn with the Argus theme colors. A standalone screen, not a view inside the main TUI.
- **`argus init`** opens the wizard. **`argus init --check`** prints the same prerequisite checks non-interactively and exits 1 on a required failure.
- Steps: **Welcome**, **Prerequisites** (reuses `internal/prereq`; `r` re-checks; a required failure blocks Next until fixed), **Finish** (summarizes warnings, points at `argus`).
- Every screen shows a bottom key legend generated from the bindings the screen declares, so the legend and the key handling cannot drift.
- The only state written is `onboarding.completed_version`, and only on Finish.
- uxlog lines `[onboarding] step <id> <outcome>`.

## Later slices (not in this change)

The full design lives on branch `argus/argus-onboarding/onboarding-spec` (`openspec/changes/add-argus-init/`). Each slice below slots in as a new `Step` before `finish`; the engine does not change.

- **W2: agent choice.** Choose backends (Claude pre-selected), Automatic vs Fixed, check the chosen backends with a re-check and sign-in loop.
- **W3: repo scan and per-repo routing.** Opt-in scan under a chosen root, multi-select repos, per-repo backend/model/account pins (needs a per-project model override and a DB-settable routing strategy).
- **W4: Stop hook, autostart and safety.** Register the Claude Stop hook (with backup), install the LaunchAgent, permission mode and sandbox.
- **W5: optional configurations.** A checklist that becomes board todos.
- **W6: first-launch trigger and palette entry.** Welcome modal on first launch, the "Run setup" palette entry, empty-state guidance, `--yes` and `--step`.

## Capabilities

### New Capabilities

- `onboarding-wizard`: the step engine, the full-screen renderer, the key legend, the Welcome, Prerequisites and Finish steps, `argus init --check`, and the completed-version key.

### Modified Capabilities

None.

## Impact

- New `internal/onboarding`, `internal/tui/wizard`, `cmd/argus/init.go`; README Reference row; gotchas.
- Depends on `internal/prereq` (the `add-prerequisite-checks` change).
- Frontend parity: the wizard is terminal-only by design (CLI and TUI entry point). The web PWA and macOS app assume a host that is already set up. Named follow-ups: `web-onboarding-status` and `mac-onboarding-status` (show "setup incomplete" from `/api/prereqs`).
