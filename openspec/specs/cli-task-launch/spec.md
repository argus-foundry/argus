# cli-task-launch Specification

## Purpose

Launch a normal Argus task from a local shell without opening the TUI. The daemon resolves the project and owns task creation and session launch.

## Requirements

### Requirement: Submit a task from the local CLI

Argus SHALL accept `argus start [-p <project>] <prompt>` with `--project` as the long form of `-p`. This invocation SHALL submit one creation request to the running local daemon and SHALL NOT open the TUI, attach to the session, start a daemon, or open a local task runner. The daemon SHALL use the normal headless task launch path, including prompt-derived naming and configured routing defaults.

#### Scenario: Launch succeeds

- **WHEN** a non-blank prompt and a valid explicit or inferred project are submitted and the daemon reports a successful start
- **THEN** the command exits successfully and prints the task ID and resolved project

#### Scenario: Invalid invocation

- **WHEN** the prompt is missing or blank, the supplied project name is blank, or the launch invocation contains unsupported arguments
- **THEN** the command reports a usage error without creating a task or opening the TUI

#### Scenario: Help requested

- **WHEN** the caller runs `argus start --help`
- **THEN** the command prints usage and exits successfully without contacting the daemon

#### Scenario: No daemon or launch fails

- **WHEN** the local daemon is unavailable or rejects the request
- **THEN** the command exits nonzero with an actionable diagnostic and does not fall back to another launch path
- **AND** the command bounds the wait for a reply, warns the caller to check the task list when the result is unknown, and never automatically retries creation

### Requirement: Resolve CLI task project

The daemon SHALL use the exact configured project name provided by `-p` in preference to current-directory inference. Without `-p`, it SHALL match the caller's working directory against configured project roots and recorded task worktree roots for configured projects, using canonical paths and directory boundaries. The deepest containing root wins; if equally specific matches name different projects, the daemon SHALL require `-p`.

#### Scenario: Active project inferred

- **WHEN** the shell is in a registered project checkout or a task worktree, including a nested directory
- **THEN** the daemon launches in the matching configured project without requiring `-p`

#### Scenario: Explicit override

- **WHEN** the shell is outside all projects or inside a different one and `-p` names a configured project
- **THEN** the daemon uses the named project

#### Scenario: Project cannot be resolved

- **WHEN** the shell has no unique project match and `-p` was not supplied
- **THEN** the daemon creates no task and returns an error directing the caller to `-p <project>`
- **AND** an explicitly unknown project is rejected rather than falling back to inference
