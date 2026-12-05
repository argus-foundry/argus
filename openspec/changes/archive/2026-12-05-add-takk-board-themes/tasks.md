## 1. Takk bump

- [x] 1.1 `make takk-bump VERSION=v0.7.0`; read the v0.6.0→v0.7.0 diff for breaking changes

## 2. Implementation

- [x] 2.1 Allow the three theme assets in `takkDecideRoute`
- [x] 2.2 Add `[board] theme`; pass it as `embed.Options.Theme`; log it
- [x] 2.3 Default `[board] port` 7746

## 3. Tests and docs

- [x] 3.1 Proxy test loading `/decide` and every referenced asset against real embedded Takk
- [x] 3.2 Config default/override tests; daemon theme wiring test
- [x] 3.3 README `[board]` table, AGENTS.md port, deploy script 7745 references, gotcha bullet
