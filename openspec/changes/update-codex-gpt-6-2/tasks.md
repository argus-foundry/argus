## 1. Model list and seed profiles

- [ ] 1.1 Prepend `gpt-6.2-sol` and `gpt-6.2-astra` to the codex `KnownModels` in `internal/agent/backends.go`
- [ ] 1.2 Remap seed profiles: `gpt-6-astra` to `gpt-6.2-astra`, `gpt-6-sol` to `gpt-6.2-sol` (`gpt-6-luna` unchanged)
- [ ] 1.3 Update tests that mirror or assert the real codex `KnownModels` list

## 2. Pricing

- [ ] 2.1 Add `gpt-6.2-sol` and `gpt-6.2-astra` (with long-context tier) to `internal/pricing/rates.toml`
- [ ] 2.2 Add a pricing load test asserting both entries are present in the embedded default

## 3. Spawn surface and docs

- [ ] 3.1 Bump `SupervisorSpawnSurface`, add a history bullet, refresh `SpawnSurfaceDigest` from the guard test
- [ ] 3.2 Refresh README model list, `update-agent-models` skill text, and the model-selection gotcha in `context/knowledge/gotchas/misc.md`

## 4. Verify

- [ ] 4.1 `go build ./...`, `go vet ./...`, `goimports -l .`, `go test ./...` all green
- [ ] 4.2 `openspec validate --all --strict` passes
