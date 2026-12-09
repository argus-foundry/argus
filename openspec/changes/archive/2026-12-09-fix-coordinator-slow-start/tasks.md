## 1. Public key reuse

- [x] 1.1 Test: a second launch with a cached key does not call the resolver synchronously; a stale entry triggers exactly one background refresh; a failed refresh keeps the cached value; a failed first resolve is not cached
- [x] 1.2 Implement the per-reference cache in `internal/agent/git_policy.go`

## 2. Coordinator survives an ambiguous start

- [x] 2.1 Test: `SpawnHeraCoordinator` with a runner returning `ErrStartAmbiguous` keeps orchestrator/role/binding and returns `StartPending`; a definitive start error still unwinds
- [x] 2.2 Implement in `internal/agent/hera_spawn.go`
- [x] 2.3 TUI: resolve the pending row to the real orchestrator and show a notice (test via `spawnHeraCoordinatorFn`)
- [x] 2.4 REST: 201 with `start_pending` (handler test)

## 3. Close-out

- [x] 3.1 Gotcha bullets (misc.md signing, hera-view.md)
- [x] 3.2 `make pre-pr`
