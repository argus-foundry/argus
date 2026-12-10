## ADDED Requirements

### Requirement: Shared onboarding engine with two entry points

The system SHALL implement onboarding as one ordered list of idempotent steps run by a shared engine, rendered either by `argus init` in a plain terminal or by a modal flow inside the TUI. Both entry points SHALL run the same steps in the same order with the same outcomes. Every step SHALL be skippable and safe to re-run.

#### Scenario: Same steps in both renderers

- **WHEN** the step list is run by the CLI renderer and by the TUI renderer
- **THEN** both present the steps `platform`, `backends.choose`, `backends.check`, `agents.connect`, `identity`, `safety`, `daemon.autostart`, `projects.practice`, `projects.scan`, `settings.walkthrough`, `config.optional` and `finish` in that relative order, with `finish` last (other capabilities may register additional steps before `finish`)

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

`argus init` SHALL accept `--check`, which runs only the prerequisite checks non-interactively and exits 1 if any check fails; `--yes`, which accepts every recommended choice without prompting (Claude only, playground project, install auto-start, UI-tier settings unchanged); and `--step <id>`, which runs one step by its ID.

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

The `settings.walkthrough` step SHALL step through the `ui` settings-catalog entries only. Each entry SHALL show its label, current value, default, and details, and let the user keep or change the value. Every change SHALL be written through the settings catalog. Entries owned by config.toml SHALL be shown as fixed. The step SHALL end by saying how many config-file settings exist and where they live: the read-only Config file category in Settings, `~/.argus/config.toml`, and the README configuration reference.

#### Scenario: Keep by default

- **WHEN** the user presses Enter on an entry without changing it
- **THEN** the stored value is unchanged

#### Scenario: Config-file settings are not stepped through

- **WHEN** the walkthrough runs
- **THEN** no `config_file` entry is presented, and the final screen names the Config file category in Settings and `~/.argus/config.toml` as where config-file settings are changed

### Requirement: Completion, blocking rules, and state

The wizard SHALL refuse to finish only when `platform.macos` fails, `git.version` fails, or no chosen backend passes its binary check. Otherwise the `finish` step SHALL summarize remaining warnings with their fixes, record the wizard version in `onboarding.completed_version`, and offer to start the tutorial once a tutorial is available (`add-tui-tutorial` is parked, so no offer is shown until it lands).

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

### Requirement: Optional configurations step

The wizard SHALL include a `config.optional` step, titled "Optional configurations", after `settings.walkthrough` and as the last step this change defines before `finish`. It SHALL list every optional-configuration group from the settings catalog, which together cover every `config_file` entry. Each group SHALL show its title, one-line explanation and default summary. Every item SHALL start unchecked, and none SHALL be required: continuing with nothing checked SHALL finish the step with no side effects. `--yes` SHALL leave every item unchecked.

#### Scenario: Items show their defaults

- **WHEN** the step opens
- **THEN** each listed group shows its title, one-line explanation and default summary, and nothing is checked

#### Scenario: Nothing checked

- **WHEN** the user continues without checking any item
- **THEN** no task, board item or file is created

### Requirement: Checked items become setup todos

When at least one item is checked, the `config.optional` step SHALL create one task named "argus setup" on the Claude backend, or reuse it if it already exists. The task SHALL be in the practice project if `projects.practice` created one, otherwise in a scratch git repository at `~/argus-setup` registered as a project. The step SHALL add one todo per checked group to that task's board, each keyed `config.<group-id>` and stating the group's explanation and default. Re-running the step SHALL NOT duplicate a todo whose key already exists on the board in any state.

#### Scenario: Two items checked with a practice project

- **WHEN** the user checks "Model per archetype" and "Backend routing tiers and thresholds" and a practice project exists
- **THEN** one "argus setup" task exists in the practice project, and its board holds exactly two todos, keyed `config.archetype_models` and `config.routing_tiers`

#### Scenario: No practice project

- **WHEN** the user skipped `projects.practice` and checks one item
- **THEN** the "argus setup" task is created in the `~/argus-setup` scratch project

#### Scenario: Re-run does not duplicate

- **WHEN** the step runs again with the same item checked
- **THEN** the board still holds one todo for that item

### Requirement: Setup agent interview handoff

The "argus setup" task's prompt SHALL instruct its agent to interview the user about every open `config.*` todo on its board in one conversation, then author one setup script covering all of them. The agent SHALL NOT write `~/.argus` itself. It SHALL give the user the script's path and the command to run it outside the sandbox.

#### Scenario: One interview for all checked items

- **WHEN** the setup task starts with two open `config.*` todos
- **THEN** the agent asks about both items and produces a single script, not one per item

### Requirement: Setup script contract

The setup script SHALL be a shell script in the setup task's worktree that changes only `~/.argus/config.toml` and diligence profile files. It SHALL:

- be idempotent, so a second run changes nothing;
- copy every file it changes to a timestamped backup before writing;
- print a unified diff of every file it changes;
- contain no secret values, referring to secrets only by environment variable name or `op://` reference.

#### Scenario: Second run is a no-op

- **WHEN** the script is run twice
- **THEN** the second run writes nothing, makes no new backup, and prints no diff

#### Scenario: Backup and diff

- **WHEN** the script changes `~/.argus/config.toml`
- **THEN** a timestamped copy of the previous file exists beside it, and the diff of the change was printed

#### Scenario: Secrets are refused

- **WHEN** the user gives a credential value during the interview
- **THEN** the script refers to it by environment variable name or `op://` reference and never contains the value

### Requirement: Setup todos resolve on verification

After the user reports running the script, the setup agent SHALL re-read the effective configuration through the settings catalog and SHALL resolve each `config.*` todo only when every setting the script changed for that group reads back with the intended value. A todo whose values do not match SHALL stay open with a note naming the mismatched keys.

#### Scenario: Verified todo resolves

- **WHEN** the user ran the script and the catalog reads back the intended values for one group
- **THEN** that group's todo is resolved

#### Scenario: Mismatch keeps the todo open

- **WHEN** a key the script was meant to change still reads its old value
- **THEN** the todo stays open and its note names that key

