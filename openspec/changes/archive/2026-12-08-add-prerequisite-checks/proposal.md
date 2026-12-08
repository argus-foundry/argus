## Why

Nothing tells a new user that their setup can't work until a task silently fails. A backend CLI that isn't installed or isn't signed in produces a dead agent pane rather than an error. `argus doctor` reports binary coherence, hooks, secrets and profiles, but has no prerequisite checks. The onboarding work (`add-argus-init`) needs one reusable set of checks, and they are useful on their own. This is the first, small slice: the check engine and the doctor surface.

## What Changes

- New `internal/prereq` package with a pure check engine. Each check returns a status (`ok`, `warn`, `fail`, `skip`, `unknown`), a one-line detail, and the exact fix command. Probes are injected, so every branch is unit-testable.
- Checks: macOS platform; git at least 2.38; Go (warn only); `sandbox-exec`; each configured backend's CLI found, runnable (`--version` within 5s) and signed in; daemon reachable; optional `gh` (installed, signed in) and `tailscale`.
- `argus doctor` prints a Prerequisites section first. `argus doctor --prereqs` prints only it, `--json` emits machine-readable output, and the exit code is 1 when any check is `fail`.
- New optional `Family.Prereq` registry field (install fix, login fix, sign-in probe) so no code branches on backend identity outside `backends.go`.
- The default backend is required (missing or signed out is `fail`); other configured backends are optional (the same problems are `warn`), so a fresh machine that only uses Claude is not failed for lacking Cursor.

## Capabilities

### New Capabilities

- `prerequisite-checks`: the check engine, its catalog, the doctor section and flags, and the JSON shape.

### Modified Capabilities

None.

## Impact

- New: `internal/prereq`, `internal/agent/prereq.go`, `cmd/argus/doctor_prereq.go`. Touched: `cmd/argus/doctor.go`, `internal/agent/backends.go` (one field), README Reference.
- Sign-in probes call each CLI's own status command and never read credential files.
- Frontend parity: this is a CLI diagnostic with no REST surface yet, so the web and macOS clients are unaffected. A REST endpoint and web/macOS rendering are named follow-ups (see design Non-Goals).
