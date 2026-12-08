## ADDED Requirements

### Requirement: Shared onboarding engine with two entry points

The system SHALL implement onboarding as one ordered list of idempotent steps run by a shared engine, rendered either by `argus init` in a plain terminal or by a modal flow inside the TUI. Both entry points SHALL run the same steps in the same order with the same outcomes. Every step SHALL be skippable and safe to re-run.

#### Scenario: Same steps in both renderers

- **WHEN** the step list is run by the CLI renderer and by the TUI renderer
- **THEN** both present the steps `platform`, `backends.choose`, `backends.check`, `agents.connect`, `identity`, `safety`, `daemon.autostart`, `projects.practice`, `projects.scan`, `settings.walkthrough` and `finish` in that relative order, with `finish` last (other capabilities may register additional steps before `finish`)

#### Scenario: Re-running changes nothing already done

- **WHEN** `argus init` is run a second time and every choice is accepted unchanged
- **THEN** no file, setting, project, or launchd job changes

### Requirement: Key legend on every screen

Every wizard screen, in both renderers, SHALL show a one-line key legend listing that screen's own bindings, for example `j/k or ↑/↓ move · space select · enter continue · esc back · q quit`. The legend SHALL be generated from the bindings the screen's widget actually handles, so a screen never shows a key it ignores or omits one it handles.

#### Scenario: Multi-select screen legend

- **WHEN** the `backends.choose` multi-select is shown
- **THEN** its legend includes move, `space select`, `enter continue`, `esc back` and `q quit`

#### Scenario: Legend matches handled keys

- **WHEN** the legend test renders every screen type
- **THEN** each legend entry is handled by that screen, and each handled key appears in the legend

### Requirement: CLI flags

`argus init` SHALL accept `--check`, which runs only the prerequisite checks non-interactively and exits 1 if any check fails; `--yes`, which accepts every recommended choice without prompting (Claude only, playground project, install auto-start, common settings unchanged); and `--step <id>`, which runs one step by its ID.

#### Scenario: Non-interactive check

- **WHEN** `argus init --check` runs on a machine where `backend.claude.binary` fails
- **THEN** no prompt is shown, the failing check and its fix are printed, and the exit code is 1

#### Scenario: Single step

- **WHEN** `argus init --step daemon.autostart` runs
- **THEN** only the auto-start step runs

### Requirement: Choosing LLM backends

The `backends.choose` step SHALL present every built-in backend as a multi-select, showing for each whether its CLI is installed and signed in, with Claude pre-selected and the guidance that starting with only Claude is the fastest way in and that others can be added later in Settings. After the multi-select, the step SHALL offer agent selection: **Automatic** (recommended when more than one backend or account is available), where Argus picks the agent and account with the most available usage for each task, or **Fixed**, where one chosen backend is the default. Automatic SHALL set `defaults.backend` to `dynamic`, set the routing strategy to `headroom`, and write a routing tier list built from the chosen backends and their accounts with the matching usage probes. Fixed SHALL ask which backend and set `defaults.backend` to it. Under Automatic, the step SHALL state that coordinators always run on a Claude-capable backend, because coordinator creation already filters routing to Claude-capable tiers; it SHALL NOT add a separate coordinator setting.

#### Scenario: Default selection

- **WHEN** the step opens on a fresh install
- **THEN** only Claude is selected and the guidance text is shown

#### Scenario: Automatic selection

- **WHEN** the user selects Claude and Codex and chooses Automatic
- **THEN** `defaults.backend` is `dynamic`, the routing strategy is `headroom`, and the tier list holds a Claude tier with probe `claude_usage` and a Codex tier with probe `codex_usage`

#### Scenario: Fixed selection

- **WHEN** the user selects Claude and Codex, chooses Fixed, and picks Codex
- **THEN** `defaults.backend` is `codex` and the tier list is unchanged

### Requirement: Checking chosen backends

The `backends.check` step SHALL run the binary and sign-in prerequisite checks for each chosen backend, show each non-passing check's fix, and offer to re-check. In the CLI renderer it SHALL offer to run the backend's sign-in command in the same terminal. In the TUI renderer it SHALL show the command to run in another terminal.

#### Scenario: Sign in from the CLI

- **WHEN** `backend.codex.auth` fails under `argus init` and the user accepts the offer
- **THEN** `codex login` runs attached to the terminal, and the check is re-run afterwards

### Requirement: Connecting agents to Argus

The `agents.connect` step SHALL, when Claude is chosen and the Claude Code Stop hook for `argus coord-hook` is not registered, show the exact entry it will add to `~/.claude/settings.json` and, on consent, write it after saving a timestamped backup, preserving every existing entry. If the settings file is not valid JSON, it SHALL write nothing and report the parse error. For each chosen backend it SHALL report that Argus skills and agent tools are delivered on every launch and need no installation.

