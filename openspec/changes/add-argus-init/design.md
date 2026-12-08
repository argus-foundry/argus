## Context

New users arrive in one of two ways: they ran `go install` and read the README, or someone told them to type `argus`. Prerequisite failures (a missing CLI, a CLI that isn't signed in, launchd unable to see the CLI) are best fixed in a real terminal, because sign-in commands such as `claude` and `codex login` are interactive programs. The TUI requires a controlling terminal and auto-starts a daemon that would already be running with a broken PATH.

## Goals / Non-Goals

**Goals:**

- From `go install` to a working first task in under five minutes for a Claude-only user.
- Every step can be re-run, is idempotent, and can be skipped.
- The CLI and TUI paths can never diverge, because they share one engine.

**Non-Goals:**

- Installing LLM CLIs for the user. The wizard shows install commands and re-checks.
- A web or macOS wizard (named follow-ups in the proposal).
- Homebrew or release binaries. The README notes them as a later install option.
- Board seeding (added as step 11 by `add-onboarding-board`) and the tutorial itself (`add-tui-tutorial`).

## Decisions

- **D1: both a CLI command and a TUI flow, sharing one engine.**
  - The CLI is primary for people arriving through `go install`. It runs before any daemon, so the auto-start install sees a fixed PATH. It can launch interactive sign-ins in the same terminal (`Run "codex login" now? [Y/n]`). It is scriptable with `--yes` and `--check`.
  - The TUI flow catches people who just type `argus`. It also covers re-running setup later, which the TUI can do in place. Inside the TUI, sign-in steps cannot host an interactive CLI cleanly, so they show the command and a re-check button, with the hint "or run `argus init --step backends.check` in another terminal".
  - Shipping only one would leave one of the two arrival paths unguided.
- **D2: the step engine is pure.** Steps take a `UI` interface and a `Deps` struct (prereq runner, catalog, store, playground, hook registrar, launchagent). Both renderers are thin. Each step is tested with a scripted fake UI.
- **D3: what "install plugins/skills/MCP per LLM" actually means.** Argus already injects skills and the MCP endpoint into every launch, per backend family (`--add-dir`, a per-launch MCP config, Codex `CODEX_HOME`, OpenCode and Pi session flags, global configs for Antigravity and Cursor), so nothing per-LLM needs installing. Step 4 therefore:
  - registers the Claude Code Stop hook (`argus coord-hook`) in `~/.claude/settings.json`, which coordinator context management requires and doctor already checks. It shows the exact JSON it will add, writes a timestamped backup, and is idempotent.
  - reports for each other selected backend that "skills and agent tools are delivered each launch; nothing to install".
  - offers to pre-run the daemon's global config injection for Antigravity and Cursor if selected, so the first task does not pay the cost.
- **D4: the first-launch trigger is strict.** It fires only when `onboarding.completed_version` is unset and there are no projects and no tasks, so existing users are never interrupted. "Don't ask again" sets the completed version without running anything.
- **D5: the walkthrough covers common settings only (Aaron's Settings scope decision).** It steps through the `common` catalog entries in catalog order. Each entry shows the label, current value, default and details. Enter keeps the current value; the type-specific control changes it. Every write goes through `catalog.Set`, so config.toml-owned keys show as fixed. The last screen says "N advanced settings are listed read-only in Settings → Advanced; change them in ~/.argus/config.toml (see the README configuration reference)".
- **D6: what blocks.** Only three conditions block finishing: `platform.macos` failing, `git.version` failing, or no selected backend whose binary check passes. Everything else can be finished with warnings, and the summary lists the failing check IDs and their fixes.
- **D7: step IDs** are `platform`, `backends.choose`, `backends.check`, `agents.connect`, `identity`, `safety`, `daemon.autostart`, `project.first`, `settings.walkthrough` and `finish`. `--step` accepts these IDs.

## Risks / Trade-offs

- [Editing `~/.claude/settings.json` could clobber user hooks] → Parse, merge and write; only append our hook entry when missing; keep the backup; abort without writing if the JSON doesn't parse.
- [`--yes` installs a LaunchAgent without asking] → Documented. `--yes` is opt-in and intended for scripted installs.
- [The TUI wizard opens before the daemon is healthy] → The TUI renderer runs the steps that need the daemon only after `daemon.reachable` passes, and offers "Start daemon" otherwise.
