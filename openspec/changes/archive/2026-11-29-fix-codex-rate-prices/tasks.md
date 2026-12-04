## 1. Rates

- [x] 1.1 Add the `gpt-6.2-sol` long-context tier and a new `gpt-6-astra` entry to `internal/pricing/rates.toml`
- [x] 1.2 Set `cache_write_1h` to the 12-hour cache-write price on every Codex entry
- [x] 1.3 Rewrite the Codex pricing comments to cite OpenAI's official pricing page (checked 2026-11-29)

## 2. Tests

- [x] 2.1 Assert every Codex figure (all five rate classes, short and long context) for `gpt-6.2-astra`, `gpt-6.2-sol`, `gpt-6-astra`, and `gpt-6.1-sol` in `internal/pricing/load_test.go`
- [x] 2.2 Check `internal/codexcost` tests for fixtures that relied on `gpt-6.2-sol` having no long tier (none found)

## 3. Verify

- [x] 3.1 `make pre-pr` passes
- [x] 3.2 `openspec validate --all --strict` passes
