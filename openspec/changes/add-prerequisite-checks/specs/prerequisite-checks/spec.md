## ADDED Requirements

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

#### Scenario: Backend without a sign-in probe

- **WHEN** `pi` is selected
- **THEN** `backend.pi.auth` reports `unknown` and does not cause a non-zero exit

### Requirement: Daemon and launchd checks

The catalog SHALL include `daemon.reachable` (the daemon socket accepts a connection within 2 seconds), `launchd.installed` and `launchd.loaded` (warn when absent, because auto-start is optional), and `launchd.path.<name>` for each selected backend, which fails when the backend's binary does not resolve against the PATH recorded in the installed plist.

#### Scenario: launchd cannot see an npm-installed CLI

- **WHEN** `claude` resolves in the user's shell to `~/.npm-global/bin/claude` and the installed plist PATH lacks that directory
- **THEN** `launchd.path.claude` reports `fail` with the fix `argus daemon install`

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

### Requirement: Prerequisites over REST

The REST API SHALL serve `GET /api/prereqs`, returning the same result list as the doctor JSON output, evaluated on the daemon host.

#### Scenario: Remote client reads daemon-side truth

- **WHEN** an authenticated client calls `GET /api/prereqs`
- **THEN** the response lists results evaluated with the daemon's PATH and environment
