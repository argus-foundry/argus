## 1. Model list and seed profiles

- [x] 1.1 Prepend `gpt-6.2-sol` and `gpt-6.2-astra` to the codex `KnownModels` in `internal/agent/backends.go`
- [x] 1.2 Remap seed profiles: `gpt-6-astra` to `gpt-6.2-astra`, `gpt-6-sol` to `gpt-6.2-sol` (`gpt-6-luna` unchanged)
- [x] 1.3 Update tests that mirror or assert the real codex `KnownModels` list and pin seed tier choices

## 2. Pricing

- [x] 2.1 Add `gpt-6.2-sol` and `gpt-6.2-astra` (with long-context tier) to `internal/pricing/rates.toml`
- [x] 2.2 Add a pricing load test asserting both entries, all five rate classes, and long-context threshold behavior

## 3. Spawn surface and docs

- [x] 3.1 Bump `SupervisorSpawnSurface`, add a history bullet, refresh `SpawnSurfaceDigest` from the guard test
- [x] 3.2 Refresh README model list, MCP/builtin examples, `update-agent-models` skill text, and the model-selection gotcha in `context/knowledge/gotchas/misc.md`

## 4. Verify

- [x] 4.1 `make pre-pr` passes: build, vet, formatting, lint, vulnerability scan, full race suite with coverage gate, and workspace tests
- [x] 4.2 `openspec validate --all --strict` passes
