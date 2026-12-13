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
- Board seeding (added as a step before `finish` by `add-onboarding-board`) and the tutorial itself (`add-tui-tutorial`).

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
- **D5: the walkthrough covers UI-tier settings only (Aaron's Settings scope decision).** It steps through the `ui` catalog entries in catalog order. Each entry shows the label, current value, default and details. Enter keeps the current value; the type-specific control changes it. Every write goes through `catalog.Set`, so config.toml-owned keys show as fixed. The last screen says "N config-file settings are listed read-only in Settings → Config file; change them in ~/.argus/config.toml (see the README configuration reference)".
- **D6: what blocks.** Only three conditions block finishing: `platform.macos` failing, `git.version` failing, or no selected backend whose binary check passes. Everything else can be finished with warnings, and the summary lists the failing check IDs and their fixes.
- **D7: step IDs** are `platform`, `backends.choose`, `backends.check`, `agents.connect`, `identity`, `safety`, `daemon.autostart`, `projects.practice`, `projects.scan`, `settings.walkthrough`, `config.optional` and `finish`.
- **D8: key legends are generated, not written.** Each UI primitive (select, multi-select, confirm, text input, results) declares its key bindings once; the renderer draws the legend from that list and the key handler dispatches from it, so they cannot drift. A test walks every primitive.
- **D9: Automatic reuses routing that already exists.** `defaults.backend = "dynamic"` with `[[backend_routing.tier]]` entries and `strategy = "headroom"` already picks the backend and account with the most usage per task; coordinator creation already filters tiers to Claude-capable backends. So "Prefer Claude for coordinators" is not a new setting: the wizard states it as fixed behavior. Two gaps are filled: the strategy is config.toml-only today, so it becomes a DB key the wizard can write; and the wizard generates tiers from the chosen backends and accounts (probe `claude_usage` or `codex_usage`, otherwise `none`).
- **D10: per-repo pins reuse existing project fields.** Backend goes to the project's backend override and account to `project_accounts`. A project model override does not exist yet, so `[projects.<name>] model` is added (applied only when the task resolves to the project's own backend, so a model is never sent to the wrong CLI).
- **D11: the repo scan is constrained and opt-in.** It reuses the existing quick-add scanner, limited to the chosen root, so it never walks the whole home directory. `--step` accepts these IDs.

- **D12: optional configurations become a setup conversation, not a form (Aaron's 2026-12-08 direction).** Config-file settings have no screen by design, so the wizard only asks which groups the user wants to customize. An agent then talks the user through them. The wizard lists groups, not single keys (see the catalog's optional-configuration groups), which keeps the checklist to about a dozen lines.
- **D13: one setup task, one board, one script.** The wizard creates a single "argus setup" task on Claude. Its board holds one todo per checked group, so progress is visible and survives restarts. Its agent interviews the user about all the groups together and writes one script, because the changes often touch the same file. Agents cannot write `~/.argus` from the sandbox, so the user runs the script. A script also gives the user something to read before anything changes. The task lives in the practice project when there is one, because that project already exists to be harmless; otherwise in a scratch repo at `~/argus-setup`.
- **D14: the script contract is what makes it safe to run.** It must be idempotent, back up before writing, print a diff, and contain no secrets. The agent's prompt carries the contract. The agent resolves todos only after reading the effective values back through the settings catalog, so a script the user never ran, or one that failed halfway, leaves its todos open.

## Delivery slices

Aaron builds and checks each slice in the real TUI before the next one. Each slice ships its own tests and a short try-it recipe.

- **W1: shell and prerequisite checks.** The engine, both renderers, key legends, `argus init --check`, and the `platform` and `backends.check` steps.
- **W2: agent choice.** `backends.choose` with Automatic or Fixed, generated routing tiers, and the routing strategy as a DB key.
- **W3: repo scan and per-repo routing.** `projects.practice`, `projects.scan`, per-repo pins, and the project model override.
- **W4: agent connection, autostart and safety.** `agents.connect` (the Stop hook), `identity`, `safety`, and `daemon.autostart`.
- **W5: optional configurations.** `config.optional`, the "argus setup" task and board todos, the interview prompt, and the script contract.
- **W6: first-launch trigger and palette entry.** The Welcome modal, the strict first-launch rule, "Run setup" in the palette and in Settings → System, and the empty task-list banner and keys.

`settings.walkthrough` rides with W4, because it shares the catalog write path with `safety`.

## Risks / Trade-offs

- [A setup script the user runs blind] → It prints a diff, backs up every file, and is idempotent; the agent tells the user to read it first. It cannot carry secrets.
- [Editing `~/.claude/settings.json` could clobber user hooks] → Parse, merge and write; only append our hook entry when missing; keep the backup; abort without writing if the JSON doesn't parse.
- [`--yes` installs a LaunchAgent without asking] → Documented. `--yes` is opt-in and intended for scripted installs.
- [The TUI wizard opens before the daemon is healthy] → The TUI renderer runs the steps that need the daemon only after `daemon.reachable` passes, and offers "Start daemon" otherwise.
