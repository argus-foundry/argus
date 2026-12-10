## Context

`runner.Start` → `buildLaunchCmd` → `agentSigningEnvFor` → `ResolveSigningSecret` runs `op read <ref>/public key` on every launch. It deliberately skips the process-wide memo so that a rotated key reaches new sessions without restarting the supervisor. The TUI client's `Daemon.StartSession` budget is `rpcTimeout` (2s) for Claude-family backends.

## Decisions

- **D1 — stale-while-revalidate, not a plain memo.** A cached public key is returned immediately. If it is older than `publicKeyRefreshAfter` (1 min), one background refresh runs. A refresh that fails keeps the old value. Rotation still reaches new sessions (one launch late at most), which keeps the "Rotated key picked up by new sessions" scenario true. A stale public key cannot sign anything wrongly: the helper's verify-before-write already fails loudly on a mismatch. Only the public half is cached, and the private key is never touched.
- **D2 — fix the coordinator flow rather than only raising the timeout.** Any slow start (cold 1Password, a loaded machine) must not silently drop the team. On `ErrStartAmbiguous`, `SpawnHeraCoordinator` keeps the orchestrator, role and binding, loads the task row, and returns `StartPending=true` with a nil error. Unambiguous failures still unwind fully, as before.
- **D3 — no timeout change.** Raising `rpcTimeout` would slow every failure path. D1 removes the cause and D2 removes the consequence.

## Risks

- The first launch after a supervisor restart still takes about 2s. D2 covers coordinators; plain tasks were already preserved on an ambiguous start.
