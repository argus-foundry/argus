## Context

Two existing pieces are reused: `claudeaccount` status, already used by doctor to show Claude account sign-in, and the backend family registry (`agent.Families()`, `backendkind.Spec.Binaries`), which already knows every backend's binary names. Doctor's existing sections follow a "gather (I/O) in cmd/argus, diagnose (pure) in internal/doctor" split. This change copies that split.

## Goals / Non-Goals

**Goals:**

- One engine used by `argus doctor`, `argus init`, the TUI first-run flow, and REST.
- Every failing check prints a copy-pasteable fix.
- The launchd daemon finds the same CLIs the user's shell finds.

**Non-Goals:**

- Installing anything. The checks report and suggest; `argus init` decides whether to run a fix.
- Linux and Windows support. Non-darwin hosts get one `fail` platform check with the text "Argus currently supports macOS only".
- Rendering prerequisites in the web and macOS UIs. These are named follow-ups `web-prereq-panel` and `mac-prereq-panel`; the REST endpoint ships now so they need no daemon work.
- Homebrew or release-binary install routes. Noted as a later option; `go install` stays the only route.

## Decisions

- **D1: the check ID is the stable contract.** IDs look like `platform.macos`, `git.version`, `backend.claude.binary`, `backend.claude.auth`, `daemon.reachable` and `launchd.path.claude`. The wizard, the JSON output and the tutorial refer to them by ID, never by display text.
- **D2: sign-in probes per backend**, chosen through a new optional `Family.AuthProbe` registry field, so there is no branching on backend identity outside `backends.go`:
  - claude: the existing `claudeaccount` status for the default account and every configured account.
  - codex: `codex login status` (exit 0 means signed in).
  - opencode: `opencode auth list` (at least one provider means signed in).
  - pi, omp, antigravity, cursor, custom: `unknown`, with detail "sign-in can't be checked; run `<cmd>` once in a terminal". `unknown` never fails the run.
  - Every probe runs with a 5s timeout and a scrubbed environment (the parent-session markers stripped as at spawn).
- **D3: login-shell PATH capture.** Run `$SHELL -lic 'printf %s "$PATH"'` with a 3s timeout, stdin closed and `TERM=dumb`. On timeout or error, fall back to the plain fixed list and record a `warn` on `launchd.path.shell`. An interactive shell (`-i`) is needed because nvm and asdf hook into rc files that only interactive shells read.
- **D4: preflight lives inside `agent.CreateAndStart` before `CreateWorktree`.** It uses the daemon process's own PATH, because that is the PATH the agent will actually run with. Remote clients therefore see daemon-side truth.
- **D5: exit codes.** `fail` gives 1 and anything else gives 0. This keeps the existing doctor contract that a non-zero exit means "act now".

## Risks / Trade-offs

- [The interactive shell prints banners or hangs] → Use the timeout and read stdout only. The value is taken from the last line, and empty output falls back.
- [`codex login status` output changes between versions] → Only the exit code is read.
- [A spawn preflight false-negative blocks a working custom backend] → For custom backends only the first word of `Command` is resolved, and an absolute path is checked with `os.Stat` plus the executable bit, the same rule as `secretregistry.go`.
