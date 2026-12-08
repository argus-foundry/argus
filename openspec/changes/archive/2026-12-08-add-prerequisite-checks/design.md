## Context

The backend family registry (`agent.Families()`, `backendkind.Spec.Binaries`) already knows every backend's binary names. Doctor's existing sections follow a "gather (I/O) in cmd/argus, diagnose (pure) elsewhere" split; this change copies it: `internal/prereq` is pure, `cmd/argus/doctor_prereq.go` wires real probes.

## Goals / Non-Goals

**Goals:**

- One engine that `argus doctor` uses now and `argus init` can reuse later.
- Every non-ok check prints a copy-pasteable fix.

**Non-Goals (named follow-ups, later slices of the onboarding work):**

- The launchd PATH computation (login-shell PATH capture, `ComputePlistPATH`) and the `launchd.installed` / `launchd.loaded` / `launchd.path.<name>` checks.
- The spawn preflight in `agent.CreateAndStart` (fail before creating a worktree when the backend binary is not on the daemon's PATH).
- `GET /api/prereqs` and the web and macOS prerequisite panels (`web-prereq-panel`, `mac-prereq-panel`).
- Per-account Claude sign-in checks: only the default account is probed in this slice.
- Installing anything. The checks report and suggest.
- Linux and Windows. Non-darwin hosts get one `fail` platform check.

## Decisions

- **D1: the check ID is the stable contract.** IDs: `platform.macos`, `git.version`, `go.toolchain`, `sandbox.exec`, `backend.<name>.binary`, `backend.<name>.auth`, `daemon.reachable`, `gh.installed`, `gh.auth`, `tailscale.installed`.
- **D2: sign-in probes per backend** via `Family.Prereq.Auth`: claude parses `claude auth status` JSON; codex uses only the exit code of `codex login status`; opencode reads the credential count from `opencode auth list` (unrecognized output is `unknown`, never a guess). Pi, omp, antigravity, cursor and custom report `unknown`, which never fails the run. Probes run with a 5s timeout and the parent-session markers stripped from the environment, as at spawn.
- **D3: required vs optional backends.** The spec draft said a missing CLI is `fail` for every selected backend, but `DefaultConfig` lists all seven families, which would fail a healthy Claude-only machine. The default backend (`defaults.backend`) is required; every other configured backend downgrades `fail` to `warn`. A sign-in `fail` for a non-default backend downgrades the same way.
- **D4: `daemon.reachable` is `warn`, not `fail`.** The daemon auto-starts, so a stopped daemon is normal for a new user. Fix: `argus daemon start`.
- **D5: exit codes.** `fail` gives 1 and anything else gives 0, preserving doctor's "non-zero means act now".
- **D6: `--json` implies `--prereqs`**, because only this section has a machine-readable form.

## Risks / Trade-offs

- [`codex login status` output changes between versions] → only the exit code is read; a timeout is `unknown`, not signed-out.
- [`opencode auth list` output changes] → unrecognized output is `unknown`.
- [Custom backends] → only the first word of `Command` is resolved on PATH.