#### Scenario: Hook registered with backup

- **WHEN** the user consents and the hook is missing
- **THEN** the settings file gains the hook entry, every prior entry is preserved, and a backup file exists beside it

#### Scenario: Malformed settings file

- **WHEN** `~/.claude/settings.json` does not parse as JSON
- **THEN** the file is not modified and the step reports the parse error with its location

### Requirement: Identity, safety, and auto-start steps

The `identity` step SHALL ask for the name shown on boards, prefilled with the derived name. The `safety` step SHALL explain and offer the permission mode and sandbox settings, writing through the settings catalog. The `daemon.autostart` step SHALL offer to install the LaunchAgent and SHALL then run the launchd PATH checks for the chosen backends.

#### Scenario: Auto-start verifies PATH

- **WHEN** the user installs auto-start and the chosen backend resolves only through the login-shell PATH
- **THEN** the LaunchAgent is installed with that directory in its PATH and `launchd.path.<backend>` passes

### Requirement: Practice project step

The `projects.practice` step SHALL offer to create the practice project (the playground, `argus-tour`), recommended when the user wants the tutorial, or skip.

#### Scenario: Practice project chosen

- **WHEN** the user accepts the practice project
- **THEN** the playground project exists and is registered when the step completes

### Requirement: Optional repository scan step

The `projects.scan` step SHALL be off unless the user turns it on. When on, it SHALL ask for a root directory to constrain the scan, prefilled with the first existing of `~/code`, `~/Development`, `~/src` and `~/projects` and editable, then list the git repositories found under that root, and let the user multi-select which to register. Only selected repositories SHALL be registered.

#### Scenario: Scan off by default

- **WHEN** the user presses Enter on the step's first screen without enabling it
- **THEN** no directory is scanned and no project is registered

#### Scenario: Scan constrained to the chosen root

- **WHEN** the user enables the scan and enters root `~/Development/work`
- **THEN** only git repositories under `~/Development/work` are listed, and only the selected ones are registered

### Requirement: Per-repository agent choice

When the practice project or scanned repositories are added, each repository SHALL default to Automatic, which writes no per-project override. For any repository the user MAY instead pin a backend, model and account, which SHALL be written as the project's backend override, the project's model override, and its `project_accounts` entry. An "apply to all selected" action SHALL copy the focused repository's choice to every selected repository. Pinning SHALL NOT be offered for a backend that was not chosen in `backends.choose`.

#### Scenario: Automatic writes no override

- **WHEN** a repository is added with the default choice
- **THEN** its project has no backend or model override and no `project_accounts` entry

#### Scenario: Pin applied to all selected

- **WHEN** the user pins backend `claude`, model `sonnet` and account `work` on one repository and chooses "apply to all selected" with three repositories selected
- **THEN** all three projects have backend `claude`, model `sonnet`, and `project_accounts` entry `work`

### Requirement: Settings walkthrough

The `settings.walkthrough` step SHALL step through the `common` settings-catalog entries only. Each entry SHALL show its label, current value, default, and details, and let the user keep or change the value. Every change SHALL be written through the settings catalog. Entries owned by config.toml SHALL be shown as fixed. The step SHALL end by saying how many advanced settings exist and where they live: the read-only Advanced category in Settings, `~/.argus/config.toml`, and the README configuration reference.

#### Scenario: Keep by default

- **WHEN** the user presses Enter on an entry without changing it
- **THEN** the stored value is unchanged

#### Scenario: Advanced settings are not stepped through

- **WHEN** the walkthrough runs
- **THEN** no `advanced` entry is presented, and the final screen names the Advanced category in Settings and `~/.argus/config.toml` as where advanced settings are changed

### Requirement: Completion, blocking rules, and state

The wizard SHALL refuse to finish only when `platform.macos` fails, `git.version` fails, or no chosen backend passes its binary check. Otherwise the `finish` step SHALL summarize remaining warnings with their fixes, record the wizard version in `onboarding.completed_version`, and offer to start the tutorial.

#### Scenario: Finish with warnings

- **WHEN** every blocking check passes but `gh.installed` warns
- **THEN** the wizard finishes, records the completed version, and lists the gh warning with its fix

### Requirement: TUI first-launch trigger

The TUI SHALL open the Welcome modal on start-up only when `onboarding.completed_version` is unset and there are no projects and no tasks. The modal SHALL offer "Set up Argus", "Skip for now" (asks again next launch), and "Don't ask again" (records the completed version without running steps). Setup SHALL also be reachable later from the command palette and from Settings → System.

#### Scenario: Existing user never interrupted

- **WHEN** the TUI starts with at least one task and no recorded completed version
- **THEN** no Welcome modal is shown

#### Scenario: Don't ask again

- **WHEN** the user chooses "Don't ask again"
- **THEN** the completed version is recorded and the modal does not appear on later launches
