## 1. Daemon

- [x] Resolve explicit project names and infer projects by canonical checkout/worktree containment.
- [x] Add a daemon-only Unix JSON-RPC method that validates inputs and delegates to shared headless creation; log resolutions and outcomes without logging the prompt.
- [x] Use a bounded client call and distinguish an unknown outcome from a daemon-reported failure; do not retry creation.

## 2. CLI and verification

- [x] Route `start` with `-p` / `--project` to a non-interactive launch command before TUI startup; leave existing entry points intact.
- [x] Test flag parsing and dispatch, project inference (nested paths, worktrees, symlinks, false prefixes, and ambiguity), and successful/error RPC round trips using isolated fixtures.
- [x] Update the README Reference and daemon gotchas; run targeted tests and check the applicable quality gates.
- [x] Fold the delta into the base spec and archive this change before merge.
