## Why

Nothing tells a new user that their setup can't work until a task silently fails. A backend CLI that isn't installed or isn't signed in produces a dead agent pane rather than an error: `internal/agent/backends.go` only checks binaries with `LookPath` for the Cursor and Antigravity global-config injection, never before a spawn. The launchd agent runs the daemon with a hardcoded PATH (`internal/launchagent/launchagent_darwin.go`, `~/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`). So a `claude` installed through npm-global, bun, nvm, asdf or mise works from the user's shell but not from the auto-started daemon. `argus doctor` reports binary coherence, hooks, secrets and profiles, but has no prerequisite checks. The onboarding wizard (`add-argus-init`) needs one reusable set of checks to run, and these checks are useful on their own.

## What Changes

- New `internal/prereq` package with a pure check engine. Each check returns a status (`ok`, `warn`, `fail`, `skip`, `unknown`), a one-line detail, and the exact fix command. Probes are injected, so every branch is unit-testable.
- The checks cover: macOS platform; git present and at least version 2.38 (needed for `worktree add --orphan`); Go toolchain (warn only); `sandbox-exec`; each selected backend's CLI found, runnable (`--version` within 5s) and signed in; daemon reachable; launchd job installed and loaded, and its PATH resolves every selected backend binary; optional `gh` installed and authenticated; optional `tailscale`.
- `argus doctor` gains a Prerequisites section printed before the existing sections. `argus doctor --prereqs` prints only that section, and `--json` emits a machine-readable result. Exit code 1 when any check is `fail`.
- The launchd plist PATH is computed when `argus daemon install` runs: directories of the resolved backend, git and gh binaries, then the user's login-shell PATH, then the existing fixed directories. Duplicates are removed and first-seen order is kept.
- Spawn preflight: creating or starting a task whose backend binary cannot be resolved on the daemon's PATH fails before any worktree is created. The error names the binary, the PATH searched, and the fix.
- The REST API gains `GET /api/prereqs` (read-only, same result shape), so the web and macOS clients can show it later.

## Capabilities

### New Capabilities

- `prerequisite-checks`: the check engine, its catalog of checks, the doctor section, CLI flags, JSON shape and REST endpoint.

### Modified Capabilities

- `os-integration`: the plist PATH is computed from resolved binaries and the login shell instead of a fixed string.
- `agent-execution`: adds a backend binary preflight before worktree creation.

## Impact

- New: `internal/prereq`. Touched: `cmd/argus/doctor.go`, `internal/launchagent`, `internal/agent` (CreateAndStart preflight), `internal/api` (one GET route), README Reference (doctor and REST tables).
- Sign-in probes call each CLI's own status command and never read credential files, matching the existing advisory sign-in rule from add-agent-accounts.
- Frontend parity: the TUI uses it through `add-argus-init`. Web and macOS rendering of `/api/prereqs` are named follow-ups (`web-prereq-panel`, `mac-prereq-panel`), recorded in design Non-Goals.
