## 1. Check engine

- [ ] 1.1 `internal/prereq`: `Check`, `Status`, `Result` types; `Run(ctx, Probes, Selection) []Result`; table tests for every status path
- [ ] 1.2 Platform, git version, Go and `sandbox-exec` checks with injected probes
- [ ] 1.3 Add an optional `AuthProbe` to `agent.Family`; implement claude (claudeaccount), codex and opencode probes; the rest report `unknown`
- [ ] 1.4 Backend binary and `--version` runnable checks driven by `backendkind.Spec.Binaries`
- [ ] 1.5 Daemon reachable check (socket dial with a 2s timeout) and launchd installed/loaded checks
- [ ] 1.6 `launchd.path.<backend>` check: resolve each selected binary against the PATH baked into the installed plist
- [ ] 1.7 Optional `gh` (installed and `gh auth status`) and `tailscale` checks, which `warn` at most

## 2. launchd PATH

- [ ] 2.1 Login-shell PATH capture with timeout and fallback; tests with a fake shell script
- [ ] 2.2 `ComputePlistPATH(resolvedDirs, shellPATH, fixed)` with dedupe and order; tests
- [ ] 2.3 `argus daemon install` uses the computed PATH; update the plist test fixture

## 3. Surfaces

- [ ] 3.1 `argus doctor` prints the Prerequisites section first; `--prereqs` and `--json` flags; exit code rule
- [ ] 3.2 `GET /api/prereqs` returns the result list; httptest coverage
- [ ] 3.3 Spawn preflight in `agent.CreateAndStart` before `CreateWorktree`; tests prove no worktree or row is created on failure
- [ ] 3.4 uxlog and slog lines: `[prereq] check <id> <status>` and `[spawn] preflight failed: <binary>`
- [ ] 3.5 README Reference: doctor flags, the `/api/prereqs` row, and a Troubleshooting note about the launchd PATH

## 4. Wrap-up

- [ ] 4.1 Gotchas: login-shell capture needs `-i`; probe env scrubbing; preflight uses the daemon PATH, not the TUI's
- [ ] 4.2 `make pre-pr` green; archive the change in the same PR
