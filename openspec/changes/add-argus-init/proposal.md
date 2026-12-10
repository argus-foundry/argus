## Why

Getting started with Argus today means reading the README's Getting Started section, which is below the fold after the marketing half. Then you install a CLI with no check that it works, launch an empty task list that only says "Press [n] to create your first task" (which fails because no project exists), find Settings → Projects to add one, and learn the rest of the configuration from a README full of `config.toml` snippets. There is no guided path, no check that the chosen LLM CLIs work, and nothing that wires up the one global integration Argus needs (the Claude Code Stop hook that coordinator context management depends on).

## What Changes

- New shared onboarding engine, `internal/onboarding`: an ordered list of steps, each with an ID, an applicability check, and a run function against a small UI interface (prompt, select, multi-select, confirm, show results). Two renderers implement the interface: a plain-terminal CLI renderer and a TUI modal renderer.
- **`argus init`** CLI command runs the wizard in a plain terminal. Flags: `--check` runs prerequisites only, non-interactively, with exit codes; `--yes` accepts every recommended default (Claude only, playground project, install auto-start); `--step <id>` re-runs one step.
- **TUI first-launch flow**: when the wizard has never completed and the database has no projects and no tasks, the TUI opens a Welcome modal offering "Set up Argus (recommended)", "Skip for now" and "Don't ask again". The same flow can be re-run from the command palette ("Run setup") and from a Settings → System row.
- Wizard steps:
  1. Platform and toolchain checks.
  2. Choose LLMs: multi-select over every built-in backend, showing installed and signed-in status, with Claude pre-selected and the guidance "Starting with just Claude is the fastest way in; add others any time in Settings → Backends". Then agent selection: **Automatic** (Argus picks the agent and account with the most available usage per task, using the existing `dynamic` backend and routing tiers with the `headroom` strategy; coordinators already stay on Claude-capable backends) or **Fixed** (one default backend).
  3. Check the selected backends, with fix commands and a re-check loop.
  4. Connect agents to Argus: register the Claude Stop hook with consent and a backup, and confirm that skills and MCP are delivered per launch so nothing else needs installing.
  5. Your name on the board.
  6. Safety: permission mode and sandbox.
  7. Auto-start the daemon at login.
  8. Practice project (`argus-tour`), or skip.
  9. Optional repository scan: off unless enabled; pick a root directory (prefilled with an existing `~/code`, `~/Development` and so on), multi-select the git repos found under it.
  Repositories added in 8 and 9 default to Automatic; any repo can pin a backend, model and account (written as the project backend override, a new project model override, and `project_accounts`), with "apply to all selected".
  10. Settings walkthrough: the UI-tier settings (about 20), or skip; it ends by pointing at where config-file settings live.
  11. Optional configurations: a checklist of the config-file settings groups (diligence profiles, model per archetype, routing tiers and thresholds, and so on), each with a one-line explanation and its default. Nothing is required. Each checked group becomes a todo on the board of one "argus setup" task (Claude, in the practice project or a `~/argus-setup` scratch project). That task's agent interviews the user about every checked group and writes one reviewable, idempotent shell script that the user runs outside the sandbox. The script backs up each file, prints a diff and contains no secrets. The agent resolves each todo after re-reading the configuration confirms it.
  12. Finish. (The tutorial offer is parked with `add-tui-tutorial`.)
- Every wizard screen, in both renderers, shows a one-line key legend generated from that screen's own bindings (for example `j/k or ↑/↓ move · space select · enter continue · esc back · q quit`).
- Wizard state is stored under DB config keys `onboarding.completed_version` and `onboarding.backends`. Re-running is always safe: every step is idempotent.
- The empty task list gives useful guidance. With no projects it shows "No projects yet: [p] add a project · [t] take the tour · [ctrl+k] all commands". With projects but no tasks it shows the existing create hint. New rebindable task-list actions: `tasklist.add_project` (`p`, opens the existing quick-add/manual project dialog without going to Settings) and `tasklist.tour` (`t`, starts the tutorial once `add-tui-tutorial` lands; until then it opens the setup flow).
- README: move a 4-line Quick start (`go install …`, `argus init`, `argus`) to directly under the hero, and point Getting Started at `argus init`.

## Capabilities

### New Capabilities

- `onboarding-wizard`: the step engine, both renderers, every step's behavior, state, the CLI flags, and the TUI first-launch trigger.

### Modified Capabilities

- `task-list-view`: the empty-state banner distinguishes "no projects" from "no tasks" and offers add-project and tour actions.
- `keybindings`: adds `tasklist.add_project` and `tasklist.tour`.
- `config-management`: a per-project model override, and the routing strategy becomes a DB-settable key (config.toml still wins).

## Impact

- New `internal/onboarding`, `cmd/argus/init.go`, a TUI welcome modal and wizard renderer, empty-state changes, keymap additions, README.
- Depends on `add-prerequisite-checks` (steps 1, 3, 7), `add-settings-catalog` (steps 6, 10, 11), `add-playground-project` (step 8) and `neutralize-personal-defaults` (step 5 derivation). `decouple-mcp-from-kb` must land before the wizard can promise that coordinators work.
- Frontend parity: the wizard is TUI and CLI only. The web PWA and macOS app assume a host that is already set up. Named follow-ups: `web-onboarding-status` (show "setup incomplete" with the failing prereq IDs from `/api/prereqs`) and `mac-onboarding-status`.
