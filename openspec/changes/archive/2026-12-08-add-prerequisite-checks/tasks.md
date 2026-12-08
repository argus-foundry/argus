## 1. Check engine

- [x] 1.1 `internal/prereq`: `Result`/`Status` types, `Run(ctx, Probes, Selection)`, table tests for every status path
- [x] 1.2 Platform, git version, Go and `sandbox-exec` checks with injected probes
- [x] 1.3 `Family.Prereq` (install fix, login fix, sign-in probe); claude, codex and opencode probes; the rest `unknown`
- [x] 1.4 Backend binary and `--version` runnable checks driven by `backendkind.Spec.Binaries`; default-backend-required rule
- [x] 1.5 Daemon reachable check (socket dial, 2s timeout)
- [x] 1.6 Optional `gh` (installed, `gh auth status`) and `tailscale` checks, `warn` at most

## 2. Surfaces

- [x] 2.1 `argus doctor` prints Prerequisites first; `--prereqs` and `--json` flags; exit code rule
- [x] 2.2 uxlog line `[prereq] check <id> <status>`
- [x] 2.3 README Reference: doctor flags

## 3. Wrap-up

- [x] 3.1 Gotchas: probe env scrubbing; required-vs-optional backends; unknown never fails
- [x] 3.2 `make pre-pr` green; archive the change in the same PR
