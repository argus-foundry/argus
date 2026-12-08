# prerequisite-checks Specification

## Purpose
Tell a new or broken install exactly what is missing before a task silently fails: a fixed catalog of read-only prerequisite checks, each with a stable ID, a status and an exact fix command, surfaced by `argus doctor`.

## Requirements
### Requirement: Prerequisite check results

The system SHALL evaluate a fixed catalog of prerequisite checks and report, for each, a stable check ID, a status of `ok`, `warn`, `fail`, `skip` or `unknown`, a one-line detail, and, for every non-`ok` status, the exact fix command or instruction. Check evaluation SHALL be side-effect free: it SHALL NOT install, modify or sign in to anything.

#### Scenario: Every failing check carries a fix

- **WHEN** any check reports `fail` or `warn`
- **THEN** its result includes a non-empty fix string

#### Scenario: Checks change nothing

- **WHEN** the prerequisite checks run on a machine missing a backend CLI
- **THEN** no file, config value, or login state is changed by the run

### Requirement: Platform and toolchain checks

The catalog SHALL include: `platform.macos`, which fails on any non-darwin host with the detail "Argus currently supports macOS only"; `git.version`, which fails when git is missing or older than 2.38; `go.toolchain`, which warns at most when Go is missing, because Go is needed only to install or update Argus; and `sandbox.exec`, which warns when `sandbox-exec` is unavailable.

#### Scenario: Old git fails

- **WHEN** `git --version` reports 2.30
- **THEN** `git.version` reports `fail` with a fix naming an upgrade command

#### Scenario: Missing Go only warns

- **WHEN** `go` is not on PATH
- **THEN** `go.toolchain` reports `warn`, not `fail`

### Requirement: Backend CLI checks

For each selected backend, the catalog SHALL include `backend.<name>.binary`, which fails when none of the backend family's binaries resolves on PATH or when `--version` does not exit 0 within 5 seconds, and `backend.<name>.auth`, which reports `ok` or `fail` for backends whose family declares a sign-in probe and `unknown` for all others. Sign-in probes SHALL use the CLI's own status command and SHALL NOT read credential files.

#### Scenario: Missing Claude CLI

- **WHEN** `claude` is selected and not on PATH
- **THEN** `backend.claude.binary` reports `fail` with an install fix

#### Scenario: Codex not signed in

- **WHEN** `codex login status` exits non-zero
- **THEN** `backend.codex.auth` reports `fail` with the fix `codex login`

#### Scenario: Non-default backend is optional

- **WHEN** a configured backend that is not `defaults.backend` has no CLI on PATH
- **THEN** its binary check reports `warn` (not `fail`) and the run does not exit 1

#### Scenario: Backend without a sign-in probe

- **WHEN** `pi` is selected
- **THEN** `backend.pi.auth` reports `unknown` and does not cause a non-zero exit

### Requirement: Daemon check

The catalog SHALL include `daemon.reachable`, which reports `ok` when the daemon socket accepts a connection within 2 seconds and `warn` otherwise, with the fix `argus daemon start`, because the daemon auto-starts and a stopped daemon is normal.

#### Scenario: Daemon stopped

- **WHEN** the daemon socket does not accept a connection
- **THEN** `daemon.reachable` reports `warn` with the fix `argus daemon start`

### Requirement: Optional tool checks

The catalog SHALL include `gh.installed`, `gh.auth` and `tailscale.installed`, which SHALL report at most `warn`, naming the features that degrade without them.

#### Scenario: gh absent

- **WHEN** `gh` is not on PATH
- **THEN** `gh.installed` reports `warn` naming the PR-status indicator and open-PR key

### Requirement: Doctor prerequisites section

`argus doctor` SHALL print a Prerequisites section before its existing sections. `argus doctor --prereqs` SHALL print only that section. `--json` SHALL emit the result list as JSON. The command SHALL exit 1 when any prerequisite check reports `fail`, in addition to its existing exit rules.

#### Scenario: Prereqs-only run

- **WHEN** the user runs `argus doctor --prereqs` with all checks passing
- **THEN** only the Prerequisites section is printed and the exit code is 0

#### Scenario: JSON output

- **WHEN** the user runs `argus doctor --prereqs --json`
- **THEN** stdout is a JSON array of objects with `id`, `status`, `detail` and `fix`

