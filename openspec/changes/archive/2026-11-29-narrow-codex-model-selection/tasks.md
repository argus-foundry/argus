## 1. Selection

- [x] 1.1 Set the codex `KnownModels` in `internal/agent/backends.go` to `gpt-6.2-sol`, `gpt-6.2-astra`
- [x] 1.2 Remap seed `gpt-6-luna` archetypes to `gpt-6.2-sol` in `internal/profiles/seeds/default.toml`
- [x] 1.3 Move tests that used a dropped id as a valid example to a 6.2 id; update the mirrored lists
- [x] 1.4 Add tests that every dropped id is rejected, and that a task pinned to one falls through on restart and resume
- [x] 1.5 Switch Codex auto-naming (`internal/llm/naming_backend.go`) to `gpt-6.2-sol`

## 2. Spawn surface and docs

- [x] 2.1 Bump `SupervisorSpawnSurface` to 63 with a history line, and re-record `SpawnSurfaceDigest`
- [x] 2.2 Refresh README, the `update-agent-models` skill, the `argus-resolve-model` example, and the gotcha in `context/knowledge/gotchas/misc.md`

## 3. Verify

- [x] 3.1 `make pre-pr` passes
- [x] 3.2 `openspec validate --all --strict` passes
