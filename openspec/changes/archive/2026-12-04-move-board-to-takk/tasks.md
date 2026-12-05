## 1. Takk capabilities (Takk repo, each merged and tagged before Argus consumes it)

- [ ] 1.1 Export an embed package (construct the server from a data dir and options, return an `http.Handler`, bootstrap an admin token and human principal, no root redirect, no serve lock), a typed Go REST client covering every `/api/v1` route, and a version variable. Add a release procedure and tag `v0.1.0`.
- [ ] 1.2 Add board external keys, `parent_board_id`, `sort_order`, title and hidden metadata; cross-board counts; an all-boards integration inbox and events; integration import with explicit item IDs, timestamps, states, outcomes, answers, read/deferred/started and receipts (idempotent by source ID and fingerprint); integration-only kind fields; a configurable human-session board cap; per-ticket return link; trusted origins. Tag `v0.2.0`.
- [ ] 1.3 Bring Takk's Decide page to parity with Argus's current `board-decision-page` spec (Tasks, history, shortcuts, work notes, browser tab reuse, mobile submit bar, completion hand-off, annotations, queued responses), render the nested rail from board metadata and the return link from the ticket, and render `argus/task` items. Tag `v0.3.0`.

## 2. Argus host and adapter

- [x] 2.1 Pin Takk in `go.mod`; add `make takk-bump` and `gotchas/board-service.md`.
- [x] 2.2 Host Takk in the daemon (D2, D3), with `[board]` config, the recovering middleware, endpoint and credential files, and external-server mode.
- [x] 2.3 Add `internal/board` with the adapter (D5), role-to-board mapping and metadata sync (D4), the `argus/task` kind (D6), the durable notice bridge (D7) and the temporary backend switch (D11). Run the shared contract against SQLite and an embedded Takk in `t.TempDir()`.

## 3. Migration

- [x] 3.1 Implement and test the importer (D8) on a seeded copy of `data.sql`, including re-run, mismatch and count verification.

## 4. Caller cutover

- [x] 4.1 MCP tools, `hera` summaries, recycle and bounce recovery, Task evidence poller, handoff, resident account notices, bridge unread and REST board routes use the adapter. Notices flow through the Takk inbox (D7).
- [x] 4.2 Archive guards, FYI push-up, solo task archive and resident approvals (D10) use the adapter.
- [x] 4.3 TUI board reads and mutations use the adapter (D5), with a rail rebuild benchmark.
- [x] 4.4 `/decide` proxy and Takk-ticket decision links (D9). Restrict the legacy page, sessions and SSE to SQLite through stage 8a. Bump `SW_VERSION` and retain the native macOS board routes.

## 5. Switch and cleanup

- [x] 5.1 Default to Takk, delete the SQLite board implementation and the backend switch, update README Reference and gotchas, and archive this change.
- [ ] 5.2 Post the deploy Action for Aaron (backup, install, daemon restart, migration check, rollback).
