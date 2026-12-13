## 1. Tests first

- [ ] 1.1 Daemon test: with default config (`kb.enabled` false), the MCP server listens and `tools/list` includes task and Hera tools but not the KB tools
- [ ] 1.2 MCP test: calling `kb_search` with KB disabled returns the "knowledge base is off" tool error
- [ ] 1.3 MCP test: with KB enabled and the vault present, the KB tools are listed and the indexer starts

## 2. Implementation

- [ ] 2.1 Move MCP server construction and listen out of the `cfg.KB.Enabled` block in `internal/daemon/daemon.go`
- [ ] 2.2 Add a KB-wired flag in `internal/mcp` that gates KB tool listing and dispatch, mirroring how the other capabilities are gated
- [ ] 2.3 Start the indexer only when KB is enabled and the vault exists, and log `[mcp] kb tools off: <reason>` once at start-up
- [ ] 2.4 Update the README Reference MCP tools table to say the KB tools need `kb.enabled`

## 3. Wrap-up

- [ ] 3.1 Add a gotcha bullet to `context/knowledge/gotchas/misc.md` (MCP server is no longer KB-gated; resident still is)
- [ ] 3.2 `make pre-pr` green
- [ ] 3.3 Archive the change in the same PR
